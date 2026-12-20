package question

type QType int

const (
	SingleChoice QType = iota
	MultipleChoice
	FillInTheBlank
	TrueOrFalse
	ShortAnswer
	TermExplanation
	Essay
	Calculation
	QueOther
	JournalEntry
	DocumentBased
	Matching
	Ordering
	Cloze
	ReadingComprehension
	Oral
	Listening
	SharedOptions
	Evaluation
)

var QTypeStr = [...]string{
	"单选题",
	"多选题",
	"填空题",
	"判断题",
	"简答题",
	"名词解释",
	"论述题",
	"计算题",
	"其它",
	"分录题",
	"资料题",
	"连线题",
	"排序题",
	"完型填空",
	"阅读理解",
	"口语题",
	"听力题",
	"共用选项题",
	"测评题",
}

func (q QType) String() string {
	return QTypeStr[q]
}

func Index(qtypeStr string) QType {
	for k, v := range QTypeStr {
		if v == qtypeStr {
			return QType(k)
		}
	}
	return -1
}
