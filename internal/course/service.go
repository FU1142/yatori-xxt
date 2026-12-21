package course

import (
	"context"
	"errors"
	"maps"
	"slices"
	"sync"

	"github.com/yatori-dev/yatori-xxt/internal/xxt"
	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/aggregation"
)

type Service struct {
	mu       sync.Mutex
	accounts map[string]*accountCache
	catalog  func(context.Context, string) (CatalogResult, error)
	detail   func(context.Context, string, aggregation.Course) (*Detail, error)
}

type accountCache struct {
	catalog *CatalogResult
	details map[string]*Detail
}

func NewService(provider xxt.Acquirer) *Service {
	return &Service{
		accounts: make(map[string]*accountCache),
		catalog: func(ctx context.Context, user string) (CatalogResult, error) {
			return pullCourseCatalogResultWith(ctx, xxt.NewClient(provider, user).Acquire)
		},
		detail: func(ctx context.Context, user string, selected aggregation.Course) (*Detail, error) {
			return pullDetailForCourseWith(ctx, selected, xxt.NewClient(provider, user).Acquire)
		},
	}
}

func (s *Service) Invalidate(accountID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.accounts, accountID)
}

func (s *Service) account(accountID string) *accountCache {
	if s.accounts[accountID] == nil {
		s.accounts[accountID] = &accountCache{details: make(map[string]*Detail)}
	}
	return s.accounts[accountID]
}

func (s *Service) Catalog(ctx context.Context, user string) (CatalogResult, error) {
	if err := ctx.Err(); err != nil {
		return CatalogResult{}, err
	}
	if user == "" {
		return CatalogResult{}, errors.New("未选择账号")
	}
	s.mu.Lock()
	account := s.account(user)
	cached := account.catalog
	s.mu.Unlock()
	if cached == nil {
		result, err := s.catalog(ctx, user)
		if err != nil {
			return CatalogResult{}, err
		}
		if err := ctx.Err(); err != nil {
			return CatalogResult{}, err
		}
		s.mu.Lock()
		account.catalog = &result
		s.mu.Unlock()
		cached = &result
	}
	result := *cached
	result.Courses = slices.Clone(result.Courses)
	return result, nil
}

func (s *Service) Detail(ctx context.Context, user string, selected aggregation.Course) (*Detail, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if user == "" || selected.Key == "" {
		return nil, errors.New("未选择账号或课程")
	}
	s.mu.Lock()
	account := s.account(user)
	detail := account.details[selected.Key]
	s.mu.Unlock()
	if detail == nil {
		result, err := s.detail(ctx, user, selected)
		if err != nil {
			return nil, err
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if result.Incomplete || result.TaskPointsIncomplete || result.Course.JobCount > 0 && len(result.TaskPoints) == 0 {
			return result, nil
		}
		s.mu.Lock()
		account.details[selected.Key] = result
		s.mu.Unlock()
		detail = result
	}
	cloned := *detail
	cloned.Chapters.Knowledge = slices.Clone(detail.Chapters.Knowledge)
	cloned.Works = slices.Clone(detail.Works)
	for i := range cloned.Works {
		cloned.Works[i].Params = maps.Clone(detail.Works[i].Params)
	}
	cloned.Exams = slices.Clone(detail.Exams)
	for i := range cloned.Exams {
		cloned.Exams[i].Params = maps.Clone(detail.Exams[i].Params)
	}
	cloned.Documents = slices.Clone(detail.Documents)
	cloned.TaskPoints = slices.Clone(detail.TaskPoints)
	cloned.PartialReasons = slices.Clone(detail.PartialReasons)
	return &cloned, nil
}
