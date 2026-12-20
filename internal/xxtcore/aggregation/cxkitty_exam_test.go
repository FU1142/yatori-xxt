package aggregation

import (
	"strings"
	"testing"
)

func TestCxKittyAnswerSheetCountDoesNotGuess(t *testing.T) {
	total, err := parseExamAnswerSheetTotal(`<ul><h4 class="cardTit">一、单选题</h4><li data="0" class="complated"></li><li data="1"></li></ul><ul><h4 class="cardTit">二、判断题</h4><li data="2"></li></ul>`)
	if err != nil || total != 3 {
		t.Fatalf("total=%d err=%v", total, err)
	}
	for _, html := range []string{`<p>not a sheet</p>`, `<ul><li data="1"></li></ul>`, `<ul><li data="0"></li><li data="0"></li></ul>`, `<ul><li data="x"></li></ul>`} {
		if _, err := parseExamAnswerSheetTotal(html); err == nil {
			t.Fatalf("accepted=%s", html)
		}
	}
}

func TestCxKittyExamReportsCoverAndStartRestrictions(t *testing.T) {
	err := examStartError(`<p class="blankTips">验证码错误！</p>`)
	if err == nil || !strings.Contains(err.Error(), "验证码错误") {
		t.Fatalf("err=%v", err)
	}
	for _, code := range []string{"4", "6"} {
		_, err := HtmlQuestionTurnEntity(`<div class="questionWrap" data="1"><input name="questionId" value="1"><input name="type1" value="` + code + `"><div class="tit">题目</div></div>`)
		if err == nil || !strings.Contains(err.Error(), "不支持的题型") {
			t.Fatalf("err=%v", err)
		}
	}
}
