package localmcp

import (
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/yatori-dev/yatori-xxt/internal/course"
	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/aggregation"
)

type fakeCourses struct {
	courses []aggregation.Course
	details map[string]*course.Detail
}

func (f fakeCourses) Catalog(context.Context, string) (course.CatalogResult, error) {
	return course.CatalogResult{Courses: f.courses}, nil
}

func (f fakeCourses) Detail(_ context.Context, _ string, c aggregation.Course) (*course.Detail, error) {
	return f.details[c.Key], nil
}

func TestMCPRegistersReadOnlyTools(t *testing.T) {
	ctx := context.Background()
	s := newServer()
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	serverSession, err := s.Connect(ctx, serverTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer serverSession.Close()
	clientSession, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer clientSession.Close()
	result, err := clientSession.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Tools) != 11 {
		t.Fatalf("tools=%d, want 11", len(result.Tools))
	}
	for _, tool := range result.Tools {
		if tool.Annotations == nil {
			t.Errorf("%s has no annotations", tool.Name)
			continue
		}
		if tool.Name == "run_batch" || tool.Name == "delete_account" {
			if tool.Annotations.ReadOnlyHint || tool.Annotations.DestructiveHint == nil || !*tool.Annotations.DestructiveHint {
				t.Errorf("%s is not marked destructive", tool.Name)
			}
		} else if tool.Name == "add_account" {
			if tool.Annotations.ReadOnlyHint || tool.Annotations.DestructiveHint == nil || *tool.Annotations.DestructiveHint {
				t.Errorf("%s is not marked additive", tool.Name)
			}
		} else if !tool.Annotations.ReadOnlyHint {
			t.Errorf("%s is not marked read-only", tool.Name)
		}
	}
	resources, err := clientSession.ListResources(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(resources.Resources) != 0 {
		t.Fatalf("resources=%d, want 0", len(resources.Resources))
	}
}

func TestRunBatchDoesNotRequireConfirmation(t *testing.T) {
	_, err := runBatch(context.Background(), session{}, runBatchInput{})
	if err == nil || !strings.Contains(err.Error(), "account_id") {
		t.Fatalf("run_batch validation error=%v", err)
	}
}

func TestCourseAndTaskTools(t *testing.T) {
	c := aggregation.Course{Key: "class", CourseName: "课程", JobFinishCount: 2, JobCount: 5}
	d := &course.Detail{Course: c, Works: []aggregation.Work{
		{ID: "w1", Name: "待交", Status: "未交", CanSubmit: boolPointer(true)},
		{ID: "w2", Name: "已交", Status: "已交", CanSubmit: boolPointer(false)},
	}}
	s := session{courses: fakeCourses{courses: []aggregation.Course{c}, details: map[string]*course.Detail{"class": d}}}
	got, err := catalog(context.Background(), s, accountInput{AccountID: "account"})
	if err != nil || len(got.Courses) != 1 || got.Courses[0].Finished != 2 {
		t.Fatalf("catalog=%+v err=%v", got, err)
	}
	pending, err := listTasks(true)(context.Background(), s, filter{AccountID: "account"})
	if err != nil || len(pending.Tasks) != 1 || pending.Tasks[0].Name != "待交" {
		t.Fatalf("pending=%+v err=%v", pending, err)
	}
	all, err := listTasks(false)(context.Background(), s, filter{AccountID: "account"})
	if err != nil || len(all.Tasks) != 2 {
		t.Fatalf("all=%+v err=%v", all, err)
	}
	if _, err := status(context.Background(), s, taskInput{AccountID: "account", Key: "class", ID: pending.Tasks[0].ID}); err != nil {
		t.Fatal(err)
	}
}

func boolPointer(value bool) *bool {
	return &value
}
