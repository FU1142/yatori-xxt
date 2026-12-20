package aggregation

import (
	"context"
	"fmt"

	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/api"
)

func SubmitVideoProgressContext(ctx context.Context, cache *api.Session, p *api.VideoPoint, playingTime, mode, isdrag int) (string, error) {
	if mode != 0 && mode != 1 {
		return "", fmt.Errorf("不支持的视频提交模式: %d", mode)
	}

	submit := func() (string, error) {
		if mode == 0 {
			return cache.SubmitVideoProgressRequestContext(ctx, p, playingTime, isdrag, 8, nil)
		}
		return cache.SubmitVideoProgressWebRequestContext(ctx, p, playingTime, isdrag, 8, nil)
	}
	playReport, err := submit()
	if err == nil || !shouldReloginAfterVideoSubmit(err) || ctx.Err() != nil {
		return playReport, err
	}
	if err := Reauthenticate(ctx, cache); err != nil {
		return "", err
	}
	return submit()
}

func shouldReloginAfterVideoSubmit(err error) bool {
	if err == nil {
		return false
	}
	for _, status := range []int{400, 403, 202, 500} {
		if IsHTTPStatus(err, status) {
			return true
		}
	}
	return false
}

func SubmitAudioProgressContext(ctx context.Context, cache *api.Session, p *api.VideoPoint, playingTime int, mode, isdrag int) (string, error) {
	var playReport string
	var err error
	if mode == 0 {
		playReport, err = cache.SubmitVideoProgressRequestContext(ctx, p, playingTime, isdrag, 8, nil)
	} else if mode == 1 {
		playReport, err = cache.SubmitAudioProgressRequestContext(ctx, p, playingTime, isdrag, 8, nil)
	}
	if err != nil && IsHTTPStatus(err, 500) {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if authErr := Reauthenticate(ctx, cache); authErr != nil {
			return "", authErr
		}
		if mode == 0 {
			playReport, err = cache.SubmitVideoProgressRequestContext(ctx, p, playingTime, isdrag, 8, nil)
		} else if mode == 1 {
			playReport, err = cache.SubmitAudioProgressRequestContext(ctx, p, playingTime, isdrag, 8, nil)
		}
	}
	if err != nil && IsHTTPStatus(err, 202) {
		if authErr := Reauthenticate(ctx, cache); authErr != nil {
			return "", authErr
		}
		if mode == 0 {
			playReport, err = cache.SubmitVideoProgressRequestContext(ctx, p, playingTime, isdrag, 8, nil)
		} else if mode == 1 {
			playReport, err = cache.SubmitAudioProgressRequestContext(ctx, p, playingTime, isdrag, 8, nil)
		}
	}
	if err != nil && IsHTTPStatus(err, 400) {
		if authErr := Reauthenticate(ctx, cache); authErr != nil {
			return "", authErr
		}
		if mode == 0 {
			playReport, err = cache.SubmitVideoProgressRequestContext(ctx, p, playingTime, isdrag, 8, nil)
		} else if mode == 1 {
			playReport, err = cache.SubmitAudioProgressRequestContext(ctx, p, playingTime, isdrag, 8, nil)
		}
	}
	if err != nil && IsHTTPStatus(err, 403) {
		if authErr := Reauthenticate(ctx, cache); authErr != nil {
			return "", authErr
		}
		if mode == 0 {
			playReport, err = cache.SubmitVideoProgressRequestContext(ctx, p, playingTime, isdrag, 8, nil)
		} else if mode == 1 {
			playReport, err = cache.SubmitAudioProgressRequestContext(ctx, p, playingTime, isdrag, 8, nil)
		}
	}
	if err != nil {
		return "", err
	}

	return playReport, nil
}
