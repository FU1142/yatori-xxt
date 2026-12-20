package questionbank

import (
	"encoding/json"
	"errors"
	"fmt"
	qcore "github.com/yatori-dev/yatori-xxt/internal/xxtcore/question"
	"regexp"
	"strings"
	"unicode"
)

func DecodeAnswers(question Question, result Result) ([]string, error) {
	if result.Type != "" && result.Type != typeName(question.Type) {
		return nil, fmt.Errorf("题库返回题型 %q 与请求 %q 不一致", result.Type, typeName(question.Type))
	}
	var answers []string
	if err := json.Unmarshal(result.Data, &answers); err != nil {
		var text string
		if err := json.Unmarshal(result.Data, &text); err != nil {
			return nil, errors.New("题库答案必须是字符串或字符串数组")
		}
		if err := json.Unmarshal([]byte(text), &answers); err != nil {
			if question.Type == qcore.MultipleChoice {
				answers = splitAnswer(text)
			} else if question.Type == qcore.FillInTheBlank {
				answers = splitAnswer(text)
			} else {
				answers = []string{text}
			}
		}
	}
	return NormalizeAnswers(question, answers)
}

func typeName(kind qcore.QType) string {
	if kind >= 0 && int(kind) < len(qcore.QTypeStr) {
		return kind.String()
	}
	return fmt.Sprintf("未知题型(%d)", kind)
}

func NormalizeAnswers(question Question, answers []string) ([]string, error) {
	if len(answers) == 0 {
		return nil, errors.New("题库答案为空")
	}
	normalized := append([]string(nil), answers...)
	for i := range normalized {
		normalized[i] = strings.TrimSpace(normalized[i])
		if normalized[i] == "" {
			return nil, errors.New("题库答案包含空项")
		}
	}
	switch question.Type {
	case qcore.SingleChoice, qcore.MultipleChoice:
		if question.Type == qcore.SingleChoice && len(normalized) != 1 {
			return nil, errors.New("单选题需要一个答案")
		}
		seen := map[string]bool{}
		for i, answer := range normalized {
			matched, ok := matchOption(answer, question.Options)
			if !ok {
				return nil, fmt.Errorf("题库答案 %q 无法唯一匹配选项", answer)
			}
			if seen[matched] {
				return nil, errors.New("题库选择题答案重复")
			}
			seen[matched] = true
			normalized[i] = matched
		}
	case qcore.TrueOrFalse:
		if len(normalized) != 1 {
			return nil, errors.New("判断题需要一个答案")
		}
		switch strings.ToLower(normalized[0]) {
		case "正确", "对", "是", "√", "true":
			normalized[0] = "正确"
		case "错误", "错", "否", "×", "false":
			normalized[0] = "错误"
		default:
			switch normalizeCompare(normalized[0]) {
			case "正确", "对", "是", "TRUE":
				normalized[0] = "正确"
			case "错误", "错", "否", "FALSE":
				normalized[0] = "错误"
			default:
				return nil, errors.New("题库判断题答案无法映射")
			}
		}
	case qcore.FillInTheBlank:
		if question.BlankCount < 1 || len(normalized) != question.BlankCount {
			return nil, fmt.Errorf("填空题需要 %d 个答案，实际 %d 个", question.BlankCount, len(normalized))
		}
	case qcore.Matching:
		if len(question.MatchingItems) == 0 || len(normalized) != len(question.MatchingItems) {
			return nil, errors.New("题库匹配题答案数与待匹配项不一致")
		}
		for i, answer := range normalized {
			left, right, ok := strings.Cut(answer, "->")
			if !ok || strings.TrimSpace(left) != strings.TrimSpace(question.MatchingItems[i]) {
				return nil, errors.New("题库匹配题答案格式或顺序不正确")
			}
			matched, ok := matchOption(strings.TrimSpace(right), question.Options)
			if !ok {
				return nil, errors.New("题库匹配题答案无法匹配选项")
			}
			normalized[i] = strings.TrimSpace(left) + "->" + matched
		}
	default:
		if len(normalized) != 1 {
			return nil, errors.New("文本题需要一个完整答案")
		}
	}
	return normalized, nil
}

func matchOption(answer string, options []Option) (string, bool) {
	answer = strings.TrimSpace(answer)
	var matches []string
	for _, option := range options {
		if strings.TrimSpace(option.Text) == answer {
			matches = append(matches, option.Text)
		}
	}
	if len(matches) == 1 {
		return matches[0], true
	}
	if len(matches) > 1 {
		return "", false
	}
	if normalizedAnswer := normalizeCompare(answer); normalizedAnswer != "" {
		for _, option := range options {
			if normalizeCompare(option.Text) == normalizedAnswer {
				matches = append(matches, option.Text)
			}
		}
		if len(matches) == 1 {
			return matches[0], true
		}
		if len(matches) > 1 {
			return "", false
		}
	}
	for _, option := range options {
		if option.Key != "" && strings.EqualFold(option.Key, answer) {
			return option.Text, true
		}
	}
	if normalizedAnswer := normalizeCompare(answer); normalizedAnswer != "" {
		for _, option := range options {
			if normalizeCompare(option.Key) == normalizedAnswer {
				matches = append(matches, option.Text)
			}
		}
		if len(matches) == 1 {
			return matches[0], true
		}
	}
	return "", false
}

var (
	optionTagPattern           = regexp.MustCompile(`<[^>]*>`)
	optionPrefixPattern        = regexp.MustCompile(`^[A-Z][\s]*[.、．）)\s]+`)
	optionParenthesizedPattern = regexp.MustCompile(`^\([A-Z]\)[\s]*`)
	optionFullParenthesized    = regexp.MustCompile(`^（[A-Z]）[\s]*`)
	optionPunctuationPattern   = regexp.MustCompile(`^[:\s\-_]+`)
)

func cleanOptionText(text string) string {
	text = optionTagPattern.ReplaceAllString(text, "")
	text = optionPrefixPattern.ReplaceAllString(text, "")
	text = optionParenthesizedPattern.ReplaceAllString(text, "")
	text = optionFullParenthesized.ReplaceAllString(text, "")
	text = optionPunctuationPattern.ReplaceAllString(text, "")
	return strings.TrimSpace(text)
}

func normalizeCompare(text string) string {
	text = strings.ToUpper(cleanOptionText(text))
	var normalized strings.Builder
	for _, char := range text {
		if unicode.Is(unicode.Han, char) || (char >= 'A' && char <= 'Z') || (char >= '0' && char <= '9') {
			normalized.WriteRune(char)
		}
	}
	return normalized.String()
}

func splitAnswer(answer string) []string {
	parts := strings.FieldsFunc(answer, func(r rune) bool { return r == '#' })
	result := make([]string, 0, len(parts))
	for _, part := range parts {
		if part = strings.TrimSpace(part); part != "" {
			result = append(result, part)
		}
	}
	return result
}
