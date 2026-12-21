package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/yatori-dev/yatori-xxt/internal/tui"
)

func useExecutableDirectory() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	return os.Chdir(filepath.Dir(exe))
}

func main() {
	if err := useExecutableDirectory(); err != nil {
		fmt.Fprintln(os.Stderr, "定位程序目录失败:", err)
		os.Exit(1)
	}
	if len(os.Args) > 1 {
		fmt.Fprintln(os.Stderr, "用法：yatori-xxt")
		os.Exit(2)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := tui.Run(ctx, os.Stdin, os.Stdout, os.Stderr)
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
