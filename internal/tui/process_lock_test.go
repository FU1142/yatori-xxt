package tui

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yatori-dev/yatori-xxt/internal/model"
	"github.com/yatori-dev/yatori-xxt/internal/storage"
)

func TestClientDatabaseProcessHelper(t *testing.T) {
	mode := os.Getenv("YATORI_PROCESS_LOCK_TEST")
	if mode == "" {
		return
	}
	if err := Run(context.Background(), os.Stdin, os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(0)
}

func TestClientDatabaseExclusiveAcrossProcesses(t *testing.T) {
	directory := t.TempDir()
	database := filepath.Join(directory, "local.db")
	configPath := filepath.Join(directory, "config.toml")
	configText := fmt.Sprintf("[database]\npath = %q\n[log]\ntask_dir = %q\n[auth]\naccount_secret = \"process-test-account\"\n", filepath.ToSlash(database), filepath.ToSlash(filepath.Join(directory, "logs")))
	if err := os.WriteFile(configPath, []byte(configText), 0600); err != nil {
		t.Fatal(err)
	}
	command := func(ctx context.Context) *exec.Cmd {
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestClientDatabaseProcessHelper$")
		cmd.Env = append(os.Environ(), "YATORI_PROCESS_LOCK_TEST=client", "YATORI_CONFIG="+configPath)
		cmd.WaitDelay = time.Second
		return cmd
	}
	startOwner := func(t *testing.T) (*exec.Cmd, io.WriteCloser) {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		t.Cleanup(cancel)
		cmd := command(ctx)
		stdin, err := cmd.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		stdout, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		cmd.Stderr = &bytes.Buffer{}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if cmd.ProcessState == nil {
				if err := cmd.Process.Kill(); err != nil && ctx.Err() == nil && !errors.Is(err, os.ErrProcessDone) {
					t.Error(err)
				}
				_ = cmd.Wait()
			}
		})
		line, err := bufio.NewReader(stdout).ReadString('\n')
		if err != nil || !strings.Contains(line, "Yatori") {
			t.Fatalf("menu: %q %v", line, err)
		}
		return cmd, stdin
	}
	for _, exitMode := range []string{"eof", "kill"} {
		t.Run(exitMode, func(t *testing.T) {
			owner, input := startOwner(t)
			db, err := storage.SqliteInit(database)
			if err != nil {
				t.Fatal(err)
			}
			connection, err := db.DB()
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := connection.Close(); err != nil {
					t.Error(err)
				}
			})
			row := model.TaskPO{ID: "existing-task", AccountID: "account", Status: model.TaskStatusRunning, AutoResume: true, ConfigSnapshotJSON: "{}"}
			if err := db.Create(&row).Error; err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			contender := command(ctx)
			output, err := contender.CombinedOutput()
			cancel()
			if err == nil || !bytes.Contains(output, []byte("数据库正由另一个客户端使用")) {
				t.Fatalf("contender output = %s, error = %v", output, err)
			}
			if err := db.First(&row, "id = ?", row.ID).Error; err != nil {
				t.Fatal(err)
			}
			if row.Status != model.TaskStatusRunning {
				t.Fatalf("contender recovered the owner's task: %s", row.Status)
			}
			if err := db.Delete(&model.TaskPO{}, "id = ?", row.ID).Error; err != nil {
				t.Fatal(err)
			}
			if exitMode == "kill" {
				if err := owner.Process.Kill(); err != nil {
					t.Fatal(err)
				}
			} else if err := input.Close(); err != nil {
				t.Fatal(err)
			}
			if err := owner.Wait(); exitMode == "eof" && err != nil {
				t.Fatal(err)
			}
			reopened, reopenedInput := startOwner(t)
			if err := reopenedInput.Close(); err != nil {
				t.Fatal(err)
			}
			if err := reopened.Wait(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
