package api

import "net/http"

const maxChapterWorkQuestionResponseBytes = 8 << 20

type ChapterWorkQuestionResponse struct {
	Endpoint      string      `json:"endpoint"`
	StatusCode    int         `json:"statusCode"`
	Header        http.Header `json:"headers"`
	Body          string      `json:"body"`
	BodyTruncated bool        `json:"bodyTruncated,omitempty"`
}
