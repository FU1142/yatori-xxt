package storage

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

var ErrDatabaseInUse = errors.New("数据库正由另一个客户端使用")

func AcquireDatabaseLock(path string) (*os.File, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("解析数据库路径: %w", err)
	}
	canonical, err := filepath.EvalSymlinks(absolute)
	if errors.Is(err, os.ErrNotExist) {
		parent, parentErr := filepath.EvalSymlinks(filepath.Dir(absolute))
		if parentErr != nil {
			return nil, fmt.Errorf("解析数据库目录: %w", parentErr)
		}
		canonical = filepath.Join(parent, filepath.Base(absolute))
	} else if err != nil {
		return nil, fmt.Errorf("解析数据库路径: %w", err)
	}
	file, err := os.OpenFile(canonical+".lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, fmt.Errorf("打开数据库锁文件: %w", err)
	}
	if err := lockDatabaseFile(file); err != nil {
		return nil, errors.Join(fmt.Errorf("锁定数据库 %q: %w", canonical, err), file.Close())
	}
	return file, nil
}
