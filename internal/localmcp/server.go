package localmcp

import (
	"context"
	"errors"
	"os"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/yatori-dev/yatori-xxt/internal/account"
	"github.com/yatori-dev/yatori-xxt/internal/activity"
	"github.com/yatori-dev/yatori-xxt/internal/application"
	"github.com/yatori-dev/yatori-xxt/internal/config"
	"github.com/yatori-dev/yatori-xxt/internal/course"
	"github.com/yatori-dev/yatori-xxt/internal/model"
	"github.com/yatori-dev/yatori-xxt/internal/storage"
	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/aggregation"
	"gorm.io/gorm"
)

func Run(ctx context.Context) error {
	return newServer().Run(ctx, &mcp.StdioTransport{})
}

type server struct {
	*mcp.Server
	busy chan struct{}
}

func newServer() *server {
	s := &server{mcp.NewServer(&mcp.Implementation{Name: "yatori-xxt", Version: "1.0.0"}, nil), make(chan struct{}, 1)}
	register(s, "list_accounts", "列出本地学习通账号。使用 id 作为 account_id。", accounts)
	register(s, "list_courses", "列出课程、教师和任务点进度。使用 key 作为 course_key。", catalog)
	register(s, "get_summary", "汇总账号的课程数和任务点完成数。", summary)
	register(s, "get_course_progress", "查询指定课程的任务点完成数和总数。", progress)
	register(s, "get_course_detail", "查询课程章节、作业和考试。missing 表示未能获取的部分。", detail)
	register(s, "list_pending_tasks", "列出当前可做且未完成的作业和考试。省略 course_key 查询全部未结课课程。", listTasks(true))
	register(s, "list_deadlines", "按截止时间列出作业和考试，未知时间排在最后。省略 course_key 查询全部未结课课程。", listTasks(false))
	register(s, "get_task_status", "按课程和任务 id 查询单个作业或考试的状态。", status)
	registerAdditive(s, "add_account", "用学习通账号和密码登录并保存账号。密码会以明文返回给本地 MCP 客户端。", addAccount)
	registerWrite(s, "delete_account", "删除本地学习通账号和其会话数据。", deleteAccount)
	registerWrite(s, "run_batch", "执行指定账号和课程的学习任务，默认直接提交作业或考试。将 save_only 设为 true 可只保存答案。", runBatch)
	return s
}

type source interface {
	Catalog(context.Context, string) (course.CatalogResult, error)
	Detail(context.Context, string, aggregation.Course) (*course.Detail, error)
}

type session struct {
	db      *gorm.DB
	courses source
	app     *application.App
}

func register[I, O any](s *server, name, description string, fn func(context.Context, session, I) (O, error)) {
	registerTool(s, name, description, true, false, fn)
}

func registerWrite[I, O any](s *server, name, description string, fn func(context.Context, session, I) (O, error)) {
	registerTool(s, name, description, false, true, fn)
}

func registerAdditive[I, O any](s *server, name, description string, fn func(context.Context, session, I) (O, error)) {
	registerTool(s, name, description, false, false, fn)
}

func registerTool[I, O any](s *server, name, description string, readOnly, destructive bool, fn func(context.Context, session, I) (O, error)) {
	mcp.AddTool(s.Server, &mcp.Tool{Name: name, Description: description, Annotations: &mcp.ToolAnnotations{ReadOnlyHint: readOnly, DestructiveHint: &destructive}}, func(ctx context.Context, _ *mcp.CallToolRequest, in I) (*mcp.CallToolResult, O, error) {
		var out O
		select {
		case s.busy <- struct{}{}:
			defer func() { <-s.busy }()
		case <-ctx.Done():
			return nil, out, ctx.Err()
		}
		err := storage.WithLocal(os.Stderr, func(db *gorm.DB) error {
			db = db.WithContext(ctx)
			app, err := application.New(db)
			if err != nil {
				return err
			}
			value, callErr := fn(ctx, session{db: db, courses: app.Courses(), app: app}, in)
			out = value
			return callErr
		})
		return nil, out, err
	})
}

type runBatchInput struct {
	AccountID  string   `json:"account_id"`
	Kind       string   `json:"kind"`
	CourseKeys []string `json:"course_keys"`
	ItemIDs    []string `json:"item_ids,omitempty"`
	ChapterIDs []int    `json:"chapter_ids,omitempty"`
	SaveOnly   bool     `json:"save_only,omitempty"`
}

type addAccountInput struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type savedAccount struct {
	ID      string `json:"id"`
	Account string `json:"account"`
	Name    string `json:"name"`
	School  string `json:"school"`
}

func addAccount(ctx context.Context, s session, in addAccountInput) (savedAccount, error) {
	account, err := s.app.AddAccount(ctx, in.Username, in.Password)
	if err != nil {
		return savedAccount{}, err
	}
	return savedAccount{ID: account.ID, Account: account.Account, Name: account.Name, School: account.SchoolName}, nil
}

type deleteAccountInput struct {
	AccountID string `json:"account_id"`
}

func deleteAccount(_ context.Context, s session, in deleteAccountInput) (map[string]string, error) {
	if err := s.app.DeleteAccount(in.AccountID); err != nil {
		return nil, err
	}
	return map[string]string{"deleted": in.AccountID}, nil
}

type runBatchResult struct {
	CompletedCourses int      `json:"completed_courses"`
	FailedCourses    int      `json:"failed_courses"`
	CompletedUnits   int      `json:"completed_units"`
	FailedUnits      int      `json:"failed_units"`
	Failures         []string `json:"failures,omitempty"`
}

func runBatch(ctx context.Context, s session, in runBatchInput) (runBatchResult, error) {
	if in.AccountID == "" || len(in.CourseKeys) == 0 {
		return runBatchResult{}, errors.New("account_id 和至少一个 course_keys 为必填项")
	}
	if in.Kind != config.TaskKindTaskPoints && in.Kind != config.TaskKindWorks && in.Kind != config.TaskKindExams {
		return runBatchResult{}, errors.New("kind 必须是 task_points、works 或 exams")
	}
	batch := config.Batch{AccountID: in.AccountID, Kind: in.Kind, Courses: in.CourseKeys}
	if len(in.ItemIDs) > 0 {
		if len(in.CourseKeys) != 1 {
			return runBatchResult{}, errors.New("使用 item_ids 时只能指定一个 course_key")
		}
		batch.Target = &config.TaskTarget{ClassID: in.CourseKeys[0], ItemIDs: in.ItemIDs, ChapterIDs: in.ChapterIDs}
	} else if len(in.ChapterIDs) > 0 {
		return runBatchResult{}, errors.New("使用 chapter_ids 时必须同时提供 item_ids")
	}
	if !in.SaveOnly {
		batch.EnableDirectSubmission()
	}
	summary := s.app.Run(ctx, batch, func(line string) { _, _ = os.Stderr.WriteString(line + "\n") }, func(activity.ProgressUpdate) {})
	result := runBatchResult{CompletedCourses: summary.CompletedCourses, FailedCourses: summary.FailedCourses, CompletedUnits: summary.CompletedUnits, FailedUnits: summary.FailedUnits, Failures: summary.Failures}
	if summary.Err != nil {
		return result, summary.Err
	}
	if len(summary.Failures) > 0 || summary.FailedCourses > 0 || summary.FailedUnits > 0 {
		return result, errors.New("任务执行出现部分失败，请检查返回的失败摘要")
	}
	return result, nil
}

type identity struct {
	ID         string `json:"id"`
	Account    string `json:"account"`
	Password   string `json:"password"`
	Name       string `json:"name"`
	SchoolName string `json:"school"`
}
type accountList struct {
	Accounts []identity `json:"accounts"`
}

func accounts(_ context.Context, s session, _ struct{}) (accountList, error) {
	var out accountList
	err := s.db.Model(&model.AccountPO{}).Select("id, account, password, name, school_name").Where("account_type = ?", account.SupportedPlatform).Order("created_at, id").Find(&out.Accounts).Error
	return out, err
}

type accountInput struct {
	AccountID string `json:"account_id"`
}
type courseInput struct {
	AccountID string `json:"account_id"`
	Key       string `json:"course_key"`
}
type courseInfo struct {
	Key      string `json:"key"`
	Name     string `json:"name"`
	Teacher  string `json:"teacher"`
	Ended    bool   `json:"ended"`
	Finished int    `json:"finished"`
	Total    int    `json:"total"`
}

func info(c aggregation.Course) courseInfo {
	return courseInfo{c.Key, c.CourseName, c.CourseTeacher, c.State == 1, c.JobFinishCount, c.JobCount}
}

func (s session) selectCourses(ctx context.Context, id, key string) ([]aggregation.Course, error) {
	if id == "" {
		return nil, errors.New("account_id 不能为空")
	}
	r, err := s.courses.Catalog(ctx, id)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("读取课程失败，请检查账号 ID、登录状态和网络")
	}
	if key == "" {
		return r.Courses, nil
	}
	for _, c := range r.Courses {
		if c.Key == key {
			return []aggregation.Course{c}, nil
		}
	}
	return nil, errors.New("该账号下没有此课程")
}

type courseList struct {
	Courses []courseInfo `json:"courses"`
}

func catalog(ctx context.Context, s session, in accountInput) (courseList, error) {
	cs, err := s.selectCourses(ctx, in.AccountID, "")
	if err != nil {
		return courseList{}, err
	}
	out := courseList{make([]courseInfo, len(cs))}
	for i, c := range cs {
		out.Courses[i] = info(c)
	}
	return out, nil
}

type totals struct {
	Courses  int `json:"courses"`
	Finished int `json:"finished"`
	Total    int `json:"total"`
}

func summary(ctx context.Context, s session, in accountInput) (totals, error) {
	cs, err := s.selectCourses(ctx, in.AccountID, "")
	if err != nil {
		return totals{}, err
	}
	out := totals{Courses: len(cs)}
	for _, c := range cs {
		out.Finished += c.JobFinishCount
		out.Total += c.JobCount
	}
	return out, nil
}

func (s session) selected(ctx context.Context, in courseInput) (aggregation.Course, error) {
	if in.Key == "" {
		return aggregation.Course{}, errors.New("course_key 不能为空")
	}
	cs, err := s.selectCourses(ctx, in.AccountID, in.Key)
	if err != nil {
		return aggregation.Course{}, err
	}
	return cs[0], nil
}

func progress(ctx context.Context, s session, in courseInput) (courseInfo, error) {
	c, err := s.selected(ctx, in)
	return info(c), err
}
