package tui

import (
	"context"
	"io"
	"log"

	"github.com/yatori-dev/yatori-xxt/internal/storage"
	"gorm.io/gorm"
)

const databasePath = storage.LocalPath

func Run(ctx context.Context, input io.Reader, output io.Writer) error {
	defer log.SetOutput(log.Writer())
	log.SetOutput(io.Discard)
	return storage.WithLocal(io.Discard, func(db *gorm.DB) error {
		app, err := newClient(db)
		if err != nil {
			return err
		}
		return app.runMenu(ctx, input, output)
	})
}
