# fan-gui

基于 **MyGo Native UI**（`github.com/egoist/mygo/ui`，纯 Go、无 CGO）的联想笔记本风扇控制面板。
数据来源是 BIOS 的 **ACPI-WMI** 接口 `root\wmi` → `LENOVO_GAMEZONE_DATA`，
**不依赖 Lenovo Nerve Center**（它的「极致散热」按钮就是调这个 WMI 方法）。

## 目录结构

- `main.go`：入口。有参数走命令行，无参数启动界面；界面模式下非管理员会用 UAC 重新拉起自己。
- `cli.go`：命令行子命令（`status` / `fan` / `winkey` / `tp` / `help`）与标准流接管（`ensureStdio`）。
- `elevate_windows.go`：`ShellExecuteW(runas)` 自提权与 `MessageBoxW` 错误提示。
- `app.go`：界面状态容器 + 后台 worker（独占一个 OS 线程持有 COM 连接，串行执行命令、每 900ms 采样刷新）。
- `view.go`：Native UI 界面（硬件状态 / 极致散热 / Win 键与触控板锁）。
- `internal/gamezone/gamezone.go`：WMI 封装层（连接、读方法、写方法、`Snapshot`）。
- `main_test.go`：基于 `ui.NewTester` 的无窗口 UI 测试。
- `build.ps1`：编译脚本（`-H windowsgui`，避免附带控制台窗口）。
- `fan.cmd`：命令行包装器（让 PowerShell 等待 GUI 子系统程序跑完）。
- `tmp/`：临时探针与截图脚本，验证完即删。

## 关键实现要点（踩过的坑）

1. **必须管理员**：`root\wmi` 下 `LENOVO_GAMEZONE_DATA` 的方法调用对普通权限返回「拒绝访问」，
   所以 `main` 先 `gamezone.IsAdmin()`，不满足就 `ShellExecuteW("runas")` 重启自己。
2. **读方法**：返回值和 `[out]` 参数不能直接拿（go-ole 的 `CallMethod` 会丢掉 out）。
   必须 `obj.ExecMethod_("GetFan1Speed")` 拿到 out 参数对象，再读它的 `Data` 属性。
3. **写方法**：入参必须传 `int32`（`VT_I4`），传 `uint32` 会报「类型不匹配」；
   直调 `obj.SetFanCooling(1)` 与 VBScript 等价，执行成功≠生效，要靠读回校验。
4. **COM 线程亲和**：worker goroutine 必须 `runtime.LockOSThread()`，
   且 `Client` 只在 worker 内使用；界面状态一律经 `win.Update` 回主线程改。
5. **本机实证（温度）**：`GetCPUTemp` / `GetGPUTemp` 调用成功但恒返回 0（固件未实现），已从界面移除；
   真正可用的是 `GetIRTemp`（主板 IR 温度传感器，实测 54~56°C 稳定），界面显示为「机内温度」。
6. **本机实证（散热档位，已移除）**：`Get/SetThermalTableID` 写入与读回都正常（固件只接受 0/1），
   但实测对风扇**毫无影响** —— 待机交替 3 轮转速不变；CPU 满载 65°C 下两档转速与温度完全一致
   （均为 3000/2700 rpm、64.8°C），说明固件只是存了变量、没接进散热策略。
   因此界面与 `gamezone` 里都删除了这个功能；验证脚本留档在 `delete/probe3.go.bak`、`delete/probe4.go.bak`。
7. `GetFanMaxSpeed` 报 3400，但极致散热实测能到 3600 rpm，不要拿它当绝对上限。
8. **必须编译成 GUI 子系统**：`go build` 默认产出**控制台子系统** exe，Windows 会额外开一个 cmd 黑窗，
   任何 `log.Printf` 输出都会打进那个窗口（曾因为把 `gamezone.Logf` 接到 `log`，导致「已连接 …」泄漏成弹框）。
   统一用 `build.ps1`（内含 `-ldflags "-H windowsgui"`），并保持 `gamezone.Logf` 默认丢弃。
   验证方式：读 PE 头 `0x3C` 处的偏移，再取 `+0x5C` 的 Subsystem，应为 `2`（GUI）而不是 `3`（控制台）。
9. **本机 `EnableLUA=0`（UAC 关闭）**：双击启动时进程已持有 High 完整性级别，
   `IsAdmin()` 直接为 true，不会走 `relaunchAsAdmin`，因此看不到 UAC 弹框。
   若日后用户打开了 UAC，才会在启动时弹一次提权提示（此时可改做计划任务免提示）。
10. **命令行输出接管（`ensureStdio`）顺序不能反**：先用 `GetFileType` 判断 `os.Stdout` 是否已可用，
    重定向场景（`fan-gui status > out.txt`、PowerShell 管道）父进程会传标准句柄，**可用时绝不能覆盖**；
    不可用时才 `AttachConsole(ATTACH_PARENT_PROCESS)` 并重开 `CONOUT$`/`CONIN$`。
    反过来写会把本该进管道的输出甩到屏幕，重定向直接失效（已踩过）。
11. **CLI 模式不自提权**：`relaunchAsAdmin` 重启出的新进程不共享当前控制台，输出会丢，
    所以 CLI 只检查权限并报错提示；GUI 模式才做自提权。
## 常用命令

```powershell
# 编译（必须用 build.ps1：内含 -H windowsgui，否则会带一个 cmd 黑窗）
powershell -ExecutionPolicy Bypass -File build.ps1
# 等价于： go build -ldflags "-H windowsgui" -o fan-gui.exe .
# 命令行用法（GUI 子系统：PowerShell 里用 fan.cmd 才会等待并显示输出）
.\fan.cmd status
.\fan.cmd fan on|off|toggle
.\fan.cmd winkey on|off|toggle
.\fan.cmd tp on|off|toggle

# 无窗口 UI 测试（需要管理员权限的机器上跑，测试本身不碰硬件）
go test ./...

# MyGo 专用静态检查（检查构建值存储、goroutine 捕获等问题）
go tool mygo vet .

# 开发模式（支持热重载）
go tool mygo dev
```

## 测试说明

- `TestViewRendersSensors`：采样数据是否如实渲染（温度、转速）。
- `TestViewHidesRemovedThermal`：已删除的「散热档位」不再出现在界面。
- `TestViewShowsUnavailableTemp`：温度为 0 时显示「不可用」而不是「0 °C」。
- `TestToggleFanCoolingSubmits`：点击极致散热开关是否投递命令、置 `busy`/`pendingFan`。
- `TestToggleWinKeySubmits`：点击 Win 键锁开关是否投递命令、置 `pendingWinKey`。
- `TestApplySnapshotKeepsPending`：有未完成操作时不会被旧快照回弹。
