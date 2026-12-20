package aggregation

import (
	"strings"
	"testing"
)

const workSingleQuestionHTML = `<div class="singleQuesId" data="42"><span class="focusSpan" aria-label="1. 单选题"></span><div class="ans-cc timuStyle fontLabel workWrap">测试题干</div><div class="centerSpan" id="A">甲</div><div class="centerSpan" id="B">乙</div></div><input id="questionId" value="42"><input name="type42" value="0"><input name="workRelationAnswerId" value="record"><input name="encWork" value="token"><input name="index" value="0">`

func TestWorkQuestionParsesMobilePageAndRejectsOtherPages(t *testing.T) {
	q, err := HtmlWorkQuestionTurnEntity(workSingleQuestionHTML)
	if err != nil || q.QuestionId != "42" || q.AnswerId != "record" || q.Question.Content != "测试题干" || len(q.Question.Options) != 2 {
		t.Fatalf("q=%+v err=%v", q, err)
	}
	for _, html := range []string{`<html>请重新登录</html>`, strings.Replace(workSingleQuestionHTML, `value="0"`, `value="99"`, 1), strings.Replace(workSingleQuestionHTML, `data="42"`, `data="43"`, 1), workSingleQuestionHTML + `<div class="singleQuesId" data="43"></div>`} {
		if _, err := HtmlWorkQuestionTurnEntity(html); err == nil {
			t.Fatal("accepted invalid/whole paper page")
		}
	}
}
func TestWorkEntrySupportsNoAnswerRecordBeforeFirstEntry(t *testing.T) {
	cpi, answer, enc := extractParams(`function jump(){ var url='/work/phone/doHomeWork?cpi=17&enc=abcdef'; }`)
	if cpi != "17" || answer != "" || enc != "abcdef" {
		t.Fatalf("%q %q %q", cpi, answer, enc)
	}
	work := Work{CourseId: "course", ClazzId: "class", TaskRefId: "work"}
	q, _ := HtmlWorkQuestionTurnEntity(workSingleQuestionHTML)
	if err := work.applyQuestionContext(&q); err != nil {
		t.Fatal(err)
	}
	if q.AnswerId != "record" {
		t.Fatal("first entry record lost")
	}
	q.AnswerId = "other"
	work.AnswerId = "record"
	if err := work.applyQuestionContext(&q); err == nil {
		t.Fatal("accepted mismatched answer record")
	}
}

func TestWorkPageAdapterUsesOnlyVerifiedSingleQuestionRoute(t *testing.T) {
	html := `<form id="submitTest" method="post" action="#">` + workSingleQuestionHTML + `<input name="courseId" value="course"><input name="classId" value="class"><input name="workRelationId" value="work"><input name="cpi" value="17"><input name="enc" value="abcdef"></form><span aria-label="共21题 第1题"></span><script>var ajax_url = _HOST_CP2_ + "/work/phone/doNormalHomeWorkSubmit?tempSave=" + tempSave;</script>`
	target := "https://mooc1-api.chaoxing.com/mooc-ans/work/phone/doHomeWork?workId=work&courseId=course&classId=class&cpi=17"
	work := Work{CourseId: "course", ClazzId: "class", TaskRefId: "work"}
	if err := parseWorkPageAdapter(html, target, &work); err != nil {
		t.Fatal(err)
	}
	if !work.UsePageAdapter || work.QuestionTotal != 21 || work.AnswerId != "record" || work.SaveURL != "https://mooc1-api.chaoxing.com/mooc-ans/work/phone/doNormalHomeWorkSubmit" {
		t.Fatalf("work=%+v", work)
	}
	for _, tc := range []struct{ html, target string }{
		{strings.Replace(html, "共21题 第1题", "单题", 1), target},
		{strings.Replace(html, "doNormalHomeWorkSubmit", "inventedEndpoint", 1), target},
		{strings.Replace(html, `value="work"`, `value="other"`, 1), target},
		{html, "https://evil.example/mooc-ans/work/phone/doHomeWork"},
		{strings.Replace(html, `id="submitTest"`, `id="form1"`, 1), target},
	} {
		candidate := Work{CourseId: "course", ClazzId: "class", TaskRefId: "work"}
		if err := parseWorkPageAdapter(tc.html, tc.target, &candidate); err == nil {
			t.Fatal("accepted unsafe or incomplete page")
		}
	}
}
