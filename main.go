package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"gorm.io/gorm/logger"

	"github.com/yatori-dev/yatori-xxt/internal/tui"
	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/utils"
)

func useExecutableDirectory() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if path := strings.TrimSpace(os.Getenv("YATORI_CONFIG")); path != "" && !filepath.IsAbs(path) {
		abs, err := filepath.Abs(path)
		if err != nil {
			return err
		}
		if err := os.Setenv("YATORI_CONFIG", abs); err != nil {
			return err
		}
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
	logger.Default = logger.New(log.New(os.Stderr, "", log.LstdFlags), logger.Config{LogLevel: logger.Warn})
	if err := utils.InitializeAssets(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := tui.Run(ctx, os.Stdin, os.Stdout, os.Stderr)
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
