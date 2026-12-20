package api

import (
	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/question"
)

var choiceOptionKeys = []string{"A", "B", "C", "D", "E", "F", "G", "H", "I", "J", "K", "L", "M", "N"}

func choiceStandardQuestion(qType, text string, options map[string]string) question.Question {
	candidates := make([]string, 0, len(choiceOptionKeys))
	for _, key := range choiceOptionKeys {
		if options[key] == "" {
			break
		}
		candidates = append(candidates, options[key])
	}
	return question.Question{
		Type:    qType,
		Content: text,
		Options: candidates,
		Answers: []string{},
	}
}

func emptyOptionQuestion(qType, text string) question.Question {
	return question.Question{
		Type:    qType,
		Content: text,
		Options: []string{""},
	}
}

func (q *ChoiceQue) TurnStandardQuestion() question.Question {
	return choiceStandardQuestion(q.Type.String(), q.Text, q.Options)
}

func (q *JudgeQue) TurnStandardQuestion() question.Question {
	return choiceStandardQuestion(q.Type.String(), q.Text, q.Options)
}

func (q *FillQue) TurnStandardQuestion() question.Question {
	return question.Question{
		Type:    q.Type.String(),
		Content: q.Text,
		Options: make([]string, len(q.OpFromAnswer)),
	}
}

func (q *ShortQue) TurnStandardQuestion() question.Question {
	return emptyOptionQuestion(q.Type.String(), q.Text)
}

func (q *TermExplanationQue) TurnStandardQuestion() question.Question {
	return emptyOptionQuestion(q.Type.String(), q.Text)
}

func (q *EssayQue) TurnStandardQuestion() question.Question {
	return emptyOptionQuestion(q.Type.String(), q.Text)
}

func (q *MatchingQue) TurnStandardQuestion() question.Question {
	candidates := make([]string, 0, len(q.Options)+len(q.Selects))
	for _, option := range q.Options {
		candidates = append(candidates, "[1]"+option)
	}
	for _, option := range q.Selects {
		candidates = append(candidates, "[2]"+option)
	}
	return question.Question{
		Type:    q.Type.String(),
		Content: q.Text,
		Options: candidates,
	}
}

func (q *OtherQue) TurnStandardQuestion() question.Question {
	return emptyOptionQuestion(q.Type.String(), q.Text)
}
