package task

import (
	"github.com/yatori-dev/yatori-xxt/internal/activity"
	"github.com/yatori-dev/yatori-xxt/internal/config"
	"github.com/yatori-dev/yatori-xxt/internal/xxt"
)

func buildXXTActivity(logs *LogHub, progress *ProgressHub, taskID string, user config.User, sessions xxt.Acquirer) *activity.XXTActivity {
	act := &activity.XXTActivity{
		User:     user,
		Sessions: sessions,
	}
	if factory, ok := sessions.(xxt.ClientFactory); ok {
		act.Client = factory.Client(user.AccountID)
	}
	if logs != nil && taskID != "" {
		act.SetLogger(func(line string) {
			logs.Append(taskID, line)
		})
		act.SetErrorLogger(func(prefix string, err error) {
			logs.AppendError(taskID, prefix, err)
		})
		act.SetChapterQuestionDiagnosticLogger(func(diagnostic activity.ChapterQuestionDiagnostic) error {
			diagnostic.TaskID = taskID
			return logs.StoreChapterQuestionDiagnostic(diagnostic)
		})
	}
	if progress != nil && taskID != "" {
		setActivityProgressReporter(act, progress, taskID)
	}
	return act
}

func setActivityProgressReporter(act Activity, progress *ProgressHub, taskID string) {
	reporter, ok := act.(progressReportingActivity)
	if !ok || progress == nil || taskID == "" {
		return
	}
	reporter.SetProgressReporter(func(update activity.ProgressUpdate) {
		progress.Update(taskID, update)
	})
}
