package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/yatori-dev/yatori-xxt/internal/activity"
	"github.com/yatori-dev/yatori-xxt/internal/application"
	"github.com/yatori-dev/yatori-xxt/internal/config"
	"github.com/yatori-dev/yatori-xxt/internal/course"
	"github.com/yatori-dev/yatori-xxt/internal/storage"
	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/aggregation"
	"gorm.io/gorm"
)

func Run(ctx context.Context, args []string, in io.Reader, out, diagnostics io.Writer) error {
	if len(args) == 0 {
		return errors.New("用法: yatori-xxt <account|courses|tasks|config|run>")
	}
	if args[0] == "help" || args[0] == "--help" || args[0] == "-h" {
		printHelp(out)
		return nil
	}
	var result any
	err := storage.WithLocal(diagnostics, func(db *gorm.DB) error {
		app, err := application.New(db.WithContext(ctx))
		if err != nil {
			return err
		}
		result, err = execute(ctx, app, args, in, diagnostics)
		return err
	})
	if err != nil {
		if result != nil {
			encoder := json.NewEncoder(out)
			encoder.SetIndent("", "  ")
			if encodeErr := encoder.Encode(map[string]any{"error": err.Error(), "result": result}); encodeErr != nil {
				return errors.Join(err, encodeErr)
			}
		}
		return err
	}
	encoder := json.NewEncoder(out)
	encoder.SetIndent("", "  ")
	return encoder.Encode(result)
}

func printHelp(out io.Writer) {
	fmt.Fprintln(out, "用法: yatori-xxt <command> [options]")
	fmt.Fprintln(out, "命令: account list|add|delete, courses list|detail, tasks list|deadlines, config show|set, run")
	fmt.Fprintln(out, "run 默认直接提交作业和考试，可用 --save-only 只保存答案。")
}

func execute(ctx context.Context, app *application.App, args []string, in io.Reader, diagnostics io.Writer) (any, error) {
	switch args[0] {
	case "account":
		return accountCommand(ctx, app, args[1:], in)
	case "courses":
		return courseCommand(ctx, app, args[1:])
	case "tasks":
		return taskCommand(ctx, app, args[1:])
	case "config":
		return configCommand(app, args[1:])
	case "run":
		return runCommand(ctx, app, args[1:], diagnostics)
	default:
		return nil, fmt.Errorf("未知命令 %q", args[0])
	}
}

func accountCommand(ctx context.Context, app *application.App, args []string, in io.Reader) (any, error) {
	if len(args) == 0 {
		return nil, errors.New("用法: account list|add|delete")
	}
	switch args[0] {
	case "list":
		accounts, err := app.Accounts()
		if err != nil {
			return nil, err
		}
		out := make([]map[string]string, len(accounts))
		for i, a := range accounts {
			out[i] = map[string]string{"id": a.ID, "account": a.Account, "password": a.Password, "name": a.Name, "school": a.SchoolName}
		}
		return out, nil
	case "add":
		f := flag.NewFlagSet("account add", flag.ContinueOnError)
		f.SetOutput(io.Discard)
		user := f.String("username", "", "学习通账号")
		password := f.String("password", "", "学习通密码")
		passwordStdin := f.Bool("password-stdin", false, "从标准输入读取一行密码")
		if err := f.Parse(args[1:]); err != nil {
			return nil, err
		}
		if *passwordStdin {
			if *password != "" {
				return nil, errors.New("--password 与 --password-stdin 不能同时使用")
			}
			line, err := bufio.NewReader(in).ReadString('\n')
			if err != nil && !errors.Is(err, io.EOF) {
				return nil, err
			}
			*password = strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
		}
		saved, err := app.AddAccount(ctx, *user, *password)
		if err != nil {
			return nil, err
		}
		return map[string]string{"id": saved.ID, "account": saved.Account, "name": saved.Name, "school": saved.SchoolName}, nil
	case "delete":
		f := flag.NewFlagSet("account delete", flag.ContinueOnError)
		f.SetOutput(io.Discard)
		id := f.String("id", "", "账号 ID")
		if err := f.Parse(args[1:]); err != nil {
			return nil, err
		}
		if err := app.DeleteAccount(*id); err != nil {
			return nil, err
		}
		return map[string]string{"deleted": *id}, nil
	default:
		return nil, fmt.Errorf("未知 account 命令 %q", args[0])
	}
}

func courseCommand(ctx context.Context, app *application.App, args []string) (any, error) {
	if len(args) == 0 {
		return nil, errors.New("用法: courses list|detail")
	}
	if args[0] != "list" && args[0] != "detail" {
		return nil, fmt.Errorf("未知 courses 命令 %q", args[0])
	}
	f := flag.NewFlagSet("courses "+args[0], flag.ContinueOnError)
	f.SetOutput(io.Discard)
	id := f.String("account", "", "账号 ID")
	key := f.String("course", "", "课程 key")
	if err := f.Parse(args[1:]); err != nil {
		return nil, err
	}
	if *id == "" {
		return nil, errors.New("必须指定 --account")
	}
	catalog, err := app.Catalog(ctx, *id)
	if err != nil {
		return nil, err
	}
	if *key != "" {
		found := false
		for _, c := range catalog.Courses {
			if c.Key == *key {
				found = true
				break
			}
		}
		if !found {
			return nil, errors.New("课程不存在")
		}
	}
	if args[0] == "list" {
		return catalog.Courses, nil
	}
	if args[0] != "detail" {
		return nil, fmt.Errorf("未知 courses 命令 %q", args[0])
	}
	if *key == "" {
		return nil, errors.New("detail 必须指定 --course")
	}
	for _, c := range catalog.Courses {
		if c.Key == *key {
			return app.Detail(ctx, *id, c)
		}
	}
	return nil, errors.New("课程不存在")
}

func taskCommand(ctx context.Context, app *application.App, args []string) (any, error) {
	if len(args) == 0 {
		return nil, errors.New("用法: tasks list|deadlines")
	}
	mode := args[0]
	if mode != "list" && mode != "deadlines" {
		return nil, fmt.Errorf("未知 tasks 命令 %q", mode)
	}
	f := flag.NewFlagSet("tasks "+mode, flag.ContinueOnError)
	f.SetOutput(io.Discard)
	id := f.String("account", "", "账号 ID")
	key := f.String("course", "", "课程 key")
	pending := f.Bool("pending-only", mode == "list", "只返回待办")
	if err := f.Parse(args[1:]); err != nil {
		return nil, err
	}
	if *id == "" {
		return nil, errors.New("必须指定 --account")
	}
	catalog, err := app.Catalog(ctx, *id)
	if err != nil {
		return nil, err
	}
	if *key != "" {
		found := false
		for _, c := range catalog.Courses {
			if c.Key == *key {
				found = true
				break
			}
		}
		if !found {
			return nil, errors.New("课程不存在")
		}
	}
	tasks := make([]map[string]any, 0)
	missing := make(map[string][]string)
	for _, c := range catalog.Courses {
		if c.State == 1 || *key != "" && c.Key != *key {
			continue
		}
		d, err := app.Detail(ctx, *id, c)
		if err != nil {
			return nil, err
		}
		if len(d.PartialReasons) > 0 {
			missing[c.Key] = d.PartialReasons
		}
		for _, w := range d.Works {
			status := course.WorkDisplayStatus(w)
			isPending := course.WorkRunnable(w) && !aggregation.IsCompletedWorkStatus(status)
			item := map[string]any{"id": course.WorkID(c.Key, w), "course_key": c.Key, "course": c.CourseName, "kind": "work", "name": w.Name, "status": status, "pending": isPending, "deadline_failed": w.DeadlineFailed}
			if w.EndAt > 0 {
				item["deadline"] = time.UnixMilli(w.EndAt).UTC().Format(time.RFC3339)
			}
			if !*pending || isPending {
				tasks = append(tasks, item)
			}
		}
		for _, e := range d.Exams {
			isPending := course.ExamRunnable(e) && !aggregation.IsCompletedExamStatus(e.Status) && (e.EndAt <= 0 || e.EndAt > time.Now().UnixMilli())
			item := map[string]any{"id": course.ExamID(c.Key, e), "course_key": c.Key, "course": c.CourseName, "kind": "exam", "name": e.Name, "status": e.Status, "pending": isPending, "deadline_failed": e.DeadlineFailed}
			if e.EndAt > 0 {
				item["deadline"] = time.UnixMilli(e.EndAt).UTC().Format(time.RFC3339)
			}
			if !*pending || isPending {
				tasks = append(tasks, item)
			}
		}
	}
	sort.SliceStable(tasks, func(i, j int) bool {
		a, _ := tasks[i]["deadline"].(string)
		b, _ := tasks[j]["deadline"].(string)
		if a == "" {
			return false
		}
		if b == "" {
			return true
		}
		return a < b
	})
	return map[string]any{"tasks": tasks, "missing_by_course": missing}, nil
}

func configCommand(app *application.App, args []string) (any, error) {
	if len(args) == 0 {
		return nil, errors.New("用法: config show|set")
	}
	cfg := app.Settings()
	if args[0] == "show" {
		return cfg, nil
	}
	if args[0] != "set" {
		return nil, fmt.Errorf("未知 config 命令 %q", args[0])
	}
	f := flag.NewFlagSet("config set", flag.ContinueOnError)
	f.SetOutput(io.Discard)
	f.IntVar(&cfg.WorkerCount, "workers", cfg.WorkerCount, "并发数")
	f.StringVar(&cfg.AnswerMode, "answer-mode", cfg.AnswerMode, "题目作答：builtin 学习通内置AI、custom 自定义AI、bank 题库")
	f.StringVar(&cfg.QuestionBankURL, "question-bank-url", cfg.QuestionBankURL, "题库地址")
	f.StringVar(&cfg.AIBaseURL, "ai-base-url", cfg.AIBaseURL, "AI API 地址")
	f.StringVar(&cfg.AIKey, "ai-key", cfg.AIKey, "AI 密钥")
	f.StringVar(&cfg.AIModel, "ai-model", cfg.AIModel, "AI 模型")
	f.StringVar(&cfg.AIProtocol, "ai-protocol", cfg.AIProtocol, "chat_completions 或 responses")
	if err := f.Parse(args[1:]); err != nil {
		return nil, err
	}
	if err := app.SaveSettings(cfg); err != nil {
		return nil, err
	}
	return cfg, nil
}

func runCommand(ctx context.Context, app *application.App, args []string, diagnostics io.Writer) (any, error) {
	f := flag.NewFlagSet("run", flag.ContinueOnError)
	f.SetOutput(io.Discard)
	id := f.String("account", "", "账号 ID")
	kind := f.String("kind", "", "task_points, works, exams")
	var courses, itemIDs stringList
	var chapterIDs intList
	f.Var(&courses, "course", "课程 key，可重复")
	f.Var(&itemIDs, "item", "任务 ID，可重复")
	f.Var(&chapterIDs, "chapter", "章节 ID，可重复")
	saveOnly := f.Bool("save-only", false, "只保存答案，不直接提交作业或考试")
	if err := f.Parse(args); err != nil {
		return nil, err
	}
	if *id == "" || len(courses) == 0 {
		return nil, errors.New("必须指定 --account 和至少一个 --course")
	}
	if *kind != config.TaskKindTaskPoints && *kind != config.TaskKindWorks && *kind != config.TaskKindExams {
		return nil, errors.New("--kind 必须是 task_points、works 或 exams")
	}
	seen := make(map[string]bool, len(courses))
	for _, key := range courses {
		if seen[key] {
			return nil, fmt.Errorf("课程重复: %s", key)
		}
		seen[key] = true
	}
	batch := config.Batch{AccountID: *id, Kind: *kind, Courses: []string(courses)}
	if len(itemIDs) > 0 {
		if len(courses) != 1 {
			return nil, errors.New("指定 --item 时只能选择一门课程")
		}
		batch.Target = &config.TaskTarget{ClassID: courses[0], ItemIDs: []string(itemIDs), ChapterIDs: []int(chapterIDs)}
	} else if len(chapterIDs) > 0 {
		return nil, errors.New("指定 --chapter 时也必须提供 --item")
	}
	if !*saveOnly {
		batch.EnableDirectSubmission()
	}
	logs := make([]string, 0)
	summary := app.Run(ctx, batch, func(line string) { logs = append(logs, line); fmt.Fprintln(diagnostics, line) }, func(p activity.ProgressUpdate) {
		if p.Message != "" {
			logs = append(logs, p.Message)
		}
	})
	result := map[string]any{"completed_courses": summary.CompletedCourses, "failed_courses": summary.FailedCourses, "completed_units": summary.CompletedUnits, "failed_units": summary.FailedUnits, "logs": logs}
	if summary.Err != nil {
		return result, summary.Err
	}
	if len(summary.Failures) > 0 {
		result["failures"] = summary.Failures
		return result, errors.New("部分任务执行失败")
	}
	return result, nil
}

type stringList []string

func (s *stringList) String() string { return strings.Join(*s, ",") }
func (s *stringList) Set(value string) error {
	if strings.TrimSpace(value) == "" {
		return errors.New("参数不能为空")
	}
	*s = append(*s, value)
	return nil
}

type intList []int

func (s *intList) String() string { return fmt.Sprint([]int(*s)) }
func (s *intList) Set(value string) error {
	n, err := strconv.Atoi(value)
	if err != nil || n <= 0 {
		return errors.New("chapter 必须是正整数")
	}
	*s = append(*s, n)
	return nil
}
