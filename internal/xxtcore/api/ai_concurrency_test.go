package api

import (
	"context"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/question"
)

func TestSameCourseAIRequestsOverlap(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	entered := make(chan struct{}, 2)
	withRequestTransport(t, func(req *http.Request) (*http.Response, error) {
		entered <- struct{}{}
		<-req.Context().Done()
		return nil, req.Context().Err()
	})
	var wg sync.WaitGroup
	defer wg.Wait()
	defer cancel()
	for range 2 {
		wg.Go(func() {
			cache := &Session{}
			_, _ = cache.AnswerWithAIContext(ctx, "class", "course", "cpi", question.AIChatMessages{})
		})
	}
	for range 2 {
		select {
		case <-entered:
		case <-time.After(2 * time.Second):
			t.Fatal("same course AI requests serialized")
		}
	}
}
