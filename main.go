package main

import (
	"log"
	"os"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"fan-gui/internal/gamezone"
)

func main() {
	// 带参数就走命令行；不带参数才启动图形界面
	if runCLI(os.Args[1:]) {
		return
	}

	// WMI 的风扇控制接口要求管理员权限：不是管理员时用 UAC 重新拉起自己
	if !gamezone.IsAdmin() {
		if err := relaunchAsAdmin(); err != nil {
			showError("无法获取管理员权限",
				err.Error()+"\n\n本程序需要管理员权限才能读写联想风扇控制接口。")
		}
		return
	}

	app := newFanApp()

	mygo.App.WhenReady(func() {
		win := mygo.NewWindow(mygo.WindowOptions{
			Title:     "联想风扇控制",
			Width:     470,
			Height:    700,
			MinWidth:  420,
			MinHeight: 520,
			StateKey:  "fan-gui-main",
			Content:   ui.View(app.view),
		})
		app.win = win
		// 后台线程持有 WMI 连接：UI 线程只负责画界面
		go app.runWorker()
	})

	if err := mygo.App.Run(); err != nil {
		log.Fatalf("启动界面失败: %v", err)
	}
}
