//go:build windows

package lcd

import (
	"errors"
	"sync"
	"testing"
	"time"

	"open-huntkey/internal/driver"
)

// fakeDriverAccess implements driverAccessor for tests.
type fakeDriverAccess struct {
	mu           sync.Mutex
	state        driver.DeviceDriverState
	findErr      error
	requestErr   error
	result       driver.InstallResult
	requestCalls int
	requestDone  chan struct{} // set to block RequestInstall until closed
}

func (f *fakeDriverAccess) FindDevice() (driver.DeviceInfo, error) {
	if f.findErr != nil {
		return driver.DeviceInfo{}, f.findErr
	}
	switch f.state {
	case driver.DevicePresentDriverGood:
		return driver.DeviceInfo{Present: true, DriverInfPath: "winusb.inf", Service: "WINUSB", InterfaceGUIDs: []string{driver.ADBInterfaceGUID}}, nil
	case driver.DevicePresentDriverMismatch:
		return driver.DeviceInfo{Present: true, DriverInfPath: "winusb.inf", Service: "WINUSB"}, nil
	default:
		return driver.DeviceInfo{}, nil
	}
}

func (f *fakeDriverAccess) RequestInstall(exePath, infPath string) (driver.InstallResult, error) {
	f.mu.Lock()
	f.requestCalls++
	f.mu.Unlock()
	if f.requestDone != nil {
		<-f.requestDone
	}
	if f.requestErr != nil {
		return driver.InstallResult{}, f.requestErr
	}
	return f.result, nil
}

func newTestManager() *Manager {
	manager := &Manager{
		wake:  make(chan struct{}, 1),
		state: State{Phase: PhaseDisconnected},
	}
	return manager
}

func TestUpdateDriverHintPublishesMismatch(t *testing.T) {
	manager := newTestManager()
	fake := &fakeDriverAccess{state: driver.DevicePresentDriverMismatch}
	manager.driverAccess = fake

	var got State
	manager.Subscribe(func(s State) { got = s })
	manager.updateDriverHint(errors.New("未检测到显示设备，请检查 USB 连接和设备供电"))

	if !got.DriverNeedsInstall {
		t.Fatal("expected DriverNeedsInstall=true for mismatch")
	}
	if got.Message != "检测到显示设备，但 ADB 接口未正确注册，请点击“修复 ADB 驱动”" {
		t.Fatalf("unexpected message: %q", got.Message)
	}
}

func TestUpdateDriverHintMismatchBeatsAuthorizationText(t *testing.T) {
	// When the driver is mismatched, the adb error text (which may only
	// mention an emulator row) must NOT hide the driver-install offer.
	manager := newTestManager()
	fake := &fakeDriverAccess{state: driver.DevicePresentDriverMismatch}
	manager.driverAccess = fake

	var got State
	manager.Subscribe(func(s State) { got = s })
	manager.updateDriverHint(errors.New("没有已授权的显示设备；当前设备: emulator-5554 (offline)"))

	if !got.DriverNeedsInstall {
		t.Fatal("driver mismatch must take priority over adb authorization text")
	}
	if got.Message != "检测到显示设备，但 ADB 接口未正确注册，请点击“修复 ADB 驱动”" {
		t.Fatalf("unexpected message: %q", got.Message)
	}
}

func TestUpdateDriverHintAuthorization(t *testing.T) {
	manager := newTestManager()
	fake := &fakeDriverAccess{state: driver.DevicePresentDriverGood}
	manager.driverAccess = fake

	var got State
	manager.Subscribe(func(s State) { got = s })
	manager.updateDriverHint(errors.New("没有已授权的显示设备；当前设备: emulator-5554 (offline)"))

	if got.DriverNeedsInstall {
		t.Fatal("authorization error must not imply a driver install when driver is good")
	}
	if got.Message != "检测到显示设备，请在设备屏幕上点击“允许 USB 调试”" {
		t.Fatalf("unexpected message: %q", got.Message)
	}
}

func TestUpdateDriverHintNotPresentDoesNotPromptInstall(t *testing.T) {
	manager := newTestManager()
	fake := &fakeDriverAccess{state: driver.DeviceNotPresent}
	manager.driverAccess = fake

	var got State
	manager.Subscribe(func(s State) { got = s })
	manager.updateDriverHint(errors.New("未检测到显示设备，请检查 USB 连接和设备供电"))

	if got.DriverNeedsInstall {
		t.Fatal("a non-present USB device must not offer a driver repair")
	}
	if got.DriverInstallStatus != "未检测到设备（USB 未枚举）" {
		t.Fatalf("unexpected driver status: %q", got.DriverInstallStatus)
	}
	if got.Message != "Windows 未检测到显示设备的 USB 接口，请检查数据线并将设备完全断电后重连" {
		t.Fatalf("unexpected message: %q", got.Message)
	}
	time.Sleep(50 * time.Millisecond)
	fake.mu.Lock()
	calls := fake.requestCalls
	fake.mu.Unlock()
	if calls != 0 {
		t.Fatalf("non-present device unexpectedly requested UAC install %d time(s)", calls)
	}
}

func TestUpdateDriverHintNotPresentBeatsUnrelatedOfflineADBRow(t *testing.T) {
	manager := newTestManager()
	manager.driverAccess = &fakeDriverAccess{state: driver.DeviceNotPresent}

	var got State
	manager.Subscribe(func(s State) { got = s })
	manager.updateDriverHint(errors.New("没有已授权的显示设备；当前设备: emulator-5554 (offline)"))

	if got.Message != "Windows 未检测到显示设备的 USB 接口，请检查数据线并将设备完全断电后重连" {
		t.Fatalf("unrelated ADB row hid the missing target USB node: %q", got.Message)
	}
}

func TestAutoPromptFiresOnce(t *testing.T) {
	manager := newTestManager()
	fake := &fakeDriverAccess{
		state:       driver.DevicePresentDriverMismatch,
		requestDone: make(chan struct{}),
	}
	manager.driverAccess = fake

	// First call latches the auto-prompt and spawns the flow goroutine.
	manager.updateDriverHint(errors.New("x"))
	// Let the goroutine reach RequestInstall.
	deadline := time.Now().Add(2 * time.Second)
	for {
		fake.mu.Lock()
		n := fake.requestCalls
		fake.mu.Unlock()
		if n >= 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("auto-prompt flow never called RequestInstall")
		}
		time.Sleep(10 * time.Millisecond)
	}

	// A second mismatch must not spawn another install while one is in flight.
	manager.updateDriverHint(errors.New("y"))
	time.Sleep(100 * time.Millisecond)
	fake.mu.Lock()
	calls := fake.requestCalls
	fake.mu.Unlock()
	if calls != 1 {
		t.Fatalf("expected exactly 1 auto-prompt RequestInstall, got %d", calls)
	}
	close(fake.requestDone)
}

func TestRequestDriverInstallRejectsConcurrent(t *testing.T) {
	manager := newTestManager()
	fake := &fakeDriverAccess{
		state:       driver.DevicePresentDriverMismatch,
		requestDone: make(chan struct{}),
	}
	manager.driverAccess = fake

	if err := manager.RequestDriverInstall(); err != nil {
		t.Fatalf("first RequestDriverInstall: %v", err)
	}
	if err := manager.RequestDriverInstall(); err == nil {
		t.Fatal("second concurrent RequestDriverInstall should fail")
	}
	close(fake.requestDone)
}

func TestSessionErrorPreservesDriverHint(t *testing.T) {
	manager := newTestManager()
	manager.driverAccess = &fakeDriverAccess{state: driver.DevicePresentDriverMismatch}
	manager.publish(func(s *State) { s.DriverNeedsInstall = true })

	var got State
	manager.Subscribe(func(s State) { got = s })
	manager.sessionError(errors.New("保活心跳失败: EOF"))

	if got.Message != "ADB 驱动异常，请点击“修复 ADB 驱动”后重试" {
		t.Fatalf("unexpected message: %q", got.Message)
	}
}
