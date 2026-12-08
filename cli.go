package main

import (
	"fmt"
	"os"
	"runtime"
	"strings"

	"golang.org/x/sys/windows"

	"fan-gui/internal/gamezone"
)

// 退出码约定，方便脚本判断结果
const (
	exitOK     = 0 // 成功
	exitFailed = 1 // 硬件操作失败或权限不足
	exitUsage  = 2 // 参数错误
)

// 命令行子命令用到的三个开关，统一用同一套读写 + 读回校验逻辑
type switchSpec struct {
	cmd  string // 子命令名，如 "fan"
	name string // 中文名，用于输出
	get  func(*gamezone.Client) bool
	set  func(*gamezone.Client, bool) error
}

var switchSpecs = []switchSpec{
	{
		cmd:  "fan",
		name: "极致散热",
		get:  func(c *gamezone.Client) bool { return c.FanCoolingOn() },
		set:  func(c *gamezone.Client, on bool) error { return c.SetFanCooling(on) },
	},
	{
		cmd:  "winkey",
		name: "Win 键锁",
		get:  func(c *gamezone.Client) bool { return c.WinKeyLocked() },
		set:  func(c *gamezone.Client, on bool) error { return c.SetWinKeyLocked(on) },
	},
	{
		cmd:  "tp",
		name: "触控板锁",
		get:  func(c *gamezone.Client) bool { return c.TPLocked() },
		set:  func(c *gamezone.Client, on bool) error { return c.SetTPLocked(on) },
	},
}

// runCLI 处理命令行。返回 true 表示已经按 CLI 执行完毕，不需要再启动界面。
func runCLI(args []string) bool {
	if len(args) == 0 {
		return false // 没有参数 → 走图形界面
	}
	// 本程序是 GUI 子系统 exe，默认没有控制台：先把输出接到调用它的那个控制台
	ensureStdio()
	os.Exit(dispatch(args))
	return true
}

// dispatch 分派子命令并返回退出码。
func dispatch(args []string) int {
	cmd := strings.ToLower(args[0])

	switch cmd {
	case "help", "-h", "--help", "/?":
		printUsage()
		return exitOK

	case "status", "st", "show":
		return withClient(func(c *gamezone.Client) int {
			printStatus(c)
			return exitOK
		})
	}

	// 开关类子命令：fan / winkey / tp
	for _, spec := range switchSpecs {
		if cmd != spec.cmd {
			continue
		}
		return runSwitch(spec, args)
	}

	fmt.Fprintf(os.Stderr, "未知命令：%s\n\n", args[0])
	printUsage()
	return exitUsage
}

// runSwitch 执行「开 / 关 / 切换」三类操作，并在写入后读回校验。
func runSwitch(spec switchSpec, args []string) int {
	if len(args) < 2 {
		fmt.Fprintf(os.Stderr, "缺少参数：%s 需要 on / off / toggle 之一\n\n", spec.cmd)
		printUsage()
		return exitUsage
	}

	return withClient(func(c *gamezone.Client) int {
		current := spec.get(c)
		target, ok := parseTarget(args[1], current)
		if !ok {
			fmt.Fprintf(os.Stderr, "无法识别的参数：%s（可用 on / off / toggle）\n", args[1])
			return exitUsage
		}

		if target == current {
			fmt.Printf("%s本来就已经是「%s」，无需操作。\n", spec.name, onOffLabel(target))
			printSwitchExtra(spec, c)
			return exitOK
		}

		if err := spec.set(c, target); err != nil {
			fmt.Fprintf(os.Stderr, "设置%s失败：%v\n", spec.name, err)
			return exitFailed
		}

		// 写入成功不等于生效（固件可能忽略），必须读回确认
		if got := spec.get(c); got != target {
			fmt.Fprintf(os.Stderr, "警告：写入后读回仍为「%s」，%s可能未生效。\n",
				onOffLabel(got), spec.name)
			return exitFailed
		}

		fmt.Printf("%s已%s\n", spec.name, onOffLabel(target))
		printSwitchExtra(spec, c)
		return exitOK
	})
}

// printSwitchExtra 给「极致散热」补一条转速反馈，其它开关不打印。
func printSwitchExtra(spec switchSpec, c *gamezone.Client) {
	if spec.cmd != "fan" {
		return
	}
	fmt.Printf("当前风扇 1：%d rpm，风扇 2：%d rpm\n", c.FanSpeed(1), c.FanSpeed(2))
}

// parseTarget 把命令行参数解析成目标状态。toggle 需要基于当前值取反。
func parseTarget(arg string, current bool) (bool, bool) {
	switch strings.ToLower(arg) {
	case "on", "1", "true", "开", "开启", "打开":
		return true, true
	case "off", "0", "false", "关", "关闭":
		return false, true
	case "toggle", "t", "切换":
		return !current, true
	}
	return false, false
}

// withClient 在持有管理员权限的前提下建立 WMI 连接并执行 fn。
// CLI 模式刻意不做自提权：提权重启后新进程不共享当前控制台，输出会丢失。
func withClient(fn func(*gamezone.Client) int) int {
	if !gamezone.IsAdmin() {
		fmt.Fprintln(os.Stderr, "错误：该操作需要管理员权限，请用管理员身份运行本命令。")
		return exitFailed
	}

	// COM 有线程亲和性，把当前线程钉住再建立连接
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	c, err := gamezone.Open()
	if err != nil {
		fmt.Fprintf(os.Stderr, "错误：%v\n", err)
		return exitFailed
	}
	defer c.Close()

	return fn(c)
}

// printStatus 输出一次完整状态。
func printStatus(c *gamezone.Client) {
	s := c.Snapshot()

	fmt.Println("联想风扇控制")
	fmt.Println(statusLine("风扇 1", rpmLabel(s.Fan1)))
	fmt.Println(statusLine("风扇 2", rpmLabel(s.Fan2)))
	fmt.Println(statusLine("最高转速", rpmLabel(s.FanMax)))
	fmt.Println(statusLine("机内温度", tempLabel(s.IRTemp)))
	fmt.Println(statusLine("极致散热", onOffLabel(s.FanCooling)))
	fmt.Println(statusLine("Win 键锁", lockLabel(s.WinKeyLocked)))
	fmt.Println(statusLine("触控板锁", lockLabel(s.TPLocked)))
}

// statusLine 按显示宽度补齐空格，让中英文混排能对齐。
func statusLine(label, value string) string {
	width := 0
	for _, r := range label {
		if r > 0x7F {
			width += 2 // 中文等全角字符占两列
		} else {
			width++
		}
	}
	pad := 9 - width
	if pad < 1 {
		pad = 1
	}
	return "  " + label + strings.Repeat(" ", pad) + value
}

func onOffLabel(on bool) string {
	if on {
		return "开启"
	}
	return "关闭"
}

func lockLabel(locked bool) string {
	if locked {
		return "已锁定"
	}
	return "未锁定"
}

// printUsage 打印命令行帮助。
func printUsage() {
	fmt.Print(`联想风扇控制 - 命令行用法

  fan-gui                      启动图形界面
  fan-gui status               查看转速、温度与各开关状态
  fan-gui fan on|off|toggle    极致散热（风扇拉满）：开启 / 关闭 / 切换
  fan-gui winkey on|off|toggle Win 键锁
  fan-gui tp on|off|toggle     触控板锁
  fan-gui help                 显示本帮助

说明：
  · 需要管理员权限（WMI 接口本身要求）。
  · 本程序是 GUI 子系统，PowerShell 调用时不会等待它结束，
    建议改用同目录下的 fan.cmd，例如：  .\fan.cmd status
`)
}

var (
	kernel32           = windows.NewLazySystemDLL("kernel32.dll")
	procAttachConsole  = kernel32.NewProc("AttachConsole")
	attachParentProcID = ^uintptr(0) // ATTACH_PARENT_PROCESS = (DWORD)-1
)

// ensureStdio 保证命令行输出能送达用户。
//
// 本程序是 GUI 子系统 exe，默认没有控制台，所以：
//   - 父进程已经重定向了输出（管道 / 文件，例如 `fan-gui status > out.txt`）时，
//     标准句柄本身是可用的，直接用，绝不能覆盖，否则输出会跑去屏幕而不是管道；
//   - 否则尝试接管父进程的控制台（cmd / fan.cmd 场景）；
//   - 从资源管理器双击启动时没有父控制台，静默放弃，输出丢弃。
func ensureStdio() {
	if handleUsable(os.Stdout) {
		return
	}
	if r, _, _ := procAttachConsole.Call(attachParentProcID); r == 0 {
		return
	}
	// 接管后必须重新打开 CONOUT$/CONIN$：Go 启动时拿到的标准句柄此时无效
	if f, err := os.OpenFile("CONOUT$", os.O_WRONLY, 0); err == nil {
		os.Stdout = f
		os.Stderr = f
	}
	if f, err := os.OpenFile("CONIN$", os.O_RDONLY, 0); err == nil {
		os.Stdin = f
	}
}

// handleUsable 判断一个标准流句柄是否真的可写。
// GUI 子系统启动时句柄通常是 NULL，GetFileType 会返回 FILE_TYPE_UNKNOWN。
func handleUsable(f *os.File) bool {
	if f == nil {
		return false
	}
	ft, err := windows.GetFileType(windows.Handle(f.Fd()))
	return err == nil && ft != windows.FILE_TYPE_UNKNOWN
}
