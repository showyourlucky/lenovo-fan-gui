package main

import (
	"strconv"

	"github.com/egoist/mygo/ui"

	"fan-gui/internal/gamezone"
)

// view 构建整个界面。mygo 会在状态变化后重新调用它，所以这里只做“读状态 + 画”的事，
// 副作用（发硬件命令）一律放在 OnChange/OnClick 回调里。
func (a *fanApp) view(c *ui.Context) {
	t := c.Theme()

	ui.Column(c).Fill().Children(func() {
		a.renderHeader(c, t)
		ui.Divider(c)

		ui.Scroll(c).Grow(1).FillWidth().Children(func() {
			ui.Column(c).FillWidth().Padding(14).Gap(12).Children(func() {
				a.renderSensors(c, t)
				a.renderFanCooling(c, t)
				a.renderLocks(c, t)
				a.renderError(c, t)
			})
		})
	})
}

// renderHeader 顶部标题与连接状态。
func (a *fanApp) renderHeader(c *ui.Context, t *ui.Theme) {
	ui.Row(c).FillWidth().Padding(14, 16).Gap(10).AlignItems(ui.Center).Children(func() {
		ui.Column(c).Gap(2).Children(func() {
			ui.Text(c, "联想风扇控制").FontSize(16).Bold()
			ui.Text(c, "直接调用 ACPI-WMI，无需联想 Nerve Center").FontSize(11).TextColor(t.TextMuted)
		})
		ui.Spacer(c)

		label, color := "未连接", t.Danger
		if a.ready {
			label, color = "已连接", t.Success
		}
		ui.Text(c, "● "+label).FontSize(11).Bold().TextColor(color)
	})
}

// renderSensors 温度、风机转速的实时读数。
func (a *fanApp) renderSensors(c *ui.Context, t *ui.Theme) {
	a.card(c, t, "sensors", func() {
		ui.Text(c, "硬件状态").FontSize(13).Bold()

		ui.Row(c).FillWidth().Gap(18).Children(func() {
			a.metric(c, t, "机内温度", tempLabel(a.snap.IRTemp),
				"来自主板的 IR 温度传感器（GetIRTemp）。本机的 CPU/GPU 温度接口恒返回 0，只有这个传感器有数据")
			a.metric(c, t, "最高转速", rpmLabel(a.snap.FanMax), "")
		})

		// 每台风扇一行：名称 + 转速 + 占比进度条
		count := a.snap.FanCount
		if count < 1 {
			count = 1
		}
		if count > 2 {
			count = 2
		}
		for i := 1; i <= count; i++ {
			speed := a.snap.Fan1
			if i == 2 {
				speed = a.snap.Fan2
			}
			a.fanBar(c, t, i, speed)
		}
	})
}

// renderFanCooling 「极致散热」开关，对应 WMI 的 SetFanCooling。
func (a *fanApp) renderFanCooling(c *ui.Context, t *ui.Theme) {
	a.card(c, t, "fan-cooling", func() {
		ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Grow(1).Gap(2).Children(func() {
				ui.Text(c, "极致散热").FontSize(13).Bold()
				ui.Text(c, "风扇直接拉满，适合游戏前后短时间压温").FontSize(11).TextColor(t.TextMuted)
			})

			ui.Switch(c, &a.fanCooling).
				Label("极致散热开关").
				Disabled(!a.ready || a.busy || !a.snap.FanSupported).
				OnChange(func() {
					// 先捕获本次点击后的目标值，闭包会被 worker 线程执行
					want := a.fanCooling
					a.pendingFan = true
					a.submit("极致散热", func(cl *gamezone.Client) error {
						return cl.SetFanCooling(want)
					})
				})
		})

		status, color := "未开启", t.TextMuted
		switch {
		case !a.snap.FanSupported:
			status, color = "本机不支持", t.Warning
		case a.snap.FanCooling:
			status, color = "运行中", t.Success
		}
		ui.Text(c, "● "+status).FontSize(11).TextColor(color)
	})
}

// renderLocks Win 键锁与触控板锁。
func (a *fanApp) renderLocks(c *ui.Context, t *ui.Theme) {
	a.card(c, t, "locks", func() {
		ui.Text(c, "开关控制").FontSize(13).Bold()

		a.switchRow(c, t, "Win 键锁", "禁用 Win 键，避免游戏中误触",
			!a.snap.WinKeySupported, &a.winKey, &a.pendingWinKey,
			func(want bool) func(*gamezone.Client) error {
				return func(cl *gamezone.Client) error { return cl.SetWinKeyLocked(want) }
			})

		a.switchRow(c, t, "触控板锁", "禁用触控板，避免打字时误碰",
			!a.snap.TPSupported, &a.tpLock, &a.pendingTP,
			func(want bool) func(*gamezone.Client) error {
				return func(cl *gamezone.Client) error { return cl.SetTPLocked(want) }
			})
	})
}

// renderError 底部错误提示条，没有错误时不占位。
func (a *fanApp) renderError(c *ui.Context, t *ui.Theme) {
	if a.err == "" {
		return
	}
	ui.Column(c).FillWidth().Padding(10, 12).Gap(4).
		Background(t.Surface).Border(1, t.Danger).Radius(t.Radius).
		Children(func() {
			ui.Text(c, a.err).FontSize(11).TextColor(t.Danger).Selectable()
		})
}

// ---------------------------------------------------------------------------
// 局部组件
// ---------------------------------------------------------------------------

// card 统一的卡片外观：浅色底 + 细边框 + 圆角。
func (a *fanApp) card(c *ui.Context, t *ui.Theme, key string, body func()) {
	ui.Column(c).Key(key).FillWidth().Padding(12, 14).Gap(10).
		Background(t.Surface).Border(1, t.Border).Radius(t.Radius).Children(body)
}

// metric 一组“标题 + 数值”，tip 非空时给整组加上悬浮提示。
func (a *fanApp) metric(c *ui.Context, t *ui.Theme, label, value, tip string) {
	col := ui.Column(c).Gap(2)
	if tip != "" {
		col = col.Tooltip(tip)
	}
	col.Children(func() {
		ui.Text(c, label).FontSize(11).TextColor(t.TextMuted)
		ui.Text(c, value).FontSize(15).Bold()
	})
}

// fanBar 单台风扇的转速条。
func (a *fanApp) fanBar(c *ui.Context, t *ui.Theme, index int, speed int) {
	ratio := 0.0
	if a.snap.FanMax > 0 {
		ratio = float64(speed) / float64(a.snap.FanMax)
	}
	if ratio < 0 {
		ratio = 0
	}
	if ratio > 1 {
		ratio = 1
	}

	ui.Column(c).Key("fan-" + strconv.Itoa(index)).FillWidth().Gap(4).Children(func() {
		ui.Row(c).FillWidth().Children(func() {
			ui.Text(c, "风扇 "+strconv.Itoa(index)).FontSize(12).TextColor(t.TextMuted)
			ui.Spacer(c)
			ui.Text(c, rpmLabel(speed)).FontSize(12).Bold()
		})
		ui.Progress(c, ratio)
	})
}

// switchRow 一行“说明 + 开关”，用于 Win 键锁/触控板锁。
func (a *fanApp) switchRow(c *ui.Context, t *ui.Theme, title, desc string,
	unsupported bool, value *bool, pending *bool,
	makeRun func(want bool) func(*gamezone.Client) error) {

	ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() {
		ui.Column(c).Grow(1).Gap(2).Children(func() {
			ui.Text(c, title).FontSize(12).Bold()
			text := desc
			if unsupported {
				text = "本机不支持该功能"
			}
			ui.Text(c, text).FontSize(11).TextColor(t.TextMuted)
		})
		ui.Switch(c, value).
			Label(title + "开关").
			Disabled(!a.ready || a.busy || unsupported).
			OnChange(func() {
				want := *value
				*pending = true
				a.submit(title, makeRun(want))
			})
	})
}

// ---------------------------------------------------------------------------
// 小工具
// ---------------------------------------------------------------------------

// tempLabel 温度读数；0 表示本机 BIOS 没有提供该数值。
func tempLabel(v int) string {
	if v <= 0 {
		return "不可用"
	}
	return strconv.Itoa(v) + " °C"
}

// rpmLabel 转速读数；0 表示读不到。
func rpmLabel(v int) string {
	if v <= 0 {
		return "—"
	}
	return strconv.Itoa(v) + " rpm"
}
