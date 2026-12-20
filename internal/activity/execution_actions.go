package activity

import (
	"context"

	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/aggregation"
	xuexitongApi "github.com/yatori-dev/yatori-xxt/internal/xxtcore/api"
)

var (
	getXXTAIAnswerResultAction = xuexitongApi.GetAIAnswerContext
	fetchMediaSessionFn        = aggregation.FetchVideoSessionContext
	submitStudyTimeFn          = defaultSubmitStudyTime
	sleepContextForVideo       = sleepContext
	sleepContextForExam        = sleepContext
	sleepContextForChapterTest = sleepContext
	passFacePCAction           = aggregation.SubmitFaceVerificationContext
	fetchChapterWorkQuestionFn = aggregation.FetchChapterWorkQuestionContext
	saveChapterWorkAnswerFn    = aggregation.SaveChapterWorkAnswerContext
	answerChapterWorkFn        func(context.Context, *XXTActivity, *xuexitongApi.Session, *xuexitongApi.Question) error
	executeDocumentAction      = aggregation.ExecuteDocumentContext
)

func init() {
	answerChapterWorkFn = defaultAnswerChapterWork
}
