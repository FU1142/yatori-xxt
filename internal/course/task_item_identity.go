package course

import (
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"
	"time"

	"github.com/yatori-dev/yatori-xxt/internal/config"
	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/aggregation"
)

func taskItemID(kind, classID string, parts ...string) string {
	values := append([]string{kind, strings.TrimSpace(classID)}, parts...)
	sum := sha256.Sum256([]byte(strings.Join(values, "\x00")))
	return hex.EncodeToString(sum[:16])
}

func TaskPointID(classID, kind string, knowledgeID, cardIndex int, objectID, externalID, title string) string {
	parts := []string{kind, strconv.Itoa(knowledgeID), strconv.Itoa(cardIndex), objectID, externalID}
	if strings.TrimSpace(objectID+externalID) == "" {
		parts = append(parts, title)
	}
	return taskItemID(config.TaskKindTaskPoints, classID, parts...)
}

func WorkID(classID string, work aggregation.Work) string {
	parts := []string{work.TaskRefId, work.MsgId, work.EncTask}
	if strings.TrimSpace(strings.Join(parts, "")) == "" {
		parts = []string{work.Name}
	}
	return taskItemID(config.TaskKindWorks, classID, parts...)
}

func ExamID(classID string, exam aggregation.Exam) string {
	parts := []string{exam.TaskRefId, exam.MsgId, exam.EncTask}
	if strings.TrimSpace(strings.Join(parts, "")) == "" {
		parts = []string{exam.Name}
	}
	return taskItemID(config.TaskKindExams, classID, parts...)
}

func WorkStatusRunnable(status string) bool {
	status = Normalize(status)
	return status == "" || status == "待做" || status == "未交" || status == "待重做"
}

func WorkRunnable(work aggregation.Work) bool {
	if work.CanSubmit != nil {
		return *work.CanSubmit && (work.CanRedo || WorkStatusRunnable(work.Status) || work.Status == "已截止")
	}
	if work.EndAt > 0 && work.EndAt < time.Now().UnixMilli() {
		return false
	}
	return isCourseTaskOpen(courseTaskListItem{status: work.Status, remainTime: work.RemainTime, params: work.Params}) && (work.CanRedo || WorkStatusRunnable(work.Status))
}

func WorkDisplayStatus(work aggregation.Work) string {
	if work.CanSubmit != nil && *work.CanSubmit && work.Status == "已截止" {
		return "未交"
	}
	if work.Status == "未交" && work.CanSubmit != nil && !*work.CanSubmit {
		end := work.EndAt
		if end == 0 {
			end = taskTimeMillis(firstParam(work.Params, "taskendtime", "endAt", "endTime", "deadline", "endtime"))
		}
		if end > 0 && end < time.Now().UnixMilli() {
			return "已截止"
		}
	}
	return work.Status
}

func ExamStatusRunnable(status string) bool {
	status = Normalize(status)
	return status == "" || status == "待做" || status == "待完成" || status == "待重考"
}

func ExamRunnable(exam aggregation.Exam) bool {
	return isCourseTaskOpen(courseTaskListItem{status: exam.Status, remainTime: exam.RemainTime, params: exam.Params}) && (exam.CanRedo || ExamStatusRunnable(exam.Status))
}

func Normalize(value string) string {
	return strings.TrimSpace(strings.ToLower(value))
}
