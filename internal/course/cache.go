package course

import (
	"context"
	"errors"
	"log"
	"strconv"
	"strings"
	"time"

	"github.com/yatori-dev/yatori-xxt/internal/config"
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
	entry, fresh := m.cachedCourseCatalog(accountID)
	if !fresh {
		return nil
	}
	return cloneCourses(entry.courses)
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

	entry, fresh := m.cachedCourseCatalog(accountID)
	if fresh {
		return cloneCourses(entry.courses), entry.sourceStatus, nil
	}
	generation := m.cacheGeneration(accountID)
	flightKey := accountID + "|" + strconv.FormatUint(generation, 10)
	resultChannel := m.catalog.group.DoChan(flightKey, func() (any, error) {
		if entry, fresh := m.cachedCourseCatalog(accountID); fresh {
			return CatalogResult{Courses: entry.courses, SourceStatus: entry.sourceStatus}, nil
		}
		sharedCtx, cancel := context.WithTimeout(context.Background(), defaultRemoteCallTimeout)
		defer cancel()
		catalog, err := m.pullCourseCatalogRemote(sharedCtx, user)
		if err == nil {
			m.storeCourseCatalog(accountID, catalog.Courses, catalog.SourceStatus, generation)
		}
		return catalog, err
	})
	if m.warm && m.now().Before(entry.staleTill) {
		go func() {
			if result := <-resultChannel; result.Err != nil {
				log.Printf("课程缓存后台刷新失败 account=%s generation=%d: %v", accountID, generation, result.Err)
			}
		}()
		return cloneCourses(entry.courses), entry.sourceStatus, nil
	}
	select {
	case result := <-resultChannel:
		if result.Err != nil {
			return nil, CatalogSourceStatus{}, result.Err
		}
		catalog := result.Val.(CatalogResult)
		return cloneCourses(catalog.Courses), catalog.SourceStatus, nil
	case <-ctx.Done():
		return nil, CatalogSourceStatus{}, ctx.Err()
	}
}

func (m *Service) InvalidateCourseCatalog(accountID string) {
	if m == nil || accountID == "" {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.generations[accountID]++
	delete(m.catalog.entries, accountID)
	m.invalidateDetailsLocked(accountID + "|")
}

func (m *Service) cacheGeneration(accountID string) uint64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.generations[accountID]
}

func (m *Service) InvalidateCourseDetails(accountID, classID string) {
	if m == nil || accountID == "" || classID == "" {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.generations[accountID]++
	key := courseDetailCacheKey(accountID, classID)
	delete(m.detailCache.entries, key)
	m.invalidateDetailsLocked(key + "|")
}

func (m *Service) invalidateDetailsLocked(prefix string) {
	for key := range m.detailCache.entries {
		if strings.HasPrefix(key, prefix) {
			delete(m.detailCache.entries, key)
		}
	}
	for key := range m.chapterCardsCache.entries {
		if strings.HasPrefix(key, prefix) {
			m.removeChapterCardsCacheEntry(key)
		}
	}
}

func (m *Service) cachedCourseCatalog(accountID string) (courseCatalogCacheEntry, bool) {
	m.mu.Lock()
	entry, ok := m.catalog.entries[accountID]
	m.mu.Unlock()
	return entry, ok && !m.now().After(entry.expiresAt)
}

func (m *Service) storeCourseCatalog(accountID string, courses []aggregation.Course, status CatalogSourceStatus, generation uint64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.generations[accountID] != generation {
		return
	}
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
}

func cloneCourses(courses []aggregation.Course) []aggregation.Course {
	return append([]aggregation.Course{}, courses...)
}

func (m *Service) PullCourseDetailContext(ctx context.Context, accountID string, user config.User, classID string) (*Detail, error) {
	if m == nil {
		return nil, errors.New("课程服务不可用")
	}
	if ctx == nil {
		ctx = context.Background()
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
		return detail, nil
	})
	select {
	case result := <-resultChannel:
		if result.Err != nil {
			return nil, result.Err
		}
		detail := result.Val.(*Detail)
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
	m.mu.Lock()
	entry, ok := m.detailCache.entries[key]
	if !ok || !m.now().Before(entry.expiresAt) {
		delete(m.detailCache.entries, key)
		m.mu.Unlock()
		return nil, false
	}
	m.mu.Unlock()
	return cloneCourseDetail(entry.detail), true
}

func (m *Service) storeCourseDetail(accountID, key string, detail *Detail, generation uint64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.generations[accountID] != generation {
		return
	}
	for cachedKey, entry := range m.detailCache.entries {
		if !m.now().Before(entry.expiresAt) {
			delete(m.detailCache.entries, cachedKey)
		}
	}
	m.detailCache.entries[key] = courseDetailCacheEntry{
		detail:    cloneCourseDetail(detail),
		expiresAt: m.now().Add(m.detailTTL),
	}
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
