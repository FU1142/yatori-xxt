package course

import (
	"context"
	"github.com/yatori-dev/yatori-xxt/internal/config"
	"sync"
	"time"

	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/aggregation"
)

type CoursePuller func(config.User) ([]aggregation.Course, error)
type DetailPuller func(config.User, string) (*Detail, error)
type ContextCoursePuller func(context.Context, config.User) ([]aggregation.Course, error)
type ContextCourseCatalogPuller func(context.Context, config.User) (CatalogResult, error)
type ContextDetailPuller func(context.Context, config.User, aggregation.Course) (*Detail, error)

type Service struct {
	catalogMu            sync.Mutex
	catalog              courseCatalogCache
	catalogTTL           time.Duration
	detailMu             sync.Mutex
	detailCache          courseDetailCache
	detailTTL            time.Duration
	generationMu         sync.Mutex
	generations          map[string]uint64
	warm                 bool
	now                  func() time.Time
	puller               CoursePuller
	detailer             DetailPuller
	contextPuller        ContextCoursePuller
	contextCatalogPuller ContextCourseCatalogPuller
	contextDetailer      ContextDetailPuller
	chapterCardsMu       sync.Mutex
	chapterCardsCache    chapterCardsCache
}

func NewService(puller CoursePuller, detailer DetailPuller) *Service {
	return &Service{
		catalog:           courseCatalogCache{entries: map[string]courseCatalogCacheEntry{}},
		catalogTTL:        5 * time.Minute,
		detailCache:       courseDetailCache{entries: map[string]courseDetailCacheEntry{}},
		chapterCardsCache: chapterCardsCache{entries: map[string]chapterCardsCacheEntry{}},
		detailTTL:         5 * time.Minute,
		generations:       map[string]uint64{},
		warm:              true,
		now:               time.Now,
		puller:            puller,
		detailer:          detailer,
	}
}

func (s *Service) SetContextPullers(puller ContextCoursePuller, detailer ContextDetailPuller) {
	s.contextPuller = puller
	s.contextDetailer = detailer
	s.contextCatalogPuller = nil
}

func (s *Service) SetContextCatalogPuller(puller ContextCourseCatalogPuller) {
	s.contextCatalogPuller = puller
}

func (s *Service) SetWarm(enabled bool) {
	s.warm = enabled
}

func (s *Service) ConfigureCache(catalogTTL, detailTTL time.Duration, warm bool, now func() time.Time) {
	s.catalogTTL = catalogTTL
	s.detailTTL = detailTTL
	s.warm = warm
	if now != nil {
		s.now = now
	}
}

func (s *Service) SetDetailer(detailer DetailPuller) {
	s.detailer = detailer
}
