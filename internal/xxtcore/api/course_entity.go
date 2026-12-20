package api

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/question"
)

type Course struct {
	CourseName string
	ClassId    string
	CourseId   string
	Cpi        string
	PersonId   string
	UserId     string
}

type YingHuaExamTopics struct {
	YingHuaExamTopics map[string]YingHuaExamTopic
}

type YingHuaExamTopic struct {
	AnswerId string `json:"answerId"`
	Index    string `json:"index"`
	Source   string `json:"source"`
	question.Question
}

type ChoiceQue struct {
	Type    question.QType    `json:"type"`
	Qid     string            `json:"qid"`
	Text    string            `json:"text"`
	Options map[string]string `json:"options"`
	Answers []string          `json:"answers"`
}

type JudgeQue struct {
	Type    question.QType    `json:"type"`
	Qid     string            `json:"qid"`
	Text    string            `json:"text"`
	Options map[string]string `json:"options"`
	Answers []string          `json:"answers"`
}

type FillQue struct {
	Type         question.QType `json:"type"`
	Qid          string         `json:"qid"`
	Text         string         `json:"text"`
	OpFromAnswer []string       `json:"opFromAnswer"`
}

type ShortQue struct {
	Type         question.QType      `json:"type"`
	Qid          string              `json:"qid"`
	Text         string              `json:"text"`
	OpFromAnswer map[string][]string `json:"opFromAnswer"`
}

type TermExplanationQue struct {
	Type         question.QType      `json:"type"`
	Qid          string              `json:"qid"`
	Text         string              `json:"text"`
	OpFromAnswer map[string][]string `json:"opFromAnswer"`
}

type EssayQue struct {
	Type         question.QType      `json:"type"`
	Qid          string              `json:"qid"`
	Text         string              `json:"text"`
	OpFromAnswer map[string][]string `json:"opFromAnswer"`
}

type MatchingQue struct {
	Type    question.QType `json:"type"`
	Qid     string         `json:"qid"`
	Text    string         `json:"text"`
	Options []string       `json:"options1"`
	Selects []string       `json:"options2"`
	Answers []string       `json:"answers"`
}

type OtherQue struct {
	Type         question.QType      `json:"type"`
	Qid          string              `json:"qid"`
	Text         string              `json:"text"`
	OpFromAnswer map[string][]string `json:"opFromAnswer"`
}

type Question struct {
	Title            string              `json:"title"`
	Cpi              string              `json:"cpi"`
	JobId            string              `json:"jobId"`
	WorkId           string              `json:"workId"`
	ClassId          string              `json:"classId"`
	CourseId         string              `json:"courseId"`
	Ua               string              `json:"ua"`
	FormType         string              `json:"formType"`
	SaveStatus       string              `json:"saveStatus"`
	Version          string              `json:"version"`
	Tempsave         string              `json:"tempsave"`
	PyFlag           string              `json:"pyFlag"`
	UserId           string              `json:"userId"`
	Knowledgeid      string              `json:"knowledgeId"`
	OldWorkId        string              `json:"oldWorkId"`
	FullScore        string              `json:"fullScore"`
	OldSchoolId      string              `json:"oldSchoolId"`
	Api              string              `json:"api"`
	WorkRelationId   string              `json:"workRelationId"`
	Enc_work         string              `json:"enc_Work"`
	Isphone          string              `json:"isphone"`
	RandomOptions    string              `json:"randomOptions"`
	WorkAnswerId     string              `json:"workAnswerId"`
	AnswerId         string              `json:"answerId"`
	TotalQuestionNum string              `json:"totalQuestionNum"`
	SubmitURL        string              `json:"-"`
	SubmitFields     map[string][]string `json:"-"`
	AnswerWQBID      string              `json:"-"`
	Choice           []ChoiceQue
	Judge            []JudgeQue
	Fill             []FillQue
	Short            []ShortQue
	TermExplanation  []TermExplanationQue
	Essay            []EssayQue
	Matching         []MatchingQue
	Other            []OtherQue
}

func (f Question) String() string {
	marshal, err := json.Marshal(f)
	if err != nil {
		type questionWithoutString Question
		return fmt.Sprintf("%+v", questionWithoutString(f))
	}
	return string(marshal)
}

type ExamTurn struct {
	XueXChoiceQue          ChoiceQue
	XueXJudgeQue           JudgeQue
	XueXFillQue            FillQue
	XueXShortQue           ShortQue
	XueXTermExplanationQue TermExplanationQue
	XueXEssayQue           EssayQue
	XueXMatchingQue        MatchingQue
	XueXOtherQue           OtherQue
	YingHuaExamTopic
}

type AnswerSetter interface {
	SetAnswers([]string)
}

func (q *ChoiceQue) SetAnswers(answers []string) {
	q.Answers = answers
}

func (q *JudgeQue) SetAnswers(answers []string) {
	q.Answers = answers
}

func (q *FillQue) SetAnswers(answers []string) {
	if len(answers) == 0 {
		return
	}

	q.OpFromAnswer = answers
}

func (q *ShortQue) SetAnswers(answers []string) {
	q.OpFromAnswer["简答"] = answers
}

func (q *TermExplanationQue) SetAnswers(answers []string) {
	q.OpFromAnswer["名词解释"] = answers
}
func (q *EssayQue) SetAnswers(answers []string) {
	q.OpFromAnswer["论述"] = answers
}
func (q *MatchingQue) SetAnswers(answers []string) {
	q.Answers = answers
}

func (q *OtherQue) SetAnswers(answers []string) {
	q.OpFromAnswer["回复"] = answers
}

type XXTAIAnswerResult struct {
	Raw     string
	Answers []string
}

func GetAIAnswerContext(ctx context.Context, cache *Session, classId, courseId, cpi string, aiChatMessages question.AIChatMessages) (XXTAIAnswerResult, error) {
	aiAnswer, err := cache.AnswerWithAIContext(ctx, classId, courseId, cpi, aiChatMessages)
	if err != nil {
		return XXTAIAnswerResult{Raw: aiAnswer}, err
	}
	return decodeXXTAIAnswer(aiAnswer)
}
