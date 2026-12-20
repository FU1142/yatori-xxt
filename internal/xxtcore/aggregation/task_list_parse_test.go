package aggregation

import (
	"strings"
	"testing"
)

func TestHtmlQuestionTurnEntityRejectsEntryAndEmptyQuestion(t *testing.T) {
	for _, html := range []string{
		`<div>仅APP可参加</div>`,
		`<input id="questionId" value="q1"><div class="questionWrap" data="q1"></div>`,
		`<input id="questionId" value="q1"><input name="typeq1" value="0"><div class="questionWrap" data="q1"><div class="tit"></div></div>`,
	} {
		_, err := HtmlQuestionTurnEntity(html)
		if err == nil || !strings.Contains(err.Error(), html) {
			t.Fatalf("html=%s error=%v", html, err)
		}
	}
}

func TestExamQuestionSelectsCurrentBlockAndSupportsNamedFields(t *testing.T) {
	html := `<input name="questionId" value="q1"><input name="courseId" value="page-course"><input name="classId" value="page-class"><input name="cpi" value="page-cpi"><div class="questionWrap" data="q1"><input name="typeq1" value="2"><input name="typeNameq1" value="填空题"><div class="tit"><span aria-label="题干">题干</span><p>当前题</p><img src="https://example.com/question.png"></div></div><div class="questionWrap" data="q2"><input name="typeq2" value="0"><div class="tit">其他题</div></div>`
	question, err := HtmlQuestionTurnEntity(html)
	if err != nil || question.QuestionId != "q1" || !strings.Contains(question.Question.Content, "当前题") || !strings.Contains(question.Question.Content, "question.png") || strings.Contains(question.Question.Content, "其他题") || question.CourseId != "page-course" || question.ClassId != "page-class" || question.Cpi != "page-cpi" {
		t.Fatalf("question=%+v error=%v", question, err)
	}
}

func TestExamContextPreservesPageFieldsAndFillsMissingFields(t *testing.T) {
	exam := Exam{CourseId: "course-1", ClazzId: "class-1", Cpi: "cpi-1", UserId: "user-1", ExamRelationId: "paper-1", AnswerId: "answer-1", SaveURL: "/exam-ans/submit"}
	question := ExamQuestion{}
	question.CourseId = "course-1"
	question.UserId = "page-user"
	question.SaveURL = "/exam-ans/pageSubmit"
	if err := exam.applyQuestionContext(&question); err != nil {
		t.Fatal(err)
	}
	if question.CourseId != "course-1" || question.ClassId != "class-1" || question.Cpi != "cpi-1" || question.UserId != "user-1" || question.SaveURL != "/exam-ans/pageSubmit" || question.TestPaperId != "paper-1" || question.TestUserRelationId != "answer-1" {
		t.Fatalf("question=%+v", question)
	}
	question.TestPaperId = "different-paper"
	if err := exam.applyQuestionContext(&question); err == nil {
		t.Fatal("mismatched exam page accepted")
	}
}

func TestExamQuestionParsesSupportedTypes(t *testing.T) {
	for _, tc := range []struct{ code, expected, options string }{
		{"1", "多选题", `<div class="answerList radioList" name="A"><div class="answerInfo"><cc>甲</cc></div></div><div class="answerList radioList" name="B"><div class="answerInfo"><cc>乙</cc></div></div>`},
		{"2", "填空题", `<div class="completionList"><span class="grayTit">第一空</span></div>`},
		{"3", "判断题", `<div class="answerList"><span class="No">A</span><div class="answerInfo">正确</div></div><div class="answerList"><span class="No">B</span><div class="answerInfo">错误</div></div>`},
	} {
		t.Run(tc.code, func(t *testing.T) {
			html := `<input name="questionId" value="q1"><div class="questionWrap" data="q1"><input name="typeq1" value="` + tc.code + `"><div class="tit"><p>试题正文</p></div>` + tc.options + `</div>`
			question, err := HtmlQuestionTurnEntity(html)
			if err != nil || question.Question.Content != "试题正文" || question.Question.Type != tc.expected {
				t.Fatalf("question=%+v err=%v", question, err)
			}
			if tc.options != "" && len(question.Question.Options) == 0 {
				t.Fatal("question options lost")
			}
		})
	}
}
