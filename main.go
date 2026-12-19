package main

import (
	"fmt"
	"runtime"
	"yatori-go-console/config"
	"yatori-go-console/logic"
	"yatori-go-console/utils"

	coreutils "github.com/yatori-dev/yatori-go-core/utils"
)

func main() {
	coreutils.YatoriCoreInit()
	if runtime.GOOS == "windows" {
		utils.SetVirtualTerminalLevel()
	}
	fmt.Println(config.YaotirLogo()) //打印LOGO
	utils.ShowAnnouncement()         //用于显示公告
	logic.Launch()                   //启动yatori-console
}
