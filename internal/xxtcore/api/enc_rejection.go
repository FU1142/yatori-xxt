package api

import (
	"encoding/json"
	"errors"
	"strings"
)

var ErrEncRejected = errors.New("学习通明确拒绝写入: enc error")

func IsExplicitEncRejection(body string) bool {
	var payload map[string]any
	if json.Unmarshal([]byte(body), &payload) != nil {
		return false
	}
	switch status := payload["status"].(type) {
	case bool:
		if status {
			return false
		}
	case string:
		switch strings.ToLower(strings.TrimSpace(status)) {
		case "false", "fail", "failed", "error":
		default:
			return false
		}
	default:
		return false
	}
	for _, key := range []string{"msg", "message", "error", "errorMsg"} {
		if message, ok := payload[key].(string); ok && strings.Contains(strings.ToLower(message), "enc error") {
			return true
		}
	}
	return false
}
