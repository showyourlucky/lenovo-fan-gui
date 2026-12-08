package main

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"fan-gui/internal/gamezone"
)

// newTestApp 构造一个“已连接 + 已有采样数据”的应用状态，便于无窗口渲染。
func newTestApp() *fanApp {
	app := newFanApp()
	app.ready = true
	app.snap = gamezone.Snapshot{
		Version:         2,
		FanSupported:    true,
		FanCooling:      false,
		FanCount:        2,
		Fan1:            2600,
		Fan2:            2500,
		FanMax:          3400,
		IRTemp:          55,
		WinKeySupported: true,
		TPSupported:     true,
	}
	return app
}

// TestViewRendersSensors 验证界面把采样数据如实画出来。
func TestViewRendersSensors(t *testing.T) {
	app := newTestApp()
	tt := ui.NewTester(app.view, 470, 700)

	for _, want := range []string{
		"联想风扇控制",
		"已连接",
		"机内温度",
		"55 °C",
		"风扇 1",
		"2600 rpm",
		"风扇 2",
		"2500 rpm",
		"3400 rpm",
		"未开启", // 极致散热未开
	} {
		if !tt.HasText(want) {
			t.Errorf("界面缺少文本 %q，当前文本: %q", want, tt.Texts())
		}
	}
}

// TestViewHidesRemovedThermal 验证已删除的「散热档位」不再出现在界面上。
func TestViewHidesRemovedThermal(t *testing.T) {
	app := newTestApp()
	tt := ui.NewTester(app.view, 470, 700)

	for _, gone := range []string{"散热档位", "散热优先", "默认"} {
		if tt.HasText(gone) {
			t.Errorf("界面不应再出现 %q（该功能实测无效已删除）", gone)
		}
	}
}

// TestViewShowsUnavailableTemp 验证温度读数为 0 时显示“不可用”而不是 0 °C。
func TestViewShowsUnavailableTemp(t *testing.T) {
	app := newTestApp()
	app.snap.IRTemp = 0
	tt := ui.NewTester(app.view, 470, 700)

	if !tt.HasText("不可用") {
		t.Errorf("温度为 0 时应显示“不可用”，当前文本: %q", tt.Texts())
	}
}

// TestToggleFanCoolingSubmits 验证点击开关会把命令投递给 worker。
func TestToggleFanCoolingSubmits(t *testing.T) {
	app := newTestApp()
	tt := ui.NewTester(app.view, 470, 700)

	if err := tt.Click("极致散热开关"); err != nil {
		t.Fatalf("点击极致散热开关失败: %v", err)
	}

	if !app.fanCooling {
		t.Error("开关绑定值没有被置为 true")
	}
	if !app.pendingFan {
		t.Error("没有标记 pendingFan，快照会覆盖用户操作")
	}
	if !app.busy {
		t.Error("没有置 busy，可能重复提交命令")
	}

	select {
	case cmd := <-app.cmds:
		if cmd.name != "极致散热" {
			t.Errorf("命令名称 = %q，期望 %q", cmd.name, "极致散热")
		}
		if cmd.run == nil {
			t.Error("命令缺少执行函数")
		}
	default:
		t.Fatal("没有提交任何命令")
	}
}

// TestToggleWinKeySubmits 验证 Win 键锁开关同样会投递命令。
func TestToggleWinKeySubmits(t *testing.T) {
	app := newTestApp()
	tt := ui.NewTester(app.view, 470, 700)

	if err := tt.Click("Win 键锁开关"); err != nil {
		t.Fatalf("点击 Win 键锁开关失败: %v", err)
	}
	if !app.winKey {
		t.Error("Win 键锁绑定值没有被置为 true")
	}
	if !app.pendingWinKey {
		t.Error("没有标记 pendingWinKey")
	}
}

// TestApplySnapshotKeepsPending 验证有未完成操作时不会被旧快照回弹。
func TestApplySnapshotKeepsPending(t *testing.T) {
	app := newTestApp()
	app.fanCooling = true
	app.pendingFan = true

	app.applySnapshot(gamezone.Snapshot{FanCooling: false, WinKeyLocked: true, WinKeySupported: true})

	if !app.fanCooling {
		t.Error("pending 期间的开关值被快照覆盖了")
	}
	if !app.winKey {
		t.Error("没有 pending 的开关应当跟随快照更新")
	}
}
