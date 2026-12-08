package main

import (
	"fmt"
	"os"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	shell32           = windows.NewLazySystemDLL("shell32.dll")
	procShellExecuteW = shell32.NewProc("ShellExecuteW")
	user32            = windows.NewLazySystemDLL("user32.dll")
	procMessageBoxW   = user32.NewProc("MessageBoxW")
)

const (
	swShowNormal   = 1
	mbIconError    = 0x10
	shellErrorCode = 32 // ShellExecuteW 返回值 <= 32 表示失败
)

// relaunchAsAdmin 用 UAC 以管理员身份重新启动自身。
// 当前进程随后应立即退出，否则会出现两个界面。
func relaunchAsAdmin() error {
	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("取程序路径失败: %w", err)
	}

	verb, err := windows.UTF16PtrFromString("runas")
	if err != nil {
		return fmt.Errorf("构造 runas 参数失败: %w", err)
	}
	file, err := windows.UTF16PtrFromString(exe)
	if err != nil {
		return fmt.Errorf("构造程序路径失败: %w", err)
	}
	dir, err := windows.UTF16PtrFromString(filepath.Dir(exe))
	if err != nil {
		return fmt.Errorf("构造工作目录失败: %w", err)
	}

	ret, _, _ := procShellExecuteW.Call(0,
		uintptr(unsafe.Pointer(verb)),
		uintptr(unsafe.Pointer(file)),
		0,
		uintptr(unsafe.Pointer(dir)),
		swShowNormal)
	if ret <= shellErrorCode {
		// 5 = ERROR_ACCESS_DENIED，通常表示用户取消了 UAC 提示
		return fmt.Errorf("请求管理员权限失败，错误码 %d", ret)
	}
	return nil
}

// showError 在无控制台的 GUI 程序里弹出系统消息框。
func showError(title, text string) {
	t, _ := windows.UTF16PtrFromString(title)
	m, _ := windows.UTF16PtrFromString(text)
	procMessageBoxW.Call(0,
		uintptr(unsafe.Pointer(m)),
		uintptr(unsafe.Pointer(t)),
		mbIconError)
}
