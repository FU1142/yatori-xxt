package config

import "testing"

func TestEnableDirectSubmission(t *testing.T) {
	for _, test := range []struct {
		kind       string
		work, exam int
	}{
		{TaskKindWorks, 1, 0},
		{TaskKindExams, 0, 1},
		{TaskKindTaskPoints, 0, 0},
	} {
		batch := Batch{Kind: test.kind}
		batch.EnableDirectSubmission()
		if batch.WorkAutoSubmit != test.work || batch.ExamAutoSubmit != test.exam {
			t.Errorf("kind %s: work=%d exam=%d", test.kind, batch.WorkAutoSubmit, batch.ExamAutoSubmit)
		}
	}
}
