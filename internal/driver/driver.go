// Package driver detects whether the Huntkey AIO LCD has a working ADB USB
// driver and, when it does not, installs the embedded WinUSB driver that the
// ADB transport requires. Detection is read-only and works without
// administrative rights; only the driver-store install itself needs elevation.
//
// The package is split in two files:
//
//   - driver.go (this file) holds the pure logic: device-state types, the
//     classification function and the result-marker file handshake. It has no
//     build tag so the whole suite can run unit tests on any platform.
//   - driver_windows.go holds the Windows-only implementation (SetupAPI
//     enumeration, ShellExecute elevation, pnputil).
package driver

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// DeviceHardwareID is the single hardware ID this driver targets: the Huntkey
// AIO LCD reporting model bd10_hangjia. The unrelated MediaTek preloader node
// (PID 2000) is deliberately not matched.
const DeviceHardwareID = `USB\VID_0E8D&PID_201C`

// ADBInterfaceGUID is the standard device-interface GUID used by adb.exe and
// AdbWinUsbApi.dll to discover an Android Debug Bridge transport.
const ADBInterfaceGUID = `{F72FE0D4-CBCB-407D-8814-9ED673D0DD6B}`

// adbCompatibleID is the USB class/subclass/protocol tuple assigned to an ADB
// interface. Current Windows 10/11 builds match this directly in winusb.inf's
// ADB.NT section, so an inbox winusb.inf binding can be fully ADB-capable.
const adbCompatibleID = `USB\Class_FF&SubClass_42&Prot_01`

// DeviceDriverState describes the relationship between the physical device and
// the ADB driver that Windows has bound to it.
type DeviceDriverState int

const (
	// DeviceNotPresent means the hardware ID has no present PnP node.
	DeviceNotPresent DeviceDriverState = iota
	// DevicePresentDriverGood means a real ADB driver is bound.
	DevicePresentDriverGood
	// DevicePresentDriverMismatch means the node exists but has a problem, no
	// driver, or no standard ADB device-interface registration.
	DevicePresentDriverMismatch
)

func (s DeviceDriverState) String() string {
	switch s {
	case DeviceNotPresent:
		return "not-present"
	case DevicePresentDriverGood:
		return "driver-ok"
	case DevicePresentDriverMismatch:
		return "driver-mismatch"
	default:
		return fmt.Sprintf("unknown(%d)", int(s))
	}
}

// StateReason returns a short Chinese description for the GUI.
func StateReason(s DeviceDriverState) string {
	switch s {
	case DeviceNotPresent:
		return "未检测到设备（USB 未枚举）"
	case DevicePresentDriverGood:
		return "ADB 驱动正常"
	case DevicePresentDriverMismatch:
		return "缺少可用的 ADB 驱动"
	default:
		return ""
	}
}

// DeviceInfo is a snapshot of the PnP node that matched DeviceHardwareID.
type DeviceInfo struct {
	Present        bool
	InstanceID     string
	HardwareIDs    []string
	CompatibleIDs  []string
	InterfaceGUIDs []string
	Service        string
	DriverInfPath  string
	DriverDesc     string
	FriendlyName   string
	DriverVersion  string
	ProblemCode    uint32
}

// ClassifyDevice reduces a DeviceInfo to the state the rest of the program
// acts on. Pure and unit-testable.
func ClassifyDevice(info DeviceInfo) DeviceDriverState {
	if !info.Present {
		return DeviceNotPresent
	}
	if info.ProblemCode != 0 || info.DriverInfPath == "" {
		return DevicePresentDriverMismatch
	}
	if strings.EqualFold(info.Service, "WINUSB") {
		for _, guid := range info.InterfaceGUIDs {
			if strings.EqualFold(strings.TrimSpace(guid), ADBInterfaceGUID) {
				return DevicePresentDriverGood
			}
		}
		// Reading DeviceInterfaceGUIDs can be blocked by registry permissions
		// on some systems. The inbox ADB binding is still identifiable from
		// the WinUSB service plus the standard ADB compatible ID.
		for _, id := range info.CompatibleIDs {
			if strings.EqualFold(id, adbCompatibleID) {
				return DevicePresentDriverGood
			}
		}
	}
	return DevicePresentDriverMismatch
}

// InstallOutcome reports what an elevated install produced.
type InstallOutcome struct {
	RebootRequired bool
}

// InstallResult is the payload of the marker-file handshake between the
// normal process and the elevated instance that performs the install.
type InstallResult struct {
	Token       string    `json:"token"`
	RequestedAt time.Time `json:"requestedAt"`
	CompletedAt time.Time `json:"completedAt"`
	Success     bool      `json:"success"`
	Message     string    `json:"message,omitempty"`
}

// Inspector locates the target device PnP node. Read-only; no elevation.
type Inspector interface {
	FindDevice() (DeviceInfo, error)
}

// ResultPath returns the marker file the elevated instance writes and the
// normal process polls. Both run as the same user, so the per-user cache is
// writable by both.
func ResultPath() (string, error) {
	if resultPathOverride != nil {
		return resultPathOverride()
	}
	cacheDir, err := os.UserCacheDir()
	if err != nil {
		return "", fmt.Errorf("locate user cache directory: %w", err)
	}
	return filepath.Join(cacheDir, "OpenHuntkey", "driver-install-result.json"), nil
}

// resultPathOverride is a test hook that redirects the marker-file location.
var resultPathOverride func() (string, error)

// writeResultTo persists res atomically at path.
func writeResultTo(path string, res InstallResult) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.Marshal(res)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "driver-install-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	return nil
}

func readResultFrom(path string) (InstallResult, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return InstallResult{}, err
	}
	var res InstallResult
	if err := json.Unmarshal(data, &res); err != nil {
		return InstallResult{}, err
	}
	return res, nil
}

// WriteResult persists a result marker at ResultPath. Used by the elevated
// instance.
func WriteResult(res InstallResult) error {
	path, err := ResultPath()
	if err != nil {
		return err
	}
	return writeResultTo(path, res)
}

// ReadResult reads the marker file. Used by the normal process.
func ReadResult() (InstallResult, error) {
	path, err := ResultPath()
	if err != nil {
		return InstallResult{}, err
	}
	return readResultFrom(path)
}

// waitForResult polls the marker file until a result whose token matches and
// whose CompletedAt is set appears, or until the timeout elapses. Matching on
// the token makes the handshake robust to stale results from earlier runs.
func waitForResult(token string, timeout time.Duration) (InstallResult, error) {
	path, err := ResultPath()
	if err != nil {
		return InstallResult{}, err
	}
	deadline := time.Now().Add(timeout)
	for {
		if res, err := readResultFrom(path); err == nil &&
			res.Token == token && !res.CompletedAt.IsZero() {
			return res, nil
		}
		if time.Now().After(deadline) {
			return InstallResult{}, fmt.Errorf("等待驱动安装结果超时（%v）", timeout)
		}
		time.Sleep(300 * time.Millisecond)
	}
}

// randomToken returns a 32-hex-char token identifying one install request.
func randomToken() (string, error) {
	var buf [16]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf[:]), nil
}
