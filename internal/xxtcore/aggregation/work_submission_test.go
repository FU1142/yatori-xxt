package aggregation

import (
	"strings"
	"testing"

	"github.com/PuerkitoBio/goquery"
)

func TestWorkSubmissionAvailability(t *testing.T) {
	for _, tc := range []struct {
		name, html     string
		known, allowed bool
	}{
		{"start", `<input value="开始答题" onclick="jump()">`, true, true},
		{"continue", `<input value="继续答题" onclick="jump()">`, true, true},
		{"late", `<input value="补交" onclick="jump()">`, true, true},
		{"closed", `<input value="查看详情" onclick="look()">`, true, false},
		{"review", `<span onclick="look()">查看详情</span>`, true, false},
		{"disabled", `<input value="开始答题" disabled onclick="jump()">`, true, false},
		{"unknown", `<p>未交</p>`, false, false},
		{"both", `<span onclick="look()">查看详情</span><input onclick="jump()">`, true, true},
		{"both reversed", `<input onclick="jump()"><span onclick="look()">查看详情</span>`, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc, err := goquery.NewDocumentFromReader(strings.NewReader(tc.html))
			if err != nil {
				t.Fatal(err)
			}
			got := parseWorkSubmissionAvailability(doc)
			if (got != nil) != tc.known || got != nil && *got != tc.allowed {
				t.Fatalf("availability = %v", got)
			}
		})
	}
}
