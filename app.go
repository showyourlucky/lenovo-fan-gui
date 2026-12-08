package main

import (
	"runtime"
	"time"

	"github.com/egoist/mygo"

	"fan-gui/internal/gamezone"
)

// command 是一条提交给 worker 执行的硬件操作。
// run 在 worker 线程（持有 COM 连接）上执行，不要在里面碰界面状态。
type command struct {
	name string
	run  func(c *gamezone.Client) error
}

// fanApp 保存界面状态。
//
// 线程约定：除 cmds 通道外，所有字段只在 UI 主线程读写。
// 后台 worker 一律通过 win.Update 回到主线程后再修改字段，
// 这样界面重绘与状态更新天然串行，不需要额外加锁。
type fanApp struct {
	win *mygo.Window // 窗口创建后赋值；worker 只读它来投递更新

	ready bool   // WMI 是否连接成功
	err   string // 最近一次错误提示
	busy  bool   // 是否有命令正在执行

	snap gamezone.Snapshot // 最近一次硬件采样

	// 以下三个是绑定到界面控件上的“期望值”，正常情况下跟随快照同步。
	fanCooling bool // 极致散热
	winKey     bool // Win 键锁
	tpLock     bool // 触控板锁

	// pending 表示该开关有一次尚未完成的操作：此期间不用快照覆盖它，
	// 避免用户刚点开就被上一轮采样的旧值弹回去。
	pendingFan    bool
	pendingWinKey bool
	pendingTP     bool

	cmds chan command // 提交给 worker 的命令队列
}

func newFanApp() *fanApp {
	return &fanApp{cmds: make(chan command, 8)}
}

// update 把 fn 投递到 UI 主线程执行，执行完自动重绘。
func (a *fanApp) update(fn func()) {
	if a.win == nil {
		return
	}
	a.win.Update(fn)
}

// applySnapshot 把一次采样结果写进界面状态（只在主线程调用）。
func (a *fanApp) applySnapshot(s gamezone.Snapshot) {
	a.snap = s
	if !a.pendingFan {
		a.fanCooling = s.FanCooling
	}
	if !a.pendingWinKey {
		a.winKey = s.WinKeyLocked
	}
	if !a.pendingTP {
		a.tpLock = s.TPLocked
	}
}

// submit 提交一条硬件操作。未连接或已有操作在执行时直接忽略，避免命令堆积。
func (a *fanApp) submit(name string, run func(c *gamezone.Client) error) {
	if !a.ready || a.busy {
		return
	}
	a.busy = true
	select {
	case a.cmds <- command{name: name, run: run}:
	default:
		a.busy = false
	}
}

// runWorker 是后台线程：独占一个 OS 线程持有 COM 连接，
// 串行执行 UI 提交的操作，并周期性采样刷新界面。
func (a *fanApp) runWorker() {
	// COM 对象有线程亲和性，必须把这个 goroutine 钉在同一个 OS 线程上
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	cl := a.connect()
	defer cl.Close()

	// 首次采样：连上后立刻把界面点亮
	snap := cl.Snapshot()
	a.update(func() {
		a.ready = true
		a.err = ""
		a.applySnapshot(snap)
	})

	ticker := time.NewTicker(900 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case cmd := <-a.cmds:
			err := cmd.run(cl)
			snap := cl.Snapshot()
			a.update(func() {
				// 操作结束：先清 pending 再套用快照，让界面回到硬件的真实状态
				a.pendingFan, a.pendingWinKey, a.pendingTP = false, false, false
				a.applySnapshot(snap)
				a.busy = false
				if err != nil {
					a.err = err.Error()
				} else {
					a.err = ""
				}
			})
		case <-ticker.C:
			snap := cl.Snapshot()
			a.update(func() { a.applySnapshot(snap) })
		}
	}
}

// connect 反复尝试连接 WMI，直到成功（通常是权限问题，界面会显示原因）。
func (a *fanApp) connect() *gamezone.Client {
	for {
		cl, err := gamezone.Open()
		if err == nil {
			return cl
		}
		a.update(func() {
			a.ready = false
			a.err = err.Error()
		})
		time.Sleep(2 * time.Second)
	}
}
