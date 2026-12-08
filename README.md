# lenovo-fan-gui

联想拯救者系列游戏本的风扇与快捷键开关控制工具，**不依赖联想 Nerve Center、Vantage 或任何联想服务**，
直接调用 BIOS 通过 ACPI-WMI 暴露的接口。

开发与实测机型：**联想拯救者 R720**（Legion R720，2017 年）。

图形界面 + 命令行双入口，单个 exe，无需安装任何运行时。

## 功能

| 功能 | 说明 | 界面 | 命令行 |
| --- | --- | --- | --- |
| 极致散热 | 风扇强制拉满（实测 2400 → 3600 rpm） | ✅ | `fan on\|off\|toggle` |
| Win 键锁 | 禁用 Win 键，避免游戏误触 | ✅ | `winkey on\|off\|toggle` |
| 触控板锁 | 禁用触控板，避免打字误碰 | ✅ | `tp on\|off\|toggle` |
| 实时监控 | 风扇转速、机内温度，900ms 刷新 | ✅ | `status` |

## 原理

```
fan-gui  →  WMI (root\wmi)  →  LENOVO_GAMEZONE_DATA  →  ACPI\PNP0C14\GMZN_0  →  BIOS
```

联想 Nerve Center 里的「极致散热」按钮，实际执行的就是 WMI 方法 `SetFanCooling(1)`。
这个方法由 BIOS 通过 ACPI-WMI 映射实现，所以**只要有管理员权限就能直接调用**，
不需要联想驱动、服务或后台程序。

程序本身只有三个依赖：`go-ole`（COM 调用）、`golang.org/x/sys/windows`（Win32 API）、
`mygo`（界面库）。没有网络访问，不启动、不查找任何联想进程。

## 环境要求

本项目全部实测数据来自 **联想拯救者 R720**（Legion R720，2017 年机型），
其它机型的接口可用性、转速档位、传感器支持可能不同。

- Windows 10 / 11
- 具备 `LENOVO_GAMEZONE_DATA` WMI 类的联想机型（拯救者等游戏本常见）
- **管理员权限**（WMI 类本身对普通权限返回「拒绝访问」）
- 自行编译需要 Go 1.27+

先确认你的机器支持（管理员 PowerShell）：

```powershell
Get-CimInstance -Namespace root\wmi -ClassName LENOVO_GAMEZONE_DATA |
    Invoke-CimMethod -MethodName IsSupportFanCooling
```

返回 `Data = 1` 表示支持极致散热。

## 下载

不想编译就直接下载：**[Releases](https://github.com/showyourlucky/lenovo-fan-gui/releases/latest)**

- `fan-gui.exe` — Windows x64，单文件，双击运行（需要管理员权限）
- 命令行用法请一并下载仓库里的 `fan.cmd`，放在 exe 同目录

exe 没有放进 Git 仓库（16.5 MB 二进制进版本历史会让每次提交都重复一份），统一走 Releases 发布。
想自己编译见下一节。

## 构建

```powershell
git clone git@github.com:showyourlucky/lenovo-fan-gui.git
cd lenovo-fan-gui
powershell -ExecutionPolicy Bypass -File build.ps1
```

`build.ps1` 等价于 `go build -ldflags "-H windowsgui" -o fan-gui.exe .`。
**必须带 `-H windowsgui`**，否则 Go 会产出控制台子系统程序，双击时会额外弹一个 cmd 黑窗。

## 用法

### 图形界面

直接双击 `fan-gui.exe`，或：

```powershell
.\fan-gui.exe
```

界面包含三块：硬件状态（温度 / 转速）、极致散热开关、Win 键与触控板锁。

### 命令行

```powershell
.\fan.cmd status                 # 查看转速、温度与各开关状态
.\fan.cmd fan on                 # 开启极致散热
.\fan.cmd fan toggle             # 切换
.\fan.cmd winkey on              # 锁定 Win 键
.\fan.cmd tp on                  # 锁定触控板
.\fan.cmd help                   # 帮助
```

> 程序是 GUI 子系统，PowerShell 直接调用 `fan-gui.exe` 时**不会等待**它执行完，
> 输出可能晚于提示符出现。所以推荐用同目录的 `fan.cmd` 包装器。

参数还接受 `1 / 0 / true / false / 开 / 关 / 切换`。退出码：`0` 成功、`1` 硬件操作失败或权限不足、`2` 参数错误。

输出示例：

```
$ .\fan.cmd status
联想风扇控制
  风扇 1   3000 rpm
  风扇 2   2700 rpm
  最高转速 3400 rpm
  机内温度 62 °C
  极致散热 关闭
  Win 键锁 未锁定
  触控板锁 未锁定
```

## 已知限制

以下均在**联想拯救者 R720**上实测，其它机型可能不同：

- **`GetCPUTemp` / `GetGPUTemp` 恒返回 0**：固件未实现，界面上已移除。可用的只有 `GetIRTemp`
  （主板红外传感器），显示为「机内温度」。
- **`Get/SetThermalTableID`（散热档位）无效**：写入和读回都正常（固件只接受 0/1），
  但对风扇转速和功耗墙**毫无影响** —— 待机交替 3 轮转速不变，CPU 满载 65°C 下两档完全一致
  （均为 3000/2700 rpm、64.8°C）。因此该功能已删除。
- **`GetFanMaxSpeed` 报 3400，但极致散热实测可达 3600 rpm**，不要把它当绝对上限。
- 风扇转速由温度决定：50°C 约 2200 rpm，55°C 约 2400 rpm，满载 65°C 约 3000/2700 rpm。

## 项目结构

```
main.go                          入口：有参数走命令行，无参数启动界面
cli.go                           命令行子命令与标准流接管
app.go                           界面状态 + 后台 worker（独占 OS 线程持有 COM 连接）
view.go                          Native UI 界面
elevate_windows.go               UAC 自提权与错误弹窗
internal/gamezone/gamezone.go    WMI 封装（连接、读方法、写方法、Snapshot）
main_test.go                     基于 ui.NewTester 的无窗口测试
build.ps1                        编译脚本
fan.cmd                          命令行包装器
```

## 实现上的几个坑

1. **读方法不能直接用 `CallMethod`**：go-ole 会丢掉 WMI 的 `[out]` 参数。
   必须 `obj.ExecMethod_("GetFan1Speed")` 拿到 out 参数对象，再读它的 `Data` 属性。
2. **写方法入参必须是 `int32`**（`VT_I4`），传 `uint32` 会报「类型不匹配」。
3. **COM 有线程亲和性**：worker goroutine 必须 `runtime.LockOSThread()`，
   且 `Client` 只在 worker 内使用，界面状态一律经 `win.Update` 回主线程改。
4. **写入成功不等于生效**：固件可能静默忽略，所有写操作都要读回校验。
5. **命令行输出接管**：GUI 子系统默认没有控制台。`ensureStdio` 先用 `GetFileType`
   判断标准句柄是否已可用（重定向时父进程会传），可用就绝不覆盖；不可用才
   `AttachConsole(ATTACH_PARENT_PROCESS)` 并重开 `CONOUT$`。

## 免责声明

本项目与联想公司无关，非官方工具。直接操作硬件接口存在风险，请自行评估后使用。
修改风扇转速不会损坏硬件（固件本身有保护），但**长时间强制最高转速会明显增加噪音和积灰**。

## 参考

- [MyGo](https://github.com/egoist/mygo) — Go 原生桌面 UI 框架
- [go-ole](https://github.com/go-ole/go-ole) — Windows COM 绑定
