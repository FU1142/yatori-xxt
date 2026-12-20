package question

import (
	"strings"
)

type AIChatMessages struct {
	Messages []Message `json:"messages"`
}

type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

func normalizeJSONAnswerContent(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return s
	}

	s = strings.ReplaceAll(s, "```json", "")
	s = strings.ReplaceAll(s, "```JSON", "")
	s = strings.ReplaceAll(s, "```", "")
	s = strings.TrimSpace(s)

	for {
		lower := strings.ToLower(s)
		start := strings.Index(lower, "<think>")
		if start == -1 {
			break
		}
		end := strings.Index(lower[start:], "</think>")
		if end == -1 {
			s = strings.TrimSpace(s[:start])
			break
		}
		end = start + end + len("</think>")
		s = strings.TrimSpace(s[:start] + " " + s[end:])
	}

	l := strings.Index(s, "[")
	r := strings.LastIndex(s, "]")
	if l != -1 && r != -1 && r > l {
		return strings.TrimSpace(s[l : r+1])
	}
	return strings.TrimSpace(s)
}

func NormalizeJSONAnswerContent(raw string) string {
	return normalizeJSONAnswerContent(raw)
}
