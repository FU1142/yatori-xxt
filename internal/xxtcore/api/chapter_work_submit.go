package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/question"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

func (cache *Session) SubmitChapterWorkContext(ctx context.Context, paper Question, temporary bool) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	for _, field := range []struct{ name, value string }{
		{"courseId", paper.CourseId}, {"classId", paper.ClassId},
		{"workAnswerId", paper.WorkAnswerId}, {"totalQuestionNum", paper.TotalQuestionNum},
		{"workRelationId", paper.WorkRelationId}, {"enc_work", paper.Enc_work},
	} {
		if field.value == "" {
			return "", fmt.Errorf("章节测试缺少提交参数 %s", field.name)
		}
	}
	values := make(url.Values, len(paper.SubmitFields))
	for key, items := range paper.SubmitFields {
		values[key] = append([]string(nil), items...)
	}
	for key, value := range map[string]string{
		"courseId": paper.CourseId, "classId": paper.ClassId, "api": paper.Api,
		"workAnswerId": paper.WorkAnswerId, "answerId": paper.AnswerId,
		"totalQuestionNum": paper.TotalQuestionNum, "fullScore": paper.FullScore,
		"knowledgeid": paper.Knowledgeid, "oldSchoolId": paper.OldSchoolId,
		"oldWorkId": paper.OldWorkId, "jobid": paper.JobId,
		"workRelationId": paper.WorkRelationId, "enc_work": paper.Enc_work,
		"userId": cache.UserID, "cpi": paper.Cpi,
	} {
		values.Set(key, value)
	}
	values.Set("pyFlag", "")
	if temporary {
		values.Set("pyFlag", "1")
	}
	ids := make(map[string]bool)
	add := func(id, code string) error {
		if strings.TrimSpace(id) == "" || ids[id] {
			return errors.New("章节测试题号缺失或重复")
		}
		ids[id] = true
		values.Set("answertype"+id, code)
		values.Del("answer" + id)
		return nil
	}
	for _, q := range paper.Choice {
		if q.Type != question.SingleChoice && q.Type != question.MultipleChoice {
			return "", errors.New("章节测试选择题类型无效")
		}
		code := "0"
		if q.Type == question.MultipleChoice {
			code = "1"
		}
		if err := add(q.Qid, code); err != nil {
			return "", err
		}
		var options []string
		for key := 'A'; key <= 'Z'; key++ {
			if option, ok := q.Options[string(key)]; ok {
				options = append(options, option)
			}
		}
		if len(options) < 2 {
			return "", errors.New("章节测试选择题缺少选项")
		}
		answer := ""
		for _, item := range q.Answers {
			code, ok := question.OptionKey(item, options)
			if !ok {
				return "", fmt.Errorf("章节测试答案 %q 无法匹配页面选项", item)
			}
			answer += code
		}
		if code == "1" {
			answer = question.SortMultipleChoiceAnswer(answer)
		}
		if len(q.Answers) > 0 {
			values.Set("answer"+q.Qid, answer)
		}
	}
	for _, q := range paper.Judge {
		if err := add(q.Qid, "3"); err != nil {
			return "", err
		}
		if len(q.Answers) > 0 {
			answer := q.Answers[0]
			switch answer {
			case "正确", "对", "true":
				answer = "true"
			case "错误", "错", "false":
				answer = "false"
			default:
				return "", fmt.Errorf("章节测试判断题答案无效: %s", answer)
			}
			values.Set("answer"+q.Qid, answer)
		}
	}
	for _, q := range paper.Fill {
		code := "2"
		if values.Get("answertype"+q.Qid) == "9" {
			code = "9"
		}
		if err := add(q.Qid, code); err != nil {
			return "", err
		}
		values.Set("tiankongsize"+q.Qid, strconv.Itoa(len(q.OpFromAnswer)))
		for i, answer := range q.OpFromAnswer {
			values.Set("answer"+q.Qid+strconv.Itoa(i+1), answer)
		}
	}
	addText := func(id, code string, answers map[string][]string) error {
		if err := add(id, code); err != nil {
			return err
		}
		for _, answer := range answers {
			if len(answer) > 0 {
				values.Set("answer"+id, answer[0])
			}
		}
		return nil
	}
	for _, q := range paper.Short {
		if err := addText(q.Qid, "4", q.OpFromAnswer); err != nil {
			return "", err
		}
	}
	for _, q := range paper.TermExplanation {
		if err := addText(q.Qid, "5", q.OpFromAnswer); err != nil {
			return "", err
		}
	}
	for _, q := range paper.Essay {
		if err := addText(q.Qid, "6", q.OpFromAnswer); err != nil {
			return "", err
		}
	}
	for _, q := range paper.Other {
		if err := addText(q.Qid, "8", q.OpFromAnswer); err != nil {
			return "", err
		}
	}
	values.Del("dept")
	for _, q := range paper.Matching {
		if err := add(q.Qid, "11"); err != nil {
			return "", err
		}
		type selection struct {
			Name    int    `json:"name"`
			Content string `json:"content"`
		}
		selections := make([]selection, 0, len(q.Answers))
		for i, answer := range q.Answers {
			_, right, ok := strings.Cut(answer, "->")
			if !ok {
				return "", errors.New("章节测试连线题答案格式无效")
			}
			code, ok := question.OptionKey(right, q.Selects)
			if !ok {
				return "", fmt.Errorf("章节测试连线题答案 %q 无法匹配选项", right)
			}
			selections = append(selections, selection{Name: i + 1, Content: code})
			values.Add("dept", code)
		}
		encoded, err := json.Marshal(selections)
		if err != nil {
			return "", err
		}
		values.Set("answer"+q.Qid, url.QueryEscape(string(encoded)))
	}
	if len(ids) == 0 || paper.AnswerWQBID == "" {
		return "", errors.New("章节测试缺少题目或题号顺序")
	}
	for _, id := range strings.Split(paper.AnswerWQBID, ",") {
		if !ids[id] {
			return "", errors.New("章节测试题号顺序与题目不一致")
		}
		delete(ids, id)
	}
	if len(ids) != 0 {
		return "", errors.New("章节测试题号顺序不完整")
	}
	values.Set("answerwqbid", paper.AnswerWQBID)
	target, err := chapterWorkSubmitURL(paper, temporary)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, strings.NewReader(values.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", GetUA("mobile"))
	req.Header.Set("Accept", "*/*")
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for _, cookie := range cache.cookies {
		req.AddCookie(cookie)
	}
	return cache.sendChapterWorkSubmission(cache.requestClient(), req)
}

func chapterWorkSubmitURL(paper Question, temporary bool) (string, error) {
	base, _ := url.Parse("https://mooc1-api.chaoxing.com")
	action := paper.SubmitURL
	if strings.TrimSpace(action) == "" {
		action = "https://mooc1.chaoxing.com/mooc-ans/work/addStudentWorkNew"
	}
	reference, err := url.Parse(action)
	if err != nil {
		return "", fmt.Errorf("解析章节测试提交地址失败: %w", err)
	}
	target := base.ResolveReference(reference)
	if target.Scheme != "https" || target.User != nil ||
		(target.Host != "mooc1-api.chaoxing.com" && target.Host != "mooc1.chaoxing.com") ||
		(target.Path != "/mooc-ans/work/addStudentWorkNew" && target.Path != "/work/addStudentWorkNew") {
		return "", errors.New("章节测试提交地址无效")
	}
	query := target.Query()
	for key, value := range map[string]string{
		"_classId": paper.ClassId, "courseid": paper.CourseId, "token": paper.Enc_work,
		"workAnswerId": paper.WorkAnswerId, "totalQuestionNum": paper.TotalQuestionNum,
		"ua": "pc", "formType2": "post", "saveStatus": "1", "version": "1",
	} {
		query.Set(key, value)
	}
	query.Del("tempsave")
	if temporary {
		query.Set("tempsave", "1")
	}
	target.RawQuery = query.Encode()
	return target.String(), nil
}
