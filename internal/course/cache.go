package course

import (
	"context"
	"errors"
	"github.com/yatori-dev/yatori-xxt/internal/config"
	"log"
	"strconv"
	"strings"
	"time"

	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/aggregation"
	"golang.org/x/sync/singleflight"
)

const defaultRemoteCallTimeout = 90 * time.Second

var ErrRemoteTimeout = errors.New("学习通响应超时，请稍后重试")

type courseCatalogCacheEntry struct {
	courses      []aggregation.Course
	sourceStatus CatalogSourceStatus
	expiresAt    time.Time
	staleTill    time.Time
}

type courseDetailCacheEntry struct {
	detail    *Detail
	expiresAt time.Time
}

type courseCatalogCache struct {
	entries map[string]courseCatalogCacheEntry
	group   singleflight.Group
}

type courseDetailCache struct {
	entries map[string]courseDetailCacheEntry
	group   singleflight.Group
}

func runWithTimeout(parent context.Context, timeout time.Duration, fn func(context.Context) error) error {
	if parent == nil {
		parent = context.Background()
	}
	if timeout <= 0 {
		return fn(parent)
	}
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	err := fn(ctx)
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return ErrRemoteTimeout
	}
	return err
}

func (m *Service) PullCourses(accountID string, user config.User) ([]aggregation.Course, error) {
	return m.PullCoursesContext(context.Background(), accountID, user)
}

func (m *Service) CachedCatalog(accountID string) []aggregation.Course {
	courses, _, _ := m.cachedCourseCatalog(accountID)
	return courses
}

func (m *Service) PullCoursesContext(ctx context.Context, accountID string, user config.User) ([]aggregation.Course, error) {
	courses, _, err := m.PullCoursesWithStatusContext(ctx, accountID, user)
	return courses, err
}

func (m *Service) PullCoursesWithStatusContext(ctx context.Context, accountID string, user config.User) ([]aggregation.Course, CatalogSourceStatus, error) {
	if m == nil {
		return nil, CatalogSourceStatus{}, errors.New("课程服务不可用")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if accountID == "" || m.catalogTTL <= 0 {
		result, err := m.pullCourseCatalogRemote(ctx, user)
		return result.Courses, result.SourceStatus, err
	}

	if courses, status, ok := m.cachedCourseCatalog(accountID); ok {
		return courses, status, nil
	}
	if m.warm {
		if courses, status, ok := m.staleCourseCatalog(accountID); ok {
			go m.refreshCourseCatalog(accountID, user)
			return courses, status, nil
		}
	}

	generation := m.cacheGeneration(accountID)
	flightKey := accountID + "|" + strconv.FormatUint(generation, 10)
	resultChannel := m.catalog.group.DoChan(flightKey, func() (any, error) {
		if courses, status, ok := m.cachedCourseCatalog(accountID); ok {
			return CatalogResult{Courses: courses, SourceStatus: status}, nil
		}
		sharedCtx, cancel := context.WithTimeout(context.Background(), defaultRemoteCallTimeout)
		defer cancel()
		return m.refreshCourseCatalogValue(sharedCtx, accountID, user, generation)
	})
	select {
	case result := <-resultChannel:
		if result.Err != nil {
			return nil, CatalogSourceStatus{}, result.Err
		}
		catalog, _ := result.Val.(CatalogResult)
		return cloneCourses(catalog.Courses), catalog.SourceStatus, nil
	case <-ctx.Done():
		return nil, CatalogSourceStatus{}, ctx.Err()
	}
}

func (m *Service) refreshCourseCatalog(accountID string, user config.User) {
	generation := m.cacheGeneration(accountID)
	flightKey := accountID + "|" + strconv.FormatUint(generation, 10)
	_, err, _ := m.catalog.group.Do(flightKey, func() (any, error) {
		if courses, status, ok := m.cachedCourseCatalog(accountID); ok {
			return CatalogResult{Courses: courses, SourceStatus: status}, nil
		}
		sharedCtx, cancel := context.WithTimeout(context.Background(), defaultRemoteCallTimeout)
		defer cancel()
		return m.refreshCourseCatalogValue(sharedCtx, accountID, user, generation)
	})
	if err != nil {
		log.Printf("课程缓存后台刷新失败 account=%s generation=%d: %v", accountID, generation, err)
	}
}

func (m *Service) refreshCourseCatalogValue(ctx context.Context, accountID string, user config.User, generation uint64) (any, error) {
	result, err := m.pullCourseCatalogRemote(ctx, user)
	if err != nil {
		return nil, err
	}
	m.storeCourseCatalog(accountID, result.Courses, result.SourceStatus, generation)
	return CatalogResult{Courses: cloneCourses(result.Courses), SourceStatus: result.SourceStatus}, nil
}

func (m *Service) PullCourseDetailContext(ctx context.Context, accountID string, user config.User, classID string) (*Detail, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	return m.pullCourseDetailCached(ctx, accountID, user, classID)
}

func (m *Service) InvalidateCourseCatalog(accountID string) {
	if m == nil || accountID == "" {
		return
	}
	m.generationMu.Lock()
	m.generations[accountID]++
	m.catalogMu.Lock()
	delete(m.catalog.entries, accountID)
	m.catalogMu.Unlock()
	m.invalidateCourseDetailCache(accountID)
	m.generationMu.Unlock()
}

func (m *Service) cacheGeneration(accountID string) uint64 {
	m.generationMu.Lock()
	defer m.generationMu.Unlock()
	return m.generations[accountID]
}

func (m *Service) InvalidateCourseDetails(accountID, classID string) {
	if m == nil || accountID == "" || classID == "" {
		return
	}
	m.generationMu.Lock()
	defer m.generationMu.Unlock()
	m.generations[accountID]++
	key := courseDetailCacheKey(accountID, classID)
	prefix := key + "|"
	m.detailMu.Lock()
	for cachedKey := range m.detailCache.entries {
		if cachedKey == key || strings.HasPrefix(cachedKey, prefix) {
			delete(m.detailCache.entries, cachedKey)
		}
	}
	m.detailMu.Unlock()
	m.invalidateChapterCardsCache(prefix)
}

func (m *Service) cachedCourseCatalog(accountID string) ([]aggregation.Course, CatalogSourceStatus, bool) {
	m.catalogMu.Lock()
	entry, ok := m.catalog.entries[accountID]
	m.catalogMu.Unlock()
	if !ok || m.now().After(entry.expiresAt) {
		return nil, CatalogSourceStatus{}, false
	}
	return cloneCourses(entry.courses), entry.sourceStatus, true
}

func (m *Service) staleCourseCatalog(accountID string) ([]aggregation.Course, CatalogSourceStatus, bool) {
	m.catalogMu.Lock()
	entry, ok := m.catalog.entries[accountID]
	m.catalogMu.Unlock()
	if !ok || !m.now().Before(entry.staleTill) {
		return nil, CatalogSourceStatus{}, false
	}
	return cloneCourses(entry.courses), entry.sourceStatus, true
}

func (m *Service) storeCourseCatalog(accountID string, courses []aggregation.Course, status CatalogSourceStatus, generation uint64) {
	m.generationMu.Lock()
	defer m.generationMu.Unlock()
	if m.generations[accountID] != generation {
		return
	}
	m.catalogMu.Lock()
	for key, entry := range m.catalog.entries {
		if !m.now().Before(entry.staleTill) {
			delete(m.catalog.entries, key)
		}
	}
	m.catalog.entries[accountID] = courseCatalogCacheEntry{
		courses:      cloneCourses(courses),
		sourceStatus: status,
		expiresAt:    m.now().Add(m.catalogTTL),
		staleTill:    m.now().Add(m.catalogTTL + 30*time.Minute),
	}
	m.catalogMu.Unlock()
}

func cloneCourses(courses []aggregation.Course) []aggregation.Course {
	if len(courses) == 0 {
		return []aggregation.Course{}
	}
	cloned := make([]aggregation.Course, len(courses))
	copy(cloned, courses)
	return cloned
}

func (m *Service) pullCourseDetailCached(ctx context.Context, accountID string, user config.User, classID string) (*Detail, error) {
	if m == nil {
		return nil, errors.New("课程服务不可用")
	}
	if accountID == "" || classID == "" || m.detailTTL <= 0 {
		return m.pullCourseDetailRemote(ctx, accountID, user, classID)
	}
	key := courseDetailCacheKey(accountID, classID)
	if detail, ok := m.cachedCourseDetail(key); ok {
		return detail, nil
	}

	generation := m.cacheGeneration(accountID)
	flightKey := key + "|" + strconv.FormatUint(generation, 10)
	resultChannel := m.detailCache.group.DoChan(flightKey, func() (any, error) {
		if detail, ok := m.cachedCourseDetail(key); ok {
			return detail, nil
		}
		sharedCtx, cancel := context.WithTimeout(context.Background(), defaultRemoteCallTimeout)
		defer cancel()
		sharedCtx = m.withChapterCardsCacheGeneration(sharedCtx, accountID, classID, generation)
		detail, err := m.pullCourseDetailRemote(sharedCtx, accountID, user, classID)
		if err != nil {
			return nil, err
		}
		if courseDetailCacheable(detail) {
			m.storeCourseDetail(accountID, key, detail, generation)
		}
		return cloneCourseDetail(detail), nil
	})
	select {
	case result := <-resultChannel:
		if result.Err != nil {
			return nil, result.Err
		}
		detail, _ := result.Val.(*Detail)
		return cloneCourseDetail(detail), nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func courseDetailCacheable(detail *Detail) bool {
	return detail != nil && detail.Scope == "" && !detail.Incomplete && !detail.TaskPointsIncomplete &&
		(detail.Course.JobCount == 0 || len(detail.TaskPoints) > 0)
}

func (m *Service) pullCourseCatalogRemote(ctx context.Context, user config.User) (CatalogResult, error) {
	if m.contextCatalogPuller != nil {
		return m.contextCatalogPuller(ctx, user)
	}
	if m.contextPuller != nil {
		courses, err := m.contextPuller(ctx, user)
		return CatalogResult{Courses: courses, SourceStatus: CatalogSourceStatus{Joined: "ok"}}, err
	}
	if m.puller == nil {
		return CatalogResult{}, errors.New("课程列表拉取器未配置")
	}
	courses, err := m.puller(user)
	return CatalogResult{Courses: courses, SourceStatus: CatalogSourceStatus{Joined: "ok"}}, err
}

func (m *Service) pullCourseDetailRemote(ctx context.Context, accountID string, user config.User, classID string) (*Detail, error) {
	ctx = m.withChapterCardsCache(ctx, accountID, classID)
	if m.contextDetailer == nil {
		if m.detailer == nil {
			return nil, errors.New("课程详情拉取器未配置")
		}
		return m.detailer(user, classID)
	}
	courses, err := m.PullCoursesContext(ctx, accountID, user)
	if err != nil {
		return nil, err
	}
	for _, item := range courses {
		if item.Key == classID {
			return m.contextDetailer(ctx, user, item)
		}
	}
	return nil, errors.New("课程不存在")
}

func (m *Service) cachedCourseDetail(key string) (*Detail, bool) {
	m.detailMu.Lock()
	entry, ok := m.detailCache.entries[key]
	if !ok || !m.now().Before(entry.expiresAt) {
		delete(m.detailCache.entries, key)
		m.detailMu.Unlock()
		return nil, false
	}
	m.detailMu.Unlock()
	return cloneCourseDetail(entry.detail), true
}
func (m *Service) storeCourseDetail(accountID, key string, detail *Detail, generation uint64) {
	m.generationMu.Lock()
	defer m.generationMu.Unlock()
	if m.generations[accountID] != generation {
		return
	}
	m.detailMu.Lock()
	for cachedKey, entry := range m.detailCache.entries {
		if !m.now().Before(entry.expiresAt) {
			delete(m.detailCache.entries, cachedKey)
		}
	}
	m.detailCache.entries[key] = courseDetailCacheEntry{
		detail:    cloneCourseDetail(detail),
		expiresAt: m.now().Add(m.detailTTL),
	}
	m.detailMu.Unlock()
}

func (m *Service) invalidateCourseDetailCache(accountID string) {
	if accountID == "" {
		return
	}
	prefix := accountID + "|"
	m.detailMu.Lock()
	for key := range m.detailCache.entries {
		if len(key) >= len(prefix) && key[:len(prefix)] == prefix {
			delete(m.detailCache.entries, key)
		}
	}
	m.detailMu.Unlock()
	m.invalidateChapterCardsCache(prefix)
}

func courseDetailCacheKey(accountID, classID string) string {
	return accountID + "|" + classID
}

func cloneCourseDetail(detail *Detail) *Detail {
	if detail == nil {
		return nil
	}
	cloned := *detail
	cloned.Chapters.Knowledge = append([]aggregation.KnowledgeItem{}, detail.Chapters.Knowledge...)
	cloned.Works = append([]aggregation.Work{}, detail.Works...)
	cloned.Exams = append([]aggregation.Exam{}, detail.Exams...)
	cloned.WorkSchedules = append([]TaskSchedule(nil), detail.WorkSchedules...)
	cloned.ExamSchedules = append([]TaskSchedule(nil), detail.ExamSchedules...)
	cloned.Documents = append([]Document{}, detail.Documents...)
	cloned.TaskPoints = append([]TaskPoint{}, detail.TaskPoints...)
	cloned.PartialReasons = append([]string(nil), detail.PartialReasons...)
	return &cloned
}
