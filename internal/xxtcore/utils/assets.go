package utils

import (
	_ "embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

//go:embed xuexitong_assets/cmap.json
var cmapAsset []byte

//go:embed xuexitong_assets/glyfHashed.json
var glyfHashedAsset []byte

func InitializeAssets() error {
	if err := os.MkdirAll("assets", 0755); err != nil {
		return fmt.Errorf("创建学习通资源目录失败: %w", err)
	}
	assets := map[string][]byte{
		"cmap.json":       cmapAsset,
		"glyfHashed.json": glyfHashedAsset,
	}
	for fileName, resource := range assets {
		file, err := os.OpenFile(filepath.Join("assets", fileName), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return fmt.Errorf("创建学习通资源 %s 失败: %w", fileName, err)
		}
		_, writeErr := file.Write(resource)
		if err := errors.Join(writeErr, file.Close()); err != nil {
			return fmt.Errorf("写入学习通资源 %s 失败: %w", fileName, errors.Join(err, os.Remove(file.Name())))
		}
	}
	return nil
}
