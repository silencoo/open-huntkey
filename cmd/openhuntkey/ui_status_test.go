//go:build windows

package main

import (
	"testing"

	"open-huntkey/internal/lcd"
)

func TestConnectionStatusTextShowsSpecificError(t *testing.T) {
	tests := []struct {
		name  string
		state lcd.State
		want  string
	}{
		{
			name:  "USB not enumerated",
			state: lcd.State{Phase: lcd.PhaseError, DriverInstallStatus: "未检测到设备（USB 未枚举）"},
			want:  "USB 未检测",
		},
		{
			name:  "driver mismatch",
			state: lcd.State{Phase: lcd.PhaseError, DriverNeedsInstall: true},
			want:  "ADB 驱动异常",
		},
		{
			name:  "authorization",
			state: lcd.State{Phase: lcd.PhaseError, Message: "检测到显示设备，请在设备屏幕上点击“允许 USB 调试”"},
			want:  "等待 USB 授权",
		},
		{
			name:  "generic retry",
			state: lcd.State{Phase: lcd.PhaseError},
			want:  "等待重连",
		},
		{
			name:  "active",
			state: lcd.State{Phase: lcd.PhaseActive},
			want:  "保活正常",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := connectionStatusText(test.state); got != test.want {
				t.Fatalf("connectionStatusText() = %q, want %q", got, test.want)
			}
		})
	}
}
