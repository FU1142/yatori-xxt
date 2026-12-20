package api

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestPointJSONKeysPreserveLegacyShape(t *testing.T) {
	encoded, err := json.Marshal(Point{})
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(encoded, &fields); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"PointVideoDto", "PointWorkDto", "PointDocumentDto", "PointHyperlinkDto", "PointLiveDto", "PointBBsDto"} {
		if _, ok := fields[key]; !ok {
			t.Errorf("serialized Point missing legacy field %q: %s", key, encoded)
		}
	}
	var video map[string]json.RawMessage
	if err := json.Unmarshal(fields["PointVideoDto"], &video); err != nil {
		t.Fatal(err)
	}
	if _, ok := video["Session"]; !ok {
		t.Errorf("serialized video point missing legacy Session field: %s", fields["PointVideoDto"])
	}
}

func TestVideoAttachmentDetectionReportsRootType(t *testing.T) {
	_, err := (&VideoPoint{}).AttachmentsDetection("business error")
	if err == nil || !strings.Contains(err.Error(), "根节点类型异常: string") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestVideoAttachmentDetectionRecoversMalformedNestedData(t *testing.T) {
	attachment := map[string]interface{}{
		"attachments": []interface{}{
			map[string]interface{}{
				"property":  map[string]interface{}{"objectid": "video-1", "jobid": "job-1"},
				"otherInfo": 42,
			},
		},
		"defaults": map[string]interface{}{"fid": "1", "userid": "2"},
	}
	point := &VideoPoint{ObjectID: "video-1", JobID: "job-1"}
	_, err := point.AttachmentsDetection(attachment)
	if err == nil || !strings.Contains(err.Error(), "otherInfo 类型异常") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestVideoAttachmentDetectionReportsInvalidJobIDValue(t *testing.T) {
	attachment := map[string]interface{}{
		"attachments": []interface{}{
			map[string]interface{}{
				"property":  map[string]interface{}{"objectid": "video-1", "jobid": nil},
				"otherInfo": "",
			},
		},
	}
	_, err := (&VideoPoint{ObjectID: "video-1"}).AttachmentsDetection(attachment)
	if err == nil || !strings.Contains(err.Error(), "type=<nil> value=<nil>") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestVideoAttachmentDetectionAcceptsUnderscoreJobID(t *testing.T) {
	attachment := map[string]interface{}{
		"attachments": []interface{}{
			map[string]interface{}{
				"property":  map[string]interface{}{"objectid": "video-1", "_jobid": "job-1"},
				"otherInfo": "",
			},
		},
		"defaults": map[string]interface{}{"fid": "1", "userid": "2"},
	}
	point := &VideoPoint{ObjectID: "video-1", JobID: "job-1"}
	ok, err := point.AttachmentsDetection(attachment)
	if err != nil || !ok || point.JobID != "job-1" {
		t.Fatalf("ok=%t jobID=%q error=%v", ok, point.JobID, err)
	}
}
