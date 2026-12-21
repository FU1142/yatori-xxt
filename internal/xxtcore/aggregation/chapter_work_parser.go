package aggregation

import (
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/PuerkitoBio/goquery"
	api "github.com/yatori-dev/yatori-xxt/internal/xxtcore/api"
	qcore "github.com/yatori-dev/yatori-xxt/internal/xxtcore/question"
)

func ParseChapterWorkQuestion(page string) (api.Question, error) {
	var question api.Question
	if strings.TrimSpace(page) == "" {
		return question, errors.New("章节测试题目响应为空")
	}
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(page))
	if err != nil {
		return question, fmt.Errorf("解析章节测试页面失败: %w", err)
	}
	if strings.Contains(cleanText(doc.Find("div.chapter-content").Text()), "已截止，不能作答") {
		return question, errors.New("已截止，不能作答")
	}
	if isChapterWorkLockedPage(doc) {
		return question, ChapterNotOpened{}
	}
	if message := cleanText(doc.Find("p.blankTips").First().Text()); message != "" {
		return question, fmt.Errorf("章节测试拉取失败: %s", message)
	}
	fillChapterQuestionInfo(&question, doc)

	blocks := doc.Find("div.Py-mian1")
	if blocks.Length() == 0 {
		return question, errors.New("章节测试题目为空")
	}
	form := blocks.First().Closest("form")
	question.SubmitURL, _ = form.Attr("action")
	question.SubmitFields = make(map[string][]string)
	form.Find("input[type='hidden'][name]").Each(func(_ int, input *goquery.Selection) {
		name, _ := input.Attr("name")
		value, _ := input.Attr("value")
		question.SubmitFields[name] = append(question.SubmitFields[name], value)
	})
	ids := make([]string, 0, blocks.Length())
	seen := make(map[string]bool, blocks.Length())
	var parseErr error
	blocks.EachWithBreak(func(_ int, block *goquery.Selection) bool {
		id := chapterQuestionID(block)
		if id == "" || seen[id] {
			parseErr = errors.New("章节测试题号缺失或重复")
			return false
		}
		seen[id] = true
		ids = append(ids, id)

		blockHTML, err := goquery.OuterHtml(block)
		if err != nil {
			parseErr = fmt.Errorf("序列化章节测试题目 %s 失败: %w", id, err)
			return false
		}
		questionDoc, err := goquery.NewDocumentFromReader(strings.NewReader(blockHTML))
		if err != nil {
			parseErr = fmt.Errorf("解析章节测试题目 %s 失败: %w", id, err)
			return false
		}
		text := extractWorkQuestionText(questionDoc)
		if text == "" {
			parseErr = fmt.Errorf("章节测试题目 %s 缺少题干", id)
			return false
		}
		kind := chapterQuestionType(block)
		switch kind {
		case qcore.SingleChoice, qcore.MultipleChoice:
			options := chapterQuestionOptions(block)
			if len(options) < 2 {
				parseErr = fmt.Errorf("章节测试题目 %s 缺少选项", id)
				return false
			}
			question.Choice = append(question.Choice, api.ChoiceQue{Qid: id, Type: kind, Text: text, Options: options})
		case qcore.TrueOrFalse:
			question.Judge = append(question.Judge, api.JudgeQue{
				Qid: id, Type: kind, Text: text,
				Options: map[string]string{"A": "正确", "B": "错误"},
			})
		case qcore.FillInTheBlank, qcore.JournalEntry:
			blanks := chapterBlankCount(block)
			if blanks == 0 {
				parseErr = fmt.Errorf("章节测试题目 %s 缺少填空项", id)
				return false
			}
			question.Fill = append(question.Fill, api.FillQue{Qid: id, Type: qcore.FillInTheBlank, Text: text, OpFromAnswer: make([]string, blanks)})
			if kind == qcore.JournalEntry {
				question.SubmitFields["answertype"+id] = []string{"9"}
			}
		case qcore.ShortAnswer:
			question.Short = append(question.Short, api.ShortQue{Qid: id, Type: kind, Text: text, OpFromAnswer: map[string][]string{"简答": {}}})
		case qcore.TermExplanation:
			question.TermExplanation = append(question.TermExplanation, api.TermExplanationQue{Qid: id, Type: kind, Text: text, OpFromAnswer: map[string][]string{"名词解释": {}}})
		case qcore.Essay:
			question.Essay = append(question.Essay, api.EssayQue{Qid: id, Type: kind, Text: text, OpFromAnswer: map[string][]string{"论述": {}}})
		case qcore.Matching:
			left, right := chapterMatchingOptions(block)
			if len(left) == 0 || len(right) == 0 {
				parseErr = fmt.Errorf("章节测试题目 %s 缺少连线选项", id)
				return false
			}
			question.Matching = append(question.Matching, api.MatchingQue{Qid: id, Type: kind, Text: text, Options: left, Selects: right})
		case qcore.QueOther:
			question.Other = append(question.Other, api.OtherQue{Qid: id, Type: qcore.QueOther, Text: text, OpFromAnswer: map[string][]string{"回复": {}}})
		default:
			parseErr = fmt.Errorf("章节测试题目 %s 不支持题型 %s", id, cleanText(block.Find(".quesType").Text()))
			return false
		}
		return true
	})
	if parseErr != nil {
		return api.Question{}, parseErr
	}
	question.AnswerWQBID = strings.Join(ids, ",")
	return question, nil
}

func fillChapterQuestionInfo(question *api.Question, doc *goquery.Document) {
	doc.Find(".chapter-title").Each(func(i int, title *goquery.Selection) {
		if name, ok := title.Attr("workname"); ok {
			question.Title = name
		} else if i == 0 {
			question.Title = title.Text()
		}
	})
	set := func(dst *string, key string) {
		doc.Find("input#" + key).Each(func(_ int, input *goquery.Selection) {
			if value, ok := input.Attr("value"); ok {
				*dst = value
			}
		})
	}
	set(&question.JobId, "jobid")
	set(&question.WorkId, "workId")
	set(&question.Cpi, "cpi")
	set(&question.Knowledgeid, "knowledgeid")
	set(&question.UserId, "userId")
	set(&question.WorkAnswerId, "workAnswerId")
	set(&question.AnswerId, "answerId")
	set(&question.TotalQuestionNum, "totalQuestionNum")
	set(&question.WorkRelationId, "workRelationId")
	set(&question.OldSchoolId, "oldSchoolId")
	set(&question.OldWorkId, "oldWorkId")
	set(&question.Enc_work, "enc_work")
	set(&question.FullScore, "fullScore")
	set(&question.Api, "api")
	set(&question.CourseId, "courseId")
	set(&question.ClassId, "classId")
	set(&question.RandomOptions, "randomOptions")
}

func chapterQuestionID(block *goquery.Selection) string {
	name, _ := block.Find("input[id^='answertype']").First().Attr("id")
	if id := strings.TrimPrefix(name, "answertype"); id != "" && id != name {
		return id
	}
	if id, ok := block.Attr("data"); ok && strings.TrimSpace(id) != "" {
		return strings.TrimSpace(id)
	}
	return ""
}

func chapterQuestionType(block *goquery.Selection) qcore.QType {
	if raw, ok := block.Find("input[id^='answertype']").First().Attr("value"); ok {
		codes := map[string]qcore.QType{"0": qcore.SingleChoice, "1": qcore.MultipleChoice, "2": qcore.FillInTheBlank, "3": qcore.TrueOrFalse, "4": qcore.ShortAnswer, "5": qcore.TermExplanation, "6": qcore.Essay, "8": qcore.QueOther, "9": qcore.JournalEntry, "11": qcore.Matching}
		if kind, found := codes[raw]; found {
			return kind
		}
		return qcore.QType(-1)
	}
	raw := block.Find(".quesType").Text()
	text := cleanText(raw)
	start, end := strings.Index(text, "["), strings.Index(text, "]")
	if start >= 0 && end > start {
		text = strings.TrimSpace(text[start+1 : end])
	}
	if strings.Contains(text, "辨析题") {
		return qcore.TrueOrFalse
	}
	if strings.Contains(text, "投票题") {
		return qcore.SingleChoice
	}
	if kind := qcore.Index(text); kind >= 0 {
		return kind
	}
	return qcore.QType(-1)
}

func chapterQuestionOptions(block *goquery.Selection) map[string]string {
	options := make(map[string]string)
	block.Find("ul.answerList li, li.more-choose-item").Each(func(_ int, item *goquery.Selection) {
		key, _ := item.Find("em.choose-opt").Attr("id-param")
		if key == "" {
			key = strings.TrimRight(cleanText(item.Find("em").First().Text()), ".、")
		}
		text := strings.TrimSpace(item.Find("cc").Text())
		if text == "" {
			text = strings.TrimSpace(item.Find("p").Text())
		}
		if text == "" {
			text = cleanText(item.Text())
		}
		if key == "" {
			match := regexp.MustCompile(`^([A-Z])[.、]`).FindStringSubmatch(text)
			if len(match) == 2 {
				key = match[1]
				text = strings.TrimSpace(strings.TrimPrefix(text, match[0]))
			}
		}
		if len(key) == 1 && key[0] >= 'A' && key[0] <= 'Z' && text != "" {
			options[key] = text
		}
	})
	return options
}

func chapterBlankCount(block *goquery.Selection) int {
	count := block.Find("ul.blankList2 > li").Length()
	if count > 0 {
		return count
	}
	count = block.Find("textarea[name^='answer']").Length()
	if count > 0 {
		return count
	}
	count = block.Find("input.blankInp2, input.blankInp, input[type='text']").Length()
	if count > 0 {
		return count
	}
	return block.Find("ul.blankList2 p").Length()
}

func chapterMatchingOptions(block *goquery.Selection) ([]string, []string) {
	var left, right []string
	block.Find("ul.answerList-line").Each(func(index int, list *goquery.Selection) {
		var target *[]string
		if index%2 == 0 {
			target = &left
		} else {
			target = &right
		}
		list.Find("li").Each(func(_ int, item *goquery.Selection) {
			*target = append(*target, cleanText(item.Text()))
		})
	})
	return left, right
}
