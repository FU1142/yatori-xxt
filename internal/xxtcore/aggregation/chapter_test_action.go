package aggregation

import (
	"context"
	"errors"

	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/api"
	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/utils"
)

func SaveChapterWorkAnswerContext(ctx context.Context, userCache *api.Session, question api.Question, isSubmit bool) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	submit := func(ctx context.Context) (string, error) {
		return userCache.SubmitChapterWorkContext(ctx, question, !isSubmit)
	}
	return workNewSubmitAnswerAction(ctx, userCache, submit, passImageCaptcha)
}

func workNewSubmitAnswerAction(ctx context.Context, userCache *api.Session,
	submit func(context.Context) (string, error), passCaptcha func(context.Context, *api.Session) error,
) (string, error) {
	answer, err := submit(ctx)
	if err == nil {
		return answer, nil
	}
	if !errors.Is(err, api.ErrImageCaptchaRequired) {
		return answer, err
	}

	utils.Print(utils.DEBUG, utils.RunFuncName(), "触发图片验证码，需要人工处理")
	if err := passCaptcha(ctx, userCache); err != nil {
		return answer, err
	}

	answer, err = submit(ctx)
	if err != nil {
		return answer, err
	}
	utils.Print(utils.DEBUG, utils.RunFuncName(), "绕过成功")
	return answer, nil
}
