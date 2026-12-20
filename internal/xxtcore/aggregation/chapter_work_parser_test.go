package aggregation

import (
	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/question"
	"strings"
	"testing"
)

const chapterWorkFixture = `<h3 class="chapter-title">章节测试</h3><form id="chapter" action="/mooc-ans/work/addStudentWorkNew?originJobId=job">
<input type="hidden" id="workAnswerId" name="workAnswerId" value="record">
<input type="hidden" id="totalQuestionNum" name="totalQuestionNum" value="18d912d591ab3760c2aeef0b63a7f323">
<input type="hidden" id="workRelationId" name="workRelationId" value="relation">
<input type="hidden" id="enc_work" name="enc_work" value="token">
<input type="hidden" id="fullScore" name="fullScore" value="100">
<input type="hidden" name="workTimesEnc" value="page-time">
<div class="Py-mian1" data="11"><div class="Py-m1-title"><span class="quesType">[判断题]</span><span class="workTextWrap">判断题干</span></div></div>
<div class="Py-mian1" data="22"><div class="Py-m1-title"><span class="quesType">[单选题]</span><span class="workTextWrap">选择题干</span></div><ul class="answerList"><li><em>A</em><cc>甲</cc></li><li><em>B</em><cc>乙</cc></li></ul></div>
<div class="Py-mian1" data="33"><div class="Py-m1-title"><span class="quesType">[填空题]</span><span class="workTextWrap">填空题干</span></div><ul class="blankList2"><p>第一空:</p><p>第二空:</p></ul></div>
<div class="Py-mian1" data="44"><input id="answertype44" value="4"><div class="Py-m1-title"><span class="quesType">[简答题]</span><span class="workTextWrap">简答题干</span></div></div>
<div class="Py-mian1" data="55"><div class="Py-m1-title"><span class="quesType">[名词解释]</span><span class="workTextWrap">名词题干</span></div></div>
<div class="Py-mian1" data="66"><div class="Py-m1-title"><span class="quesType">[论述题]</span><span class="workTextWrap">论述题干</span></div></div>
<div class="Py-mian1" data="88"><input id="answertype88" value="8"><div class="Py-m1-title"><span class="quesType">[其它]</span><span class="workTextWrap">其它题干</span></div></div>
<div class="Py-mian1" data="99"><div class="Py-m1-title"><span class="quesType">[连线题]</span><span class="workTextWrap">连线题干</span></div><ul class="answerList-line"><li>左项</li></ul><ul class="answerList-line"><li>右项</li></ul></div>
</form>`

func TestChapterWorkPreservesOpaqueFieldsAndSupportsCoreTypes(t *testing.T) {
	paper, err := ParseChapterWorkQuestion(chapterWorkFixture)
	if err != nil {
		t.Fatal(err)
	}
	if paper.TotalQuestionNum != "18d912d591ab3760c2aeef0b63a7f323" || paper.AnswerWQBID != "11,22,33,44,55,66,88,99" || paper.WorkAnswerId != "record" {
		t.Fatalf("submission context lost: %+v", paper)
	}
	if paper.SubmitURL != "/mooc-ans/work/addStudentWorkNew?originJobId=job" || len(paper.SubmitFields["workTimesEnc"]) != 1 || paper.SubmitFields["workTimesEnc"][0] != "page-time" {
		t.Fatalf("page form lost: %+v", paper)
	}
	if len(paper.Choice) != 1 || paper.Choice[0].Options["B"] != "乙" || len(paper.Judge) != 1 || len(paper.Fill) != 1 || len(paper.Fill[0].OpFromAnswer) != 2 ||
		len(paper.Short) != 1 || len(paper.TermExplanation) != 1 || len(paper.Essay) != 1 || len(paper.Other) != 1 || len(paper.Matching) != 1 {
		t.Fatalf("missing parsed types: %+v", paper)
	}
}

func TestChapterWorkAcceptsNumericTotalWithoutTreatingItAsCount(t *testing.T) {
	page := strings.Replace(chapterWorkFixture, "18d912d591ab3760c2aeef0b63a7f323", "123456789", 1)
	if _, err := ParseChapterWorkQuestion(page); err != nil {
		t.Fatal(err)
	}
}

func TestChapterWorkAlsoParsesModernMobileForm(t *testing.T) {
	paper, err := ParseChapterWorkQuestion(`<html><head><title>作业</title></head><body><h3 class="py-Title">单元作业</h3><form id="form1"><input id="workAnswerId" value="57006888"><input id="totalQuestionNum" value="3"><input id="workRelationId" value="55339402"><input id="fullScore" value="100"><input id="enc_work" value="work-enc"><input id="courseId" value="course"><input id="classId" value="class"><input id="oldWorkId" value="original-work"><input id="jobid" value="job"><input id="knowledgeid" value="knowledge"><div class="Py-mian1" data="untrusted"><input id="answertype11" value="3"><div class="Py-m1-title"><span>1.</span><span class="quesType">[判断题]</span><span class="workTextWrap">第一题</span></div><input class="answerInput" value=""></div><div class="Py-mian1"><input id="answertype22" value="0"><div class="Py-m1-title"><span class="quesType">[单选题]</span><span class="workTextWrap">第二题</span></div><ul><li class="more-choose-item"><em class="choose-opt" id-param="A"></em><div class="choose-desc"><cc>选项甲</cc></div></li><li class="more-choose-item"><em class="choose-opt" id-param="B"></em><div class="choose-desc"><cc>选项乙</cc></div></li></ul></div><div class="Py-mian1"><input id="answertype33" value="2"><div class="Py-m1-title"><span class="quesType">[填空题]</span><span class="workTextWrap">第三题</span></div><ul class="blankList2"><li><span>第一空</span><input class="blankInp2" value=""></li></ul></div></form></body></html>`)
	if err != nil {
		t.Fatal(err)
	}
	if paper.AnswerWQBID != "11,22,33" || paper.Choice[0].Type != question.SingleChoice || paper.Choice[0].Options["A"] != "选项甲" || len(paper.Fill[0].OpFromAnswer) != 1 {
		t.Fatalf("modern mobile page = %+v", paper)
	}
}

func TestChapterWorkJournalEntryUsesNumberedEditorsAndRetainsType(t *testing.T) {
	paper, err := ParseChapterWorkQuestion(`<div class="Py-mian1" data="9"><input id="answertype9" value="9"><div class="Py-m1-title"><span class="quesType">[分录题]</span><p>分录题干</p></div><ul><p>第一空:</p><div><textarea name="answer91"></textarea></div><p>第二空:</p><div><textarea name="answer92"></textarea></div></ul></div>`)
	if err != nil {
		t.Fatal(err)
	}
	if len(paper.Fill) != 1 || len(paper.Fill[0].OpFromAnswer) != 2 || paper.SubmitFields["answertype9"][0] != "9" {
		t.Fatalf("paper=%+v", paper)
	}
}

func TestChapterWorkRejectsUnreliableQuestionMetadata(t *testing.T) {
	for _, tc := range []struct{ name, page, want string }{
		{"missing ID", strings.Replace(chapterWorkFixture, `data="11"`, "", 1), "题号"},
		{"duplicate ID", strings.Replace(chapterWorkFixture, `data="22"`, `data="11"`, 1), "题号"},
		{"unknown label", strings.Replace(chapterWorkFixture, "[判断题]", "[未知类型]", 1), "不支持题型"},
		{"unknown code", strings.Replace(chapterWorkFixture, `id="answertype44" value="4"`, `id="answertype44" value="99"`, 1), "不支持题型"},
		{"no blanks", strings.Replace(chapterWorkFixture, `<p>第一空:</p><p>第二空:</p>`, "", 1), "缺少填空项"},
		{"blank tips", `<p class="blankTips">无效的权限,code=2</p>`, "无效的权限"},
		{"empty", "", "响应为空"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseChapterWorkQuestion(tc.page)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err=%v, want %s", err, tc.want)
			}
		})
	}
}
