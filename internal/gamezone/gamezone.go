// Package gamezone 封装联想 ACPI-WMI 接口 LENOVO_GAMEZONE_DATA。
//
// 该 WMI 类由 BIOS 通过 ACPI-WMI 映射器（设备 ACPI\PNP0C14\GMZN_0）实现，
// Lenovo Nerve Center 的「极致散热」等内容只是它的一层界面，因此本包不依赖任何联想服务。
//
// 重要限制：
//   - 调用该 WMI 类的所有方法都需要管理员权限；
//   - COM 对象有线程亲和性，Client 必须在同一个 OS 线程上创建和使用，
//     app.go 里用一个固定线程的 worker goroutine 独占它。
package gamezone

import (
	"fmt"

	"github.com/go-ole/go-ole"
	"github.com/go-ole/go-ole/oleutil"
	"golang.org/x/sys/windows"
)

const (
	wmiNamespace = `root\wmi`
	wmiClass     = "LENOVO_GAMEZONE_DATA"
)

// Client 是 LENOVO_GAMEZONE_DATA 实例的连接句柄。
// 不是并发安全的：只允许由持有它的 worker goroutine 调用。
type Client struct {
	svc  *ole.IDispatch // SWbemServices
	inst *ole.IDispatch // 实例（ACPI\PNP0C14\GMZN_0）
}

// Logf 是可选日志钩子，worker 会用它记录错误；默认丢弃，避免污染 GUI 输出。
var Logf = func(format string, args ...interface{}) {}

// Open 在当前 OS 线程上初始化 COM 并连接到 LENOVO_GAMEZONE_DATA 实例。
// 返回错误时调用方应提示用户以管理员身份运行。
func Open() (*Client, error) {
	// 多线程套间即可：WMI 的 SWbemLocator 支持 MTA
	if err := ole.CoInitializeEx(0, ole.COINIT_MULTITHREADED); err != nil {
		return nil, fmt.Errorf("初始化 COM 失败: %w", err)
	}

	c := &Client{}

	locUnknown, err := oleutil.CreateObject("WbemScripting.SWbemLocator")
	if err != nil {
		c.Close()
		return nil, fmt.Errorf("创建 WMI 定位器失败: %w", err)
	}
	loc, err := locUnknown.QueryInterface(ole.IID_IDispatch)
	locUnknown.Release()
	if err != nil {
		c.Close()
		return nil, fmt.Errorf("获取 WMI 定位器接口失败: %w", err)
	}
	defer loc.Release()

	svcRaw, err := oleutil.CallMethod(loc, "ConnectServer", ".", wmiNamespace)
	if err != nil {
		c.Close()
		return nil, fmt.Errorf("连接 %s 失败（请以管理员身份运行）: %w", wmiNamespace, err)
	}
	c.svc = svcRaw.ToIDispatch()
	if c.svc == nil {
		c.Close()
		return nil, fmt.Errorf("连接 %s 失败：返回对象为空", wmiNamespace)
	}

	// 实例：ACPI 设备只有一个实例，取第一条即可
	resRaw, err := oleutil.CallMethod(c.svc, "ExecQuery", "SELECT * FROM "+wmiClass)
	if err != nil {
		c.Close()
		return nil, fmt.Errorf("查询 %s 实例失败: %w", wmiClass, err)
	}
	defer resRaw.Clear()
	set := resRaw.ToIDispatch()
	if set == nil {
		c.Close()
		return nil, fmt.Errorf("查询 %s 实例失败：结果集为空", wmiClass)
	}
	defer set.Release()

	if err := oleutil.ForEach(set, func(v *ole.VARIANT) error {
		if c.inst == nil {
			c.inst = v.ToIDispatch()
		}
		return nil
	}); err != nil {
		c.Close()
		return nil, fmt.Errorf("遍历 %s 实例失败: %w", wmiClass, err)
	}
	if c.inst == nil {
		c.Close()
		return nil, fmt.Errorf("未找到 %s 实例，本机可能不支持联想游戏控制 WMI 接口", wmiClass)
	}

	return c, nil
}

// Close 释放 COM 对象并反初始化当前线程的 COM。
func (c *Client) Close() {
	if c.inst != nil {
		c.inst.Release()
		c.inst = nil
	}
	if c.svc != nil {
		c.svc.Release()
		c.svc = nil
	}
	ole.CoUninitialize()
}

// read 调用无入参的查询方法，并从返回的 [out] 参数对象里取 Data。
// WMI 方法的返回值不能直接用 IDispatch 的返回值（go-ole 会丢掉 out 参数），
// 必须先 ExecMethod_ 拿到 out 参数对象，再读它的 Data 属性。
func (c *Client) read(method string) (uint32, error) {
	r, err := oleutil.CallMethod(c.inst, "ExecMethod_", method)
	if err != nil {
		return 0, fmt.Errorf("%s 调用失败: %w", method, err)
	}
	defer r.Clear()

	out := r.ToIDispatch()
	if out == nil {
		return 0, fmt.Errorf("%s 未返回参数对象", method)
	}
	defer out.Release()

	pv, err := oleutil.GetProperty(out, "Data")
	if err != nil {
		return 0, fmt.Errorf("%s 读取 Data 失败: %w", method, err)
	}
	defer pv.Clear()

	switch v := pv.Value().(type) {
	case int32:
		return uint32(v), nil
	case int64:
		return uint32(v), nil
	case uint32:
		return v, nil
	case nil:
		return 0, fmt.Errorf("%s 的返回值为空", method)
	default:
		return 0, fmt.Errorf("%s 返回类型异常: %T", method, v)
	}
}

// write 调用带单个 Data 入参的方法。
// SWbemObject 通过 IDispatch 暴露方法定义，可直接按位置传参调用（与 VBScript
// 的 obj.SetFanCooling(1) 等价）；执行成功不代表生效，调用方需读回校验。
func (c *Client) write(method string, value uint32) error {
	// 入参必须是 VT_I4：SWbemObject 的 IDispatch 不接受 VT_UI4（会报“类型不匹配”），
	// 与 VBScript 里整数默认 VT_I4 一致，WMI 会自行转成方法的 uint32 形参。
	r, err := oleutil.CallMethod(c.inst, method, int32(value))
	if err != nil {
		return fmt.Errorf("%s 执行失败: %w", method, err)
	}
	r.Clear()
	return nil
}

// ---------------------------------------------------------------------------
// 具体能力封装
// ---------------------------------------------------------------------------

// IsSupported 报告本机是否支持「极致散热」。
func (c *Client) IsSupported() bool {
	v, err := c.read("IsSupportFanCooling")
	if err != nil {
		Logf("读取 IsSupportFanCooling 失败: %v", err)
		return false
	}
	return v == 1
}

// FanCoolingOn 报告极致散热是否正在运行。
func (c *Client) FanCoolingOn() bool {
	v, err := c.read("GetFanCoolingStatus")
	if err != nil {
		Logf("读取 GetFanCoolingStatus 失败: %v", err)
		return false
	}
	return v == 1
}

// SetFanCooling 开关极致散热（把风扇拉到最高转速）。
func (c *Client) SetFanCooling(on bool) error {
	v := uint32(0)
	if on {
		v = 1
	}
	return c.write("SetFanCooling", v)
}

// FanCount 返回风扇数量（通常 1 或 2）。
func (c *Client) FanCount() int {
	v, err := c.read("GetFanCount")
	if err != nil {
		Logf("读取 GetFanCount 失败: %v", err)
		return 0
	}
	return int(v)
}

// FanSpeed 返回第 n 个风扇（1 或 2）的当前转速，单位 rpm。
func (c *Client) FanSpeed(n int) int {
	method := "GetFan1Speed"
	if n == 2 {
		method = "GetFan2Speed"
	}
	v, err := c.read(method)
	if err != nil {
		Logf("读取 %s 失败: %v", method, err)
		return 0
	}
	return int(v)
}

// FanMaxSpeed 返回风扇最大转速（注意固件的散热模式可能短暂超过该值）。
func (c *Client) FanMaxSpeed() int {
	v, err := c.read("GetFanMaxSpeed")
	if err != nil {
		Logf("读取 GetFanMaxSpeed 失败: %v", err)
		return 0
	}
	return int(v)
}

// IRTemp 返回主板 IR 温度传感器的摄氏度读数。
// 注意：本机的 GetCPUTemp / GetGPUTemp 恒返回 0（固件未实现），
// 只有这个传感器有真实数据，所以界面用它作为温度读数。
func (c *Client) IRTemp() int {
	v, err := c.read("GetIRTemp")
	if err != nil {
		Logf("读取 GetIRTemp 失败: %v", err)
		return 0
	}
	return int(v)
}

// WinKeyLocked 报告 Win 键是否被禁用（游戏键锁）。
func (c *Client) WinKeyLocked() bool {
	v, err := c.read("GetWinKeyStatus")
	if err != nil {
		Logf("读取 GetWinKeyStatus 失败: %v", err)
		return false
	}
	return v == 1
}

// SetWinKeyLocked 禁用/恢复 Win 键。
func (c *Client) SetWinKeyLocked(locked bool) error {
	v := uint32(0)
	if locked {
		v = 1
	}
	return c.write("SetWinKeyStatus", v)
}

// IsWinKeySupported 报告本机是否支持 Win 键锁。
func (c *Client) IsWinKeySupported() bool {
	v, err := c.read("IsSupportDisableWinKey")
	if err != nil {
		Logf("读取 IsSupportDisableWinKey 失败: %v", err)
		return false
	}
	return v == 1
}

// TPLocked 报告触控板是否被禁用。
func (c *Client) TPLocked() bool {
	v, err := c.read("GetTPStatus")
	if err != nil {
		Logf("读取 GetTPStatus 失败: %v", err)
		return false
	}
	return v == 1
}

// SetTPLocked 禁用/恢复触控板。
func (c *Client) SetTPLocked(locked bool) error {
	v := uint32(0)
	if locked {
		v = 1
	}
	return c.write("SetTPStatus", v)
}

// IsTPSupported 报告本机是否支持触控板锁。
func (c *Client) IsTPSupported() bool {
	v, err := c.read("IsSupportDisableTP")
	if err != nil {
		Logf("读取 IsSupportDisableTP 失败: %v", err)
		return false
	}
	return v == 1
}

// Version 返回 WMI 接口版本号。
func (c *Client) Version() int {
	v, err := c.read("GetVersion")
	if err != nil {
		Logf("读取 GetVersion 失败: %v", err)
		return 0
	}
	return int(v)
}

// IsAdmin 报告当前进程是否以管理员身份运行（WMI 调用必需）。
// 判断方式：当前令牌是否属于内置 Administrators 组，这是 Windows 上最可靠的做法。
func IsAdmin() bool {
	var sid *windows.SID
	// 构造内置管理员组 SID：S-1-5-32-544
	err := windows.AllocateAndInitializeSid(
		&windows.SECURITY_NT_AUTHORITY, 2,
		windows.SECURITY_BUILTIN_DOMAIN_RID, windows.DOMAIN_ALIAS_RID_ADMINS,
		0, 0, 0, 0, 0, 0, &sid)
	if err != nil {
		return false
	}
	defer windows.FreeSid(sid)

	member, err := windows.Token(0).IsMember(sid)
	if err != nil {
		return false
	}
	return member
}

// ---------------------------------------------------------------------------
// 快照
// ---------------------------------------------------------------------------

// Snapshot 是一次完整采样的只读状态。
// 温度/散热档位为 0 表示本机 BIOS 未提供该数值（可以正常调用但没有数据）。
type Snapshot struct {
	Version      int  // WMI 接口版本
	FanSupported bool // 是否支持「极致散热」
	FanCooling   bool // 极致散热是否正在运行
	FanCount     int  // 风扇数量
	Fan1         int  // 风扇1 转速 rpm
	Fan2         int  // 风扇2 转速 rpm
	FanMax       int  // 固件报告的最大转速 rpm

	IRTemp int // 主板 IR 温度传感器读数，0 表示不可用

	WinKeySupported bool // 是否支持 Win 键锁
	WinKeyLocked    bool // Win 键是否被禁用
	TPSupported     bool // 是否支持触控板锁
	TPLocked        bool // 触控板是否被禁用
}

// Snapshot 采样一次完整状态。失败的方法会被记为 0/false，不影响其它字段。
// 调用比较重（约 12 次 WMI 调用），按秒级间隔使用即可。
func (c *Client) Snapshot() Snapshot {
	return Snapshot{
		Version:         c.Version(),
		FanSupported:    c.IsSupported(),
		FanCooling:      c.FanCoolingOn(),
		FanCount:        c.FanCount(),
		Fan1:            c.FanSpeed(1),
		Fan2:            c.FanSpeed(2),
		FanMax:          c.FanMaxSpeed(),
		IRTemp:          c.IRTemp(),
		WinKeySupported: c.IsWinKeySupported(),
		WinKeyLocked:    c.WinKeyLocked(),
		TPSupported:     c.IsTPSupported(),
		TPLocked:        c.TPLocked(),
	}
}
