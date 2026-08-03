package driver

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestClassifyDevice(t *testing.T) {
	tests := []struct {
		name string
		info DeviceInfo
		want DeviceDriverState
	}{
		{
			name: "not present",
			info: DeviceInfo{Present: false},
			want: DeviceNotPresent,
		},
		{
			name: "inbox ADB winusb bind is good by interface GUID",
			info: DeviceInfo{Present: true, DriverInfPath: "winusb.inf", Service: "WINUSB", InterfaceGUIDs: []string{ADBInterfaceGUID}},
			want: DevicePresentDriverGood,
		},
		{
			name: "inbox ADB winusb bind is good by compatible ID",
			info: DeviceInfo{Present: true, DriverInfPath: `C:\Windows\INF\WinUsb.Inf`, Service: "winusb", CompatibleIDs: []string{`USB\Class_FF&SubClass_42&Prot_01`}},
			want: DevicePresentDriverGood,
		},
		{
			name: "generic winusb without ADB registration is a mismatch",
			info: DeviceInfo{Present: true, DriverInfPath: "winusb.inf", Service: "WINUSB"},
			want: DevicePresentDriverMismatch,
		},
		{
			name: "stale ADB guid with non WinUSB service is a mismatch",
			info: DeviceInfo{Present: true, DriverInfPath: "oem10.inf", Service: "other", InterfaceGUIDs: []string{ADBInterfaceGUID}},
			want: DevicePresentDriverMismatch,
		},
		{
			name: "no driver bound is a mismatch",
			info: DeviceInfo{Present: true, DriverInfPath: ""},
			want: DevicePresentDriverMismatch,
		},
		{
			name: "problem code means mismatch",
			info: DeviceInfo{Present: true, DriverInfPath: "oem10.inf", ProblemCode: 28},
			want: DevicePresentDriverMismatch,
		},
		{
			name: "unverified oem inf is a mismatch",
			info: DeviceInfo{Present: true, DriverInfPath: "oem10.inf"},
			want: DevicePresentDriverMismatch,
		},
		{
			name: "embedded driver inf is good",
			info: DeviceInfo{Present: true, DriverInfPath: "openhuntkey_adb.inf", Service: "WINUSB", InterfaceGUIDs: []string{ADBInterfaceGUID}},
			want: DevicePresentDriverGood,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ClassifyDevice(tt.info); got != tt.want {
				t.Fatalf("ClassifyDevice(%+v) = %v, want %v", tt.info, got, tt.want)
			}
		})
	}
}

func TestStateReason(t *testing.T) {
	if got := StateReason(DeviceNotPresent); got != "未检测到设备（USB 未枚举）" {
		t.Fatalf("StateReason(not present) = %q", got)
	}
	if got := StateReason(DevicePresentDriverGood); got != "ADB 驱动正常" {
		t.Fatalf("StateReason(good) = %q", got)
	}
	if got := StateReason(DevicePresentDriverMismatch); got != "缺少可用的 ADB 驱动" {
		t.Fatalf("StateReason(mismatch) = %q", got)
	}
}

func TestResultMarkerRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "result.json")
	res := InstallResult{
		Token:       "abc123",
		RequestedAt: time.Now(),
		CompletedAt: time.Now(),
		Success:     true,
		Message:     "ok",
	}
	if err := writeResultTo(path, res); err != nil {
		t.Fatalf("writeResultTo: %v", err)
	}
	got, err := readResultFrom(path)
	if err != nil {
		t.Fatalf("readResultFrom: %v", err)
	}
	if got.Token != res.Token || got.Success != res.Success || got.Message != res.Message {
		t.Fatalf("round trip mismatch: %+v", got)
	}
}

func TestWaitForResultIgnoresStaleToken(t *testing.T) {
	orig, err := ResultPath()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "result.json")
	// Redirect ResultPath for this test.
	old := resultPathOverride
	if old != nil {
		t.Fatal("unexpected override already set")
	}
	resultPathOverride = func() (string, error) { return path, nil }
	defer func() { resultPathOverride = old }()
	_ = orig

	stale := InstallResult{
		Token:       "old-token",
		RequestedAt: time.Now(),
		CompletedAt: time.Now(),
		Success:     true,
	}
	if err := writeResultTo(path, stale); err != nil {
		t.Fatal(err)
	}

	// A stale result with a different token must not satisfy the wait.
	done := make(chan error, 1)
	go func() {
		_, err := waitForResult("new-token", 700*time.Millisecond)
		done <- err
	}()

	select {
	case err := <-done:
		if err == nil {
			t.Fatal("expected timeout for stale token")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("waitForResult did not return")
	}
}

func TestRandomTokenUnique(t *testing.T) {
	a, err := randomToken()
	if err != nil {
		t.Fatal(err)
	}
	b, err := randomToken()
	if err != nil {
		t.Fatal(err)
	}
	if a == b {
		t.Fatal("tokens should differ")
	}
	if len(a) != 32 || len(b) != 32 {
		t.Fatalf("tokens should be 32 hex chars, got %d and %d", len(a), len(b))
	}
}

func TestEmbeddedInfSane(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "assets", "runtime", "openhuntkey_adb.inf"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, want := range []string{
		"USB\\VID_0E8D&PID_201C",
		"ClassGuid   = {88BAE032-5A81-49f0-BC3D-A4FF138216D6}",
		"Include = winusb.inf",
		"Needs   = ADB.NT",
		"Needs   = ADB.NT.HW",
		"Needs   = ADB.NT.Services",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("INF missing %q", want)
		}
	}
	if strings.Contains(text, "PID_2000") {
		t.Fatal("INF must not match the MediaTek preloader node")
	}
}
