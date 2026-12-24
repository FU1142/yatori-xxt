package activity

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/yatori-dev/yatori-xxt/internal/questionbank"
	api "github.com/yatori-dev/yatori-xxt/internal/xxtcore/api"
	qcore "github.com/yatori-dev/yatori-xxt/internal/xxtcore/question"
)

func (activity *XXTActivity) lookupQuestionBank(ctx context.Context, question questionbank.Question) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	search := activity.searchQuestionBank
	if search == nil {
		search = questionbank.Search
	}
	result, err := search(ctx, activity.Settings.QuestionBankURL, question)
	if err != nil {
		return nil, fmt.Errorf("题库查询失败: %w", err)
	}
	answers, err := questionbank.DecodeAnswers(question, result)
	if err != nil {
		return nil, fmt.Errorf("题库答案无效: %w", err)
	}
	return answers, nil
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

type questionBankSearch func(context.Context, string, questionbank.Question) (questionbank.Result, error)
