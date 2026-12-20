package activity

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/yatori-dev/yatori-xxt/internal/config"
	"github.com/yatori-dev/yatori-xxt/internal/questionbank"
	api "github.com/yatori-dev/yatori-xxt/internal/xxtcore/api"
	qcore "github.com/yatori-dev/yatori-xxt/internal/xxtcore/question"
)

func (activity *XXTActivity) lookupQuestionBank(ctx context.Context, question questionbank.Question, labels ...string) ([]string, bool) {
	label := strings.Join(labels, " ")
	if activity.QuestionBank == nil {
		activity.log(fmt.Sprintf("题库跳过: context=%s reason=未配置题库提供器", label))
		return nil, false
	}
	cfg := activity.QuestionBank()
	if len(cfg.Endpoints) == 0 || strings.TrimSpace(cfg.APIKey) == "" || ctx.Err() != nil {
		activity.log("[INFO] " + fmt.Sprintf("题库跳过: context=%s configured=%t error=%v", label, len(cfg.Endpoints) > 0 && strings.TrimSpace(cfg.APIKey) != "", ctx.Err()))
		return nil, false
	}
	search := activity.searchQuestionBank
	if search == nil {
		search = questionbank.Search
	}
	result, err := search(ctx, cfg, question)
	if len(result.Trace) == 0 {
		activity.log(fmt.Sprintf("题库响应: context=%s question=%q endpoint=%s type=%s http=%d attempts=%d body=%s", label, question.Content, result.Endpoint, questionTypeName(question.Type), result.StatusCode, result.Attempts, result.Raw))
	}
	for _, attempt := range result.Trace {
		activity.logDiagnostic(fmt.Sprintf("题库尝试: context=%s question=%q endpoint=%s attempt=%d http=%d body=%s error=%s", label, question.Content, attempt.Endpoint, attempt.Number, attempt.StatusCode, attempt.ResponseBody, attempt.Error), attempt.Error)
	}
	if err != nil {
		activity.log("题库查询失败，回退 AI: " + err.Error())
		return nil, false
	}
	answers, err := questionbank.DecodeAnswers(question, result)
	if err != nil {
		activity.log("题库答案校验失败，回退 AI: " + err.Error())
		return nil, false
	}
	return answers, true
}

func questionTypeName(kind qcore.QType) string {
	if kind >= 0 && int(kind) < len(qcore.QTypeStr) {
		return kind.String()
	}
	return fmt.Sprintf("未知题型(%d)", kind)
}

func chapterBankQuestion(text string, kind qcore.QType, setter api.AnswerSetter) questionbank.Question {
	question := questionbank.Question{Content: text, Type: kind}
	var options map[string]string
	switch item := setter.(type) {
	case *api.ChoiceQue:
		options = item.Options
	case *api.JudgeQue:
		keys := make([]string, 0, len(item.Options))
		for key := range item.Options {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			question.Options = append(question.Options, questionbank.Option{Key: key, Text: key})
		}
		return question
	case *api.FillQue:
		question.BlankCount = len(item.OpFromAnswer)
	case *api.MatchingQue:
		question.MatchingItems = item.Options
		for _, option := range item.Selects {
			question.Options = append(question.Options, questionbank.Option{Text: option})
		}
	}
	keys := make([]string, 0, len(options))
	for key := range options {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		question.Options = append(question.Options, questionbank.Option{Key: key, Text: options[key]})
	}
	return question
}

func courseBankQuestion(text string, kind qcore.QType, options []string, exam bool) questionbank.Question {
	question := questionbank.Question{Content: text, Type: kind}
	if kind == qcore.FillInTheBlank {
		question.BlankCount = len(options)
		return question
	}
	for i, option := range options {
		key := string(rune('A' + i))
		if exam && (kind == qcore.SingleChoice || kind == qcore.MultipleChoice || kind == qcore.TrueOrFalse) {
			option = strings.TrimSpace(strings.TrimPrefix(option, key))
		}
		question.Options = append(question.Options, questionbank.Option{Key: key, Text: option})
	}
	return question
}

type questionBankSearch func(context.Context, config.QuestionBankConfig, questionbank.Question) (questionbank.Result, error)
