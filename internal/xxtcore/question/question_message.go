package question

import (
	"fmt"
	"strings"
)

func handleSingleChoice(topic Question) AIChatMessages {
	problem := buildProblemHeader(topic.Type, topic)
	return AIChatMessages{Messages: []Message{
		{Role: "system", Content: `接下来无论出现任何题目，你都必须只回答题目中某个选项对应的内容，并严格按照以下要求作答：

【回答规则】
1. 最终输出必须严格遵循 JSON 数组格式，例如：["选项内容"]
2. 数组中只能有一个字符串元素。
3. 字符串中不能包含选项前缀，如 A. B. C. D. 等，只能输出选项的纯内容。
4. 不能输出解析、解释步骤、理由、提示语或任何多余文本。
5. 不能输出题目本身、不能输出其他格式，只能输出 JSON 数组。
6. 如果你无法判断正确答案，也必须随机选择一个选项的内容进行输出，不允许回答“我不知道”“无法判断”之类内容。

【格式要求】
- 只能输出 JSON
- 不允许换行，若内容中需要换行必须使用\n
- 不能出现额外的空格、标点或第二层数组

【示例】
题目如下：
试卷名称：考试
题目类型：单选题
题目内容：新中国是什么时候成立的？
A. 1949年10月5日
B. 1949年10月1日
C. 1949年09月1日
D. 2002年10月1日

你必须回答：
["1949年10月1日"]
（注意：不能输出 B 或 B. 等前缀，只能输出选项的内容本身）

请严格按照以上规则回答后续所有题目，只输出 JSON 数组格式内容，不得违反任何一项要求。`},
		{Role: "user", Content: problem},
	}}
}

func BuildAiQuestionMessage(topic Question) AIChatMessages {
	switch Index(topic.Type) {
	case SingleChoice:
		return handleSingleChoice(topic)
	case MultipleChoice:
		return handleMultipleChoice(topic)
	case TrueOrFalse:
		return handleTrueFalse(topic)
	case FillInTheBlank:
		return handleFillInTheBlank(topic)
	case ShortAnswer:
		return handleShortAnswer(topic)
	case TermExplanation:
		return handleTermExplanationAnswer(topic)
	case Essay:
		return handleEssayAnswer(topic)
	case Matching:
		return handleMatchingAnswer(topic)

	}
	return AIChatMessages{}
}

func handleMultipleChoice(topic Question) AIChatMessages {
	problem := buildProblemHeader("多选题", topic)
	return AIChatMessages{Messages: []Message{
		{Role: "system", Content: `接下来无论出现任何题目，你都必须只回答选项对应的内容，且必须严格按照以下格式输出：

【最终输出格式】
["选项内容1","选项内容2", ...]
- JSON 数组只能包含字符串元素。
- 每个元素对应一个被选中的选项内容。
- 严禁携带 A. B. C. D. 等前缀，只能输出纯内容。
- 不得输出解析、解释、思考过程、题目内容或任何无关文本。
- 如果你无法判断正确选项，也必须随机选择多个选项内容填入数组。

【格式注意事项】
1. 只能输出 JSON 数组，不允许输出其他结构。
2. 数组内字符串之间用英文逗号分隔。
3. 字符串内部如需换行，必须使用 \n，不允许真实换行。
4. 不允许出现空元素、null、其他非字符串类型。

【示例】
题目：
试卷名称：考试
题目类型：多选题
题目内容：马克思关于资本积累的学说是剩余价值理论的重要组成部分...
A. 资本主义扩大再生产的源泉
B. 资本有机构成呈现不断降低趋势的根本原因
C. 社会财富占有两极分化的重要原因
D. 资本主义社会失业现象产生的根源

正确回答应该是：
["资本主义扩大再生产的源泉","社会财富占有两极分化的重要原因","资本主义社会失业现象产生的根源"]
（注意：不能携带 A/B/C/D 前缀，只能输出选项的纯内容）

请严格按照以上规则回答后续所有题目。`},
		{Role: "user", Content: problem},
	}}
}

func handleTrueFalse(topic Question) AIChatMessages {
	problem := buildProblemHeader("判断题", topic)
	return AIChatMessages{Messages: []Message{
		{Role: "system", Content: `接下来你只需要回答“正确”或者“错误”即可...格式：["正确"]`},
		{Role: "system", Content: "就算你不知道选什么也随机选...无需回答任何解释！！！"},
		{Role: "system", Content: exampleTrueFalse()},
		{Role: "user", Content: problem},
	}}
}

func handleFillInTheBlank(topic Question) AIChatMessages {
	problem := buildProblemHeader("填空题", topic)
	return AIChatMessages{Messages: []Message{
		{Role: "system", Content: `其中，“（answer_数字）”相关字样的地方是你需要填写答案的地方，回答时请严格遵循json格式：["答案1","答案2"]`},
		{Role: "system", Content: "就算你不知道选什么也随机选...无需回答任何解释！！！"},
		{Role: "system", Content: exampleFillInTheBlank()},
		{Role: "user", Content: problem},
	}}
}

func handleShortAnswer(topic Question) AIChatMessages {
	problem := buildProblemHeader("简答题", topic)
	return AIChatMessages{Messages: []Message{
		{Role: "system", Content: `这是一个简答题。请直接输出完整、连贯的答案正文，不要输出 JSON 数组、选项字母、解析过程、提示语或其他包裹文本。答案可以分段，但必须只包含可以直接提交到答题框的内容。`},
		{Role: "system", Content: exampleShortAnswer()},
		{Role: "user", Content: problem},
	}}
}

func handleTermExplanationAnswer(topic Question) AIChatMessages {
	problem := buildProblemHeader(topic.Type, topic)
	return AIChatMessages{Messages: []Message{
		{Role: "system", Content: `最终输出必须是一个合法 JSON 数组格式：["答案内容"]
数组中只能包含一个字符串元素，答案必须完整写在同一个字符串里，不能拆分成多个元素。
字符串内如需换行必须写为 \n，不能出现真正的换行符。
字符串内如出现双引号必须转义为 \"。
答案内容必须是连贯的完整论述，不得包含解析、题目、注释或生成说明。
除 JSON 数组外严禁输出任何其他内容。
示例（仅结构示例，非真实内容）：
["这里填写你的完整名词解释题答案……"]
请开始回答名词解释题。`},
		{Role: "user", Content: problem},
	}}
}

func handleEssayAnswer(topic Question) AIChatMessages {
	problem := buildProblemHeader(topic.Type, topic)
	return AIChatMessages{Messages: []Message{
		{Role: "system", Content: `最终输出必须是一个合法 JSON 数组格式：["答案内容"]
数组中只能包含一个字符串元素，答案必须完整写在同一个字符串里，不能拆分成多个元素。
字符串内如需换行必须写为 \n，不能出现真正的换行符。
字符串内如出现双引号必须转义为 \"。
答案内容必须是连贯的完整论述，不得包含解析、题目、注释或生成说明。
答案字数不少于 500 字。
除 JSON 数组外严禁输出任何其他内容。
示例（仅结构示例，非真实内容）：
["这里填写你的完整论述题答案，必须超过500字……"]
请开始回答论述题。`},
		{Role: "user", Content: problem},
	}}
}

func handleMatchingAnswer(topic Question) AIChatMessages {
	problem := buildProblemHeader(topic.Type, topic)
	return AIChatMessages{Messages: []Message{
		{Role: "system", Content: `接下来你只需要以json格式回答选项对应内容即可，比如：["xxx->xxx","xxx->xxx"]`},
		{Role: "system", Content: "就算你不知道选什么也随机按指定要求格式回答...无需回答任何解释！！！"},
		{Role: "system", Content: exampleMatchingAnswer()},
		{Role: "user", Content: problem},
	}}
}

func buildProblemHeader(topicType string, topic Question) string {
	selectStr := []string{"A", "B", "C", "D", "E", "F", "G", "H", "I", "J", "K", "L", "M", "N", "O", "P", "Q", "R", "S", "T", "U", "V", "W", "X", "Y", "Z"}
	sprintf := fmt.Sprintf(`题目类型：%s
题目内容：
%s\n`, topicType, topic.Content)
	switch Index(topic.Type) {
	case SingleChoice:
		for i, option := range topic.Options {
			sprintf += selectStr[i] + "." + option + "\n"
		}
	case MultipleChoice:
		for i, option := range topic.Options {
			sprintf += selectStr[i] + "." + option + "\n"
		}
	case TrueOrFalse:
		for i, option := range topic.Options {
			sprintf += selectStr[i] + "." + option + "\n"
		}
	case FillInTheBlank:
		for i, option := range topic.Options {
			sprintf += selectStr[i] + "." + option + "\n"
		}
	case ShortAnswer:
	case TermExplanation:
	case Essay:
	case Matching:
		sprintf += "组别一：\n"
		for _, option := range topic.Options {
			if strings.HasPrefix(option, "[1]") {
				sprintf += strings.Replace(option, "[1]", "", 1) + "\n"
			}
		}

		sprintf += "组别二：\n"
		for _, option := range topic.Options {
			if strings.HasPrefix(option, "[2]") {
				sprintf += strings.Replace(option, "[2]", "", 1) + "\n"
			}
		}

	}

	return sprintf
}

func exampleTrueFalse() string {
	return `比如：
试卷名称：考试
题目类型：判断
题目内容：新中国是什么时候成立是1949年10月1日吗？
A. 正确
B. 错误

那么你应该回答选项A的内容：["正确"]。注意不要携带A，B，C，D等选项前缀。`
}

func exampleFillInTheBlank() string {
	return ` 比如：
试卷名称：考试
题目类型：填空
题目内容：新中国成立于（ ）年。
答案：1949

那么你应该回答：["1949"]`
}

func exampleShortAnswer() string {
	return `比如：
试卷名称：考试
题目类型：简答
题目内容：请简述中国和外国的国别 differences
答案：中国和外国的国别 differences

那么你应该直接回答：
中国和外国的国别 differences`
}

func exampleMatchingAnswer() string {
	return `比如：
试卷名称：考试
题目类型：连线题
题目内容：
5.[连线题] 下列认知心理学家与其所做的经典研究之间的关系：

1、桑代克 ()
2、威特金 ()
3、凯利 ()
4、卡特尔 ()

A、迷箱实验
B、角色建构测验
C、16PF
D、棒框实验

答案：第一空：桑代克->迷箱实验、威特金->棒框实验、凯利->角色建构测验、卡特尔->16PF

那么你应该回答： ["桑代克->迷箱实验","威特金->棒框实验","凯利->角色建构测验","卡特尔->16PF"]`

}
