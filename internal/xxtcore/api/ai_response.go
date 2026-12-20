package api

import (
	"bufio"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"strings"
)

func readAIStream(r io.Reader) (string, error) {
	reader := bufio.NewReader(r)
	var answer, wire strings.Builder
	var frameErr error
	for {
		line, readErr := reader.ReadString('\n')
		wire.WriteString(line)
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "data:") {
			line = strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		}
		for _, part := range strings.Split(line, "$_$") {
			part = strings.TrimSpace(part)
			metadata := strings.TrimPrefix(part, ":")
			if part == "" || metadata == "server-heartbeat" || strings.HasPrefix(metadata, "server-current-chatid") {
				continue
			}
			var chunk struct {
				Type    string `json:"type"`
				Content string `json:"content"`
			}
			if err := json.Unmarshal([]byte(part), &chunk); err != nil {
				frameErr = err
				continue
			}
			if chunk.Type == "coreAnswer" {
				answer.WriteString(chunk.Content)
			}
		}
		if readErr != nil {
			if readErr != io.EOF {
				return answer.String(), fmt.Errorf("读取学习通 AI 流式响应失败: %w；响应体: %s", readErr, wire.String())
			}
			if frameErr != nil {
				return answer.String(), fmt.Errorf("解析学习通 AI 流式响应失败: %w；响应体: %s", frameErr, wire.String())
			}
			if answer.Len() == 0 {
				return "", fmt.Errorf("学习通 AI 回复为空；响应体: %s", wire.String())
			}
			return answer.String(), nil
		}
	}
}

func decodeXXTAIAnswer(raw string) (XXTAIAnswerResult, error) {
	result := XXTAIAnswerResult{Raw: raw}
	value := strings.TrimSpace(raw)
	if strings.HasPrefix(value, "```") && strings.HasSuffix(value, "```") {
		if first := strings.IndexByte(value, '\n'); first >= 0 {
			language := strings.TrimSpace(value[3:first])
			if language == "" || strings.EqualFold(language, "json") {
				value = strings.TrimSpace(value[first+1 : len(value)-3])
			}
		}
	}
	if !json.Valid([]byte(value)) {
		value = html.UnescapeString(value)
	}
	if err := json.Unmarshal([]byte(value), &result.Answers); err != nil {
		return result, fmt.Errorf("解析学习通 AI 回复失败: %w", err)
	}
	if len(result.Answers) == 0 {
		return result, fmt.Errorf("学习通 AI 回复答案为空")
	}
	for _, answer := range result.Answers {
		if strings.TrimSpace(answer) == "" {
			return result, fmt.Errorf("学习通 AI 回复包含空答案")
		}
	}
	return result, nil
}
