package storage

import (
	"strings"

	sqlitedriver "gorm.io/driver/sqlite"
	"gorm.io/gorm"
	_ "modernc.org/sqlite"
)

func SQLite(dsn string) gorm.Dialector {
	separator := "?"
	if strings.Contains(dsn, "?") {
		separator = "&"
	}
	dsn += separator + "_time_format=sqlite"
	return sqlitedriver.New(sqlitedriver.Config{DriverName: "sqlite", DSN: dsn})
}
