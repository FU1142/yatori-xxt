package aggregation

import "testing"

func TestCourseOutlineEmptyIsValid(t *testing.T) {
	chapters, ok, err := parseCourseOutline(`{"data":[{"chatid":"chat","course":{"data":[{"knowledge":{"data":[]}}]}}]}`, "")
	if err != nil || !ok || len(chapters.Knowledge) != 0 || chapters.ChatID != "chat" {
		t.Fatalf("chapters=%+v ok=%t err=%v", chapters, ok, err)
	}
}

func TestCourseOutlineInvalidResponseIsError(t *testing.T) {
	for _, body := range []string{`invalid`, `{"data":[]}`, `{"data":[{"course":{"data":[]}}]}`} {
		if _, _, err := parseCourseOutline(body, ""); err == nil {
			t.Fatalf("accepted %s", body)
		}
	}
}
