package account

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

type storedCookie struct {
	Name     string        `json:"name"`
	Value    string        `json:"value"`
	Path     string        `json:"path,omitempty"`
	Domain   string        `json:"domain,omitempty"`
	Expires  time.Time     `json:"expires,omitempty"`
	MaxAge   int           `json:"maxAge,omitempty"`
	Secure   bool          `json:"secure,omitempty"`
	HTTPOnly bool          `json:"httpOnly,omitempty"`
	SameSite http.SameSite `json:"sameSite,omitempty"`
}

func encodeCookies(cookies []*http.Cookie) (string, error) {
	if cookies == nil {
		return "", nil
	}
	stored := make([]storedCookie, 0, len(cookies))
	for _, cookie := range cookies {
		if cookie == nil || strings.TrimSpace(cookie.Name) == "" {
			continue
		}
		stored = append(stored, storedCookie{
			Name: cookie.Name, Value: cookie.Value, Path: cookie.Path, Domain: cookie.Domain,
			Expires: cookie.Expires, MaxAge: cookie.MaxAge, Secure: cookie.Secure,
			HTTPOnly: cookie.HttpOnly, SameSite: cookie.SameSite,
		})
	}
	data, err := json.Marshal(stored)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func decodeCookies(value string) ([]*http.Cookie, error) {
	if strings.TrimSpace(value) == "" {
		return nil, nil
	}
	var stored []storedCookie
	if err := json.Unmarshal([]byte(value), &stored); err != nil {
		return nil, err
	}
	cookies := make([]*http.Cookie, 0, len(stored))
	for _, cookie := range stored {
		if strings.TrimSpace(cookie.Name) == "" {
			continue
		}
		cookies = append(cookies, &http.Cookie{
			Name: cookie.Name, Value: cookie.Value, Path: cookie.Path, Domain: cookie.Domain,
			Expires: cookie.Expires, MaxAge: cookie.MaxAge, Secure: cookie.Secure,
			HttpOnly: cookie.HTTPOnly, SameSite: cookie.SameSite,
		})
	}
	return cookies, nil
}
