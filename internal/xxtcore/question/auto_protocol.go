package question

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const protocolCacheTTL = 10 * time.Minute
const protocolCacheLimit = 256

type protocolCacheEntry struct {
	protocol string
	expires  time.Time
}

var detectedProtocols = struct {
	sync.Mutex
	entries map[[32]byte]protocolCacheEntry
}{entries: make(map[[32]byte]protocolCacheEntry)}

type aiHTTPError struct {
	status int
	body   string
}

func (e *aiHTTPError) Error() string {
	return fmt.Sprintf("HTTP %d: %s", e.status, e.body)
}

func preferredAIProtocol(value string) string {
	parsed, err := url.Parse(strings.TrimSpace(value))
	if err == nil && strings.HasSuffix(strings.TrimRight(parsed.Path, "/"), "/chat/completions") {
		return "chat_completions"
	}
	return "responses"
}

func autoProtocolURL(value, protocol string) string {
	parsed, err := url.Parse(strings.TrimSpace(value))
	if err != nil {
		return value
	}
	path := strings.TrimRight(parsed.Path, "/")
	if protocol == "responses" && strings.HasSuffix(path, "/chat/completions") {
		parsed.Path = strings.TrimSuffix(path, "/chat/completions") + "/responses"
		parsed.RawPath = ""
	} else if protocol == "chat_completions" && strings.HasSuffix(path, "/responses") {
		parsed.Path = strings.TrimSuffix(path, "/responses") + "/chat/completions"
		parsed.RawPath = ""
	}
	return parsed.String()
}

func protocolCacheKey(provider ResponsesProvider) [32]byte {
	data, _ := json.Marshal([]string{strings.TrimSpace(provider.BaseURL), provider.APIKey, provider.Model})
	return sha256.Sum256(data)
}

func cachedAIProtocol(key [32]byte) string {
	detectedProtocols.Lock()
	defer detectedProtocols.Unlock()
	entry := detectedProtocols.entries[key]
	if !time.Now().Before(entry.expires) {
		delete(detectedProtocols.entries, key)
		return ""
	}
	return entry.protocol
}

func cacheAIProtocol(key [32]byte, protocol string) {
	detectedProtocols.Lock()
	defer detectedProtocols.Unlock()
	now := time.Now()
	if len(detectedProtocols.entries) >= protocolCacheLimit {
		for cached, entry := range detectedProtocols.entries {
			if !now.Before(entry.expires) {
				delete(detectedProtocols.entries, cached)
			}
		}
		if len(detectedProtocols.entries) >= protocolCacheLimit {
			for cached := range detectedProtocols.entries {
				delete(detectedProtocols.entries, cached)
				break
			}
		}
	}
	detectedProtocols.entries[key] = protocolCacheEntry{protocol: protocol, expires: now.Add(protocolCacheTTL)}
}

func chatWithAutoProtocol(ctx context.Context, provider ResponsesProvider, messages AIChatMessages, validate func(string) error) (string, error) {
	return chatWithAutoProtocolObserved(ctx, provider, messages, validate, nil)
}

func chatWithAutoProtocolObserved(ctx context.Context, provider ResponsesProvider, messages AIChatMessages, validate func(string) error, observe ResponsesAttemptObserver) (string, error) {
	key := protocolCacheKey(provider)
	protocol := cachedAIProtocol(key)
	if protocol == "" {
		protocol = preferredAIProtocol(provider.BaseURL)
	}
	firstProvider := provider
	firstProvider.BaseURL = autoProtocolURL(provider.BaseURL, protocol)
	content, firstErr := chatWithProtocolObserved(ctx, firstProvider, protocol, messages, validate, observe)
	if firstErr == nil {
		cacheAIProtocol(key, protocol)
		return content, nil
	}
	if !unsupportedAIProtocol(firstErr) || ctx.Err() != nil {
		return "", firstErr
	}
	if protocol == "responses" {
		protocol = "chat_completions"
	} else {
		protocol = "responses"
	}
	provider.BaseURL = autoProtocolURL(provider.BaseURL, protocol)
	content, err := chatWithProtocolObserved(ctx, provider, protocol, messages, validate, observe)
	if err != nil {
		return "", errors.Join(firstErr, err)
	}
	cacheAIProtocol(key, protocol)
	return content, nil
}

func unsupportedAIProtocol(err error) bool {
	var response *aiHTTPError
	if !errors.As(err, &response) {
		return false
	}
	if response.status != http.StatusNotFound && response.status != http.StatusMethodNotAllowed && response.status != http.StatusNotImplemented && response.status != http.StatusBadRequest && response.status != http.StatusUnprocessableEntity {
		return false
	}
	body := strings.ToLower(response.body)
	if strings.Contains(body, "model") || strings.Contains(body, "模型") {
		return false
	}
	if response.status == http.StatusNotFound || response.status == http.StatusMethodNotAllowed || response.status == http.StatusNotImplemented {
		return true
	}
	var payload struct {
		Error struct {
			Code string `json:"code"`
			Type string `json:"type"`
		} `json:"error"`
	}
	if json.Unmarshal([]byte(response.body), &payload) == nil {
		for _, code := range []string{payload.Error.Code, payload.Error.Type} {
			switch strings.ToLower(code) {
			case "unsupported_protocol", "unsupported_endpoint", "unsupported_api", "endpoint_not_found":
				return true
			}
		}
	}
	mentionsProtocol := strings.Contains(body, "responses") || strings.Contains(body, "chat/completions") || strings.Contains(body, "chat completions")
	return mentionsProtocol && (strings.Contains(body, "not supported") || strings.Contains(body, "unsupported") || strings.Contains(body, "not implemented"))
}
