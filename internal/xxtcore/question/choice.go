package question

import (
	"regexp"
	"sort"
	"strings"
)

var optionLabelPattern = regexp.MustCompile(`^\s*[A-Za-z]\s*[.、．)）:：]\s*`)

func OptionKey(answer string, options []string) (string, bool) {
	answer = strings.TrimSpace(answer)
	if answer == "" {
		return "", false
	}
	label := answer
	if stripped := strings.TrimSpace(optionLabelPattern.ReplaceAllString(answer, "")); stripped != "" {
		label = stripped
	}
	if len(label) == 1 {
		letter := strings.ToUpper(label)
		if letter[0] >= 'A' && letter[0] < 'A'+byte(len(options)) {
			return letter, true
		}
	}
	for index, option := range options {
		if index >= 26 {
			break
		}
		text := strings.TrimSpace(option)
		if text == label || strings.TrimSpace(optionLabelPattern.ReplaceAllString(text, "")) == label {
			return string(rune('A' + index)), true
		}
	}
	return "", false
}

func SortMultipleChoiceAnswer(answer string) string {
	letters := []rune(answer)
	sort.Slice(letters, func(i, j int) bool { return letters[i] < letters[j] })
	return string(letters)
}
