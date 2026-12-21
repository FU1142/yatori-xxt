package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/yatori-dev/yatori-xxt/internal/cli"
	"github.com/yatori-dev/yatori-xxt/internal/localmcp"
	"github.com/yatori-dev/yatori-xxt/internal/tui"
)

func main() {
	exe, executableErr := os.Executable()
	if executableErr != nil {
		fmt.Fprintln(os.Stderr, executableErr)
		os.Exit(1)
	}
	if err := os.Chdir(filepath.Dir(exe)); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	var err error
	if len(os.Args) >= 2 && os.Args[1] == "mcp" && len(os.Args) == 2 {
		err = localmcp.Run(ctx)
	} else if len(os.Args) >= 2 && os.Args[1] == "mcp" {
		err = fmt.Errorf("用法：yatori-xxt mcp")
	} else if len(os.Args) >= 2 && os.Args[1] != "mcp" {
		err = cli.Run(ctx, os.Args[1:], os.Stdin, os.Stdout, os.Stderr)
	} else {
		err = tui.Run(ctx, os.Stdin, os.Stdout, os.Stderr)
	}
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
