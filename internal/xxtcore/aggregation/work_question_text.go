package aggregation

import (
	"regexp"
	"strings"

	"github.com/PuerkitoBio/goquery"
	"golang.org/x/net/html"
)

func extractWorkQuestionText(doc *goquery.Document) string {
	title := doc.Find(".Py-m1-title").First()
	content := title.Find(".workTextWrap").First()
	if content.Length() == 0 {
		content = title.Clone()
		content.Find(".quesNum, .score, .fr, script, style").Remove()
	}
	var text strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.TextNode {
			text.WriteString(n.Data)
			return
		}
		if n.Type != html.ElementNode {
			return
		}
		attr := func(key string) string {
			for _, a := range n.Attr {
				if a.Key == key {
					return a.Val
				}
			}
			return ""
		}
		switch n.Data {
		case "script", "style":
			return
		case "img":
			src := attr("src")
			if src == "" {
				src = attr("data-src")
			}
			text.WriteString(" [Image: " + src + " " + attr("alt") + "] ")
			return
		case "br":
			text.WriteString("\n")
			return
		case "input":
			if attr("type") != "hidden" {
				text.WriteString(" ____ ")
			}
			return
		case "u":
			if strings.TrimSpace(goquery.NewDocumentFromNode(n).Text()) == "" {
				text.WriteString(" ____ ")
				return
			}
		}
		if n.Data == "p" || n.Data == "div" {
			text.WriteByte('\n')
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	for _, n := range content.Nodes {
		walk(n)
	}
	result := strings.TrimSpace(text.String())
	result = regexp.MustCompile(`^\s*(?:\d+[.、]\s*)?\[[^\]]+\]\s*`).ReplaceAllString(result, "")
	return cleanText(result)
}
