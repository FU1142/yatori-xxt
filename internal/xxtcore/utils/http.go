package utils

import (
	"net/http"
)

const (
	DefaultUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/143.0.0.0 Safari/537.36 Edg/143.0.0.0"
)

func CookiesAddNoRepetition(addTarget *[]*http.Cookie, oldTarget []*http.Cookie) {
	for i := range oldTarget {
		flag := false
		for i2 := range *addTarget {
			if oldTarget[i].Name == (*addTarget)[i2].Name {
				(*addTarget)[i2] = oldTarget[i]
				flag = true
				break
			}
		}
		if !flag {
			*addTarget = append(*addTarget, oldTarget[i])
		}
	}
}

func CookiesFiltration(keys []string, cookies []*http.Cookie) []*http.Cookie {
	res := make([]*http.Cookie, 0)
	for i := range cookies {
		for i2 := range keys {
			if cookies[i].Name == keys[i2] {
				res = append(res, cookies[i])
			}
		}
	}
	return res
}
