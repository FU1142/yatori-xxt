package course

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/aggregation"
	"golang.org/x/sync/singleflight"
)

type chapterCardsCacheEntry struct {
	cards     []aggregation.Card
	expiresAt time.Time
	bytes     int
}

type chapterCardsCache struct {
	entries map[string]chapterCardsCacheEntry
	group   singleflight.Group
	bytes   int
}

const (
	maxChapterCardsCacheBytes   = 64 << 20
	maxChapterCardsCacheEntries = 1024
)

type chapterCardsContextKey struct{}

type chapterCardsContext struct {
	service    *Service
	accountID  string
	classID    string
	generation uint64
}

func (s *Service) withChapterCardsCache(ctx context.Context, accountID, classID string) context.Context {
	if _, ok := ctx.Value(chapterCardsContextKey{}).(chapterCardsContext); ok {
		return ctx
	}
	return s.withChapterCardsCacheGeneration(ctx, accountID, classID, s.cacheGeneration(accountID))
}

func (s *Service) withChapterCardsCacheGeneration(ctx context.Context, accountID, classID string, generation uint64) context.Context {
	if accountID == "" || classID == "" || s.detailTTL <= 0 {
		return ctx
	}
	return context.WithValue(ctx, chapterCardsContextKey{}, chapterCardsContext{
		service: s, accountID: accountID, classID: classID, generation: generation,
	})
}

func cachedChapterCards(ctx context.Context, chapterID int, fetch func(context.Context) ([]aggregation.Card, error)) ([]aggregation.Card, error) {
	cache, ok := ctx.Value(chapterCardsContextKey{}).(chapterCardsContext)
	if !ok {
		return fetch(ctx)
	}
	s := cache.service
	key := courseDetailCacheKey(cache.accountID, cache.classID) + "|" + strconv.Itoa(chapterID)
	if cards, ok := s.cachedChapterCards(key); ok {
		return cards, nil
	}
	flightKey := key + "|" + strconv.FormatUint(cache.generation, 10)
	value, err, _ := s.chapterCardsCache.group.Do(flightKey, func() (any, error) {
		if cards, ok := s.cachedChapterCards(key); ok {
			return cards, nil
		}
		cards, err := fetch(ctx)
		if err != nil {
			return nil, err
		}
		s.storeChapterCards(cache.accountID, key, cards, cache.generation)
		return cards, nil
	})
	if err != nil {
		return nil, err
	}
	cards, _ := value.([]aggregation.Card)
	return append([]aggregation.Card(nil), cards...), nil
}

func (s *Service) cachedChapterCards(key string) ([]aggregation.Card, bool) {
	s.chapterCardsMu.Lock()
	defer s.chapterCardsMu.Unlock()
	entry, ok := s.chapterCardsCache.entries[key]
	if !ok || !s.now().Before(entry.expiresAt) {
		s.removeChapterCardsCacheEntry(key)
		return nil, false
	}
	return append([]aggregation.Card(nil), entry.cards...), true
}

func (s *Service) storeChapterCards(accountID, key string, cards []aggregation.Card, generation uint64) {
	size := 0
	for _, card := range cards {
		size += len(card.Description) + len(card.Title) + 64
	}
	if size > maxChapterCardsCacheBytes {
		return
	}
	s.generationMu.Lock()
	defer s.generationMu.Unlock()
	if s.generations[accountID] != generation {
		return
	}
	s.chapterCardsMu.Lock()
	defer s.chapterCardsMu.Unlock()
	for cachedKey, entry := range s.chapterCardsCache.entries {
		if !s.now().Before(entry.expiresAt) {
			s.removeChapterCardsCacheEntry(cachedKey)
		}
	}
	s.removeChapterCardsCacheEntry(key)
	for len(s.chapterCardsCache.entries) >= maxChapterCardsCacheEntries || s.chapterCardsCache.bytes+size > maxChapterCardsCacheBytes {
		var oldestKey string
		var oldestTime time.Time
		for cachedKey, entry := range s.chapterCardsCache.entries {
			if oldestKey == "" || entry.expiresAt.Before(oldestTime) {
				oldestKey, oldestTime = cachedKey, entry.expiresAt
			}
		}
		if oldestKey == "" {
			break
		}
		s.removeChapterCardsCacheEntry(oldestKey)
	}
	s.chapterCardsCache.entries[key] = chapterCardsCacheEntry{
		cards: append([]aggregation.Card(nil), cards...), expiresAt: s.now().Add(s.detailTTL), bytes: size,
	}
	s.chapterCardsCache.bytes += size
}

func (s *Service) invalidateChapterCardsCache(prefix string) {
	s.chapterCardsMu.Lock()
	defer s.chapterCardsMu.Unlock()
	for key := range s.chapterCardsCache.entries {
		if strings.HasPrefix(key, prefix) {
			s.removeChapterCardsCacheEntry(key)
		}
	}
}

func (s *Service) removeChapterCardsCacheEntry(key string) {
	entry, ok := s.chapterCardsCache.entries[key]
	if !ok {
		return
	}
	s.chapterCardsCache.bytes -= entry.bytes
	delete(s.chapterCardsCache.entries, key)
}
