package tui

import (
	"context"
	"io"

	"github.com/yatori-dev/yatori-xxt/internal/storage"
	"gorm.io/gorm"
)

const databasePath = storage.LocalPath

func Run(ctx context.Context, input io.Reader, output, diagnostics io.Writer) error {
	return storage.WithLocal(diagnostics, func(db *gorm.DB) error {
		app, err := newClient(db)
		if err != nil {
			return err
		}
		return app.runMenu(ctx, input, output)
	})
}
