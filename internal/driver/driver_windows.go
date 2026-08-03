//go:build windows

package driver

import (
	"bytes"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// devpropKey builds a DEVPROPKEY from its format GUID and property ID. The
// x/sys/windows package does not export these constants, so they are defined
// here from the SDK's devpkey.h values.
func devpropKey(d1 uint32, d2, d3 uint16, d4 [8]byte, pid uint32) windows.DEVPROPKEY {
	return windows.DEVPROPKEY{
		FmtID: windows.DEVPROPGUID{
			Data1: d1, Data2: d2, Data3: d3, Data4: d4,
		},
		PID: windows.DEVPROPID(pid),
	}
}

// Device properties read during detection. PID values are load-bearing:
// DriverInfPath=5, DriverDesc=4, Service=6, DriverVersion=3.
var (
	devpkeyDeviceDriverVersion = devpropKey(0xA8B865DD, 0x2E3D, 0x4094, [8]byte{0xAD, 0x97, 0xE5, 0x93, 0xA7, 0x0C, 0x75, 0xD6}, 3)
	devpkeyDeviceDriverDesc    = devpropKey(0xA8B865DD, 0x2E3D, 0x4094, [8]byte{0xAD, 0x97, 0xE5, 0x93, 0xA7, 0x0C, 0x75, 0xD6}, 4)
	devpkeyDeviceDriverInfPath = devpropKey(0xA8B865DD, 0x2E3D, 0x4094, [8]byte{0xAD, 0x97, 0xE5, 0x93, 0xA7, 0x0C, 0x75, 0xD6}, 5)
	devpkeyDeviceService       = devpropKey(0xA45C254E, 0xDF1C, 0x4EFD, [8]byte{0x80, 0x20, 0x67, 0xD1, 0x46, 0xA8, 0x50, 0xE0}, 6)
)

var (
	shell32           = syscall.NewLazyDLL("shell32.dll")
	procShellExecuteW = shell32.NewProc("ShellExecuteW")

	newdev           = syscall.NewLazyDLL("newdev.dll")
	procUpdateDriver = newdev.NewProc("UpdateDriverForPlugAndPlayDevicesW")
)

// windowsInspector implements Inspector through SetupAPI. Enumeration is
// read-only and works for a standard user; only driver-store changes need
// elevation.
type windowsInspector struct{}

func (windowsInspector) FindDevice() (DeviceInfo, error) {
	var info DeviceInfo
	devInfo, err := windows.SetupDiGetClassDevsEx(
		nil, "", 0,
		windows.DIGCF_ALLCLASSES|windows.DIGCF_PRESENT,
		0, "",
	)
	if err != nil {
		return info, err
	}
	defer devInfo.Close()

	for index := 0; ; index++ {
		devData, err := windows.SetupDiEnumDeviceInfo(devInfo, index)
		if err != nil {
			if errors.Is(err, windows.ERROR_NO_MORE_ITEMS) {
				break
			}
			return info, err
		}
		instanceID, err := windows.SetupDiGetDeviceInstanceId(devInfo, devData)
		if err != nil {
			continue
		}
		if !strings.HasPrefix(strings.ToUpper(instanceID), DeviceHardwareID) {
			continue
		}

		info.Present = true
		info.InstanceID = instanceID
		info.HardwareIDs = stringList(devInfo.DeviceRegistryProperty(devData, windows.SPDRP_HARDWAREID))
		info.CompatibleIDs = stringList(devInfo.DeviceRegistryProperty(devData, windows.SPDRP_COMPATIBLEIDS))
		info.InterfaceGUIDs = deviceInterfaceGUIDs(devInfo, devData)
		info.DriverDesc = propString(windows.SetupDiGetDeviceProperty(devInfo, devData, &devpkeyDeviceDriverDesc))
		info.DriverInfPath = propString(windows.SetupDiGetDeviceProperty(devInfo, devData, &devpkeyDeviceDriverInfPath))
		info.Service = propString(windows.SetupDiGetDeviceProperty(devInfo, devData, &devpkeyDeviceService))
		info.DriverVersion = propString(windows.SetupDiGetDeviceProperty(devInfo, devData, &devpkeyDeviceDriverVersion))
		info.FriendlyName = propString(devInfo.DeviceRegistryProperty(devData, windows.SPDRP_FRIENDLYNAME))

		// The vendored SetupDiGetDeviceProperty only handles DEVPROP_TYPE_STRING
		// and returns "unimplemented property type" for the numeric problem
		// property, so the config manager API is used instead.
		var status, problem uint32
		if err := windows.CM_Get_DevNode_Status(&status, &problem, devData.DevInst, 0); err == nil {
			info.ProblemCode = problem
		}
		return info, nil
	}
	return info, nil // not present
}

// deviceInterfaceGUIDs reads the standard DeviceInterfaceGUIDs value from the
// device's hardware registry key. The inbox winusb.inf ADB.NT.HW section sets
// this to ADBInterfaceGUID; adb.exe uses it for transport discovery.
func deviceInterfaceGUIDs(devInfo windows.DevInfo, devData *windows.DevInfoData) []string {
	key, err := windows.SetupDiOpenDevRegKey(
		devInfo, devData, windows.DICS_FLAG_GLOBAL, 0, windows.DIREG_DEV, windows.KEY_QUERY_VALUE,
	)
	if err != nil {
		return nil
	}
	defer windows.RegCloseKey(key)

	name, err := windows.UTF16PtrFromString("DeviceInterfaceGUIDs")
	if err != nil {
		return nil
	}
	var valueType uint32
	var size uint32
	if err := windows.RegQueryValueEx(key, name, nil, &valueType, nil, &size); err != nil || size < 2 {
		return nil
	}
	buf := make([]byte, size)
	if err := windows.RegQueryValueEx(key, name, nil, &valueType, &buf[0], &size); err != nil {
		return nil
	}
	if valueType != windows.REG_SZ && valueType != windows.REG_MULTI_SZ {
		return nil
	}
	units := unsafe.Slice((*uint16)(unsafe.Pointer(&buf[0])), len(buf)/2)
	var values []string
	start := 0
	for index, unit := range units {
		if unit != 0 {
			continue
		}
		if index > start {
			values = append(values, windows.UTF16ToString(units[start:index]))
		}
		start = index + 1
	}
	return values
}

// propString normalizes the interface{} returned by the SetupAPI property
// getters into a string, mapping nil/error to "".
func propString(value interface{}, err error) string {
	if err != nil || value == nil {
		return ""
	}
	if s, ok := value.(string); ok {
		return s
	}
	return ""
}

// stringList accepts either a REG_SZ string or a REG_MULTI_SZ []string (as
// returned by DeviceRegistryProperty depending on the property).
func stringList(value interface{}, err error) []string {
	if err != nil || value == nil {
		return nil
	}
	switch v := value.(type) {
	case string:
		return []string{v}
	case []string:
		return v
	default:
		return nil
	}
}

// Driver is the main entry point of the package.
type Driver struct {
	inspector Inspector
}

func New() *Driver {
	return &Driver{inspector: windowsInspector{}}
}

// FindDevice delegates to the configured inspector.
func (d *Driver) FindDevice() (DeviceInfo, error) {
	if d.inspector == nil {
		return windowsInspector{}.FindDevice()
	}
	return d.inspector.FindDevice()
}

// NeedsInstall inspects the device and classifies its driver state.
func (d *Driver) NeedsInstall() (DeviceDriverState, string) {
	info, err := d.FindDevice()
	if err != nil {
		return DeviceNotPresent, "无法检测设备驱动: " + err.Error()
	}
	st := ClassifyDevice(info)
	return st, StateReason(st)
}

// RequestInstall runs in the normal (non-elevated) process. It relaunches the
// program elevated to perform the install, then blocks until the elevated
// instance writes its result or the timeout elapses.
func (d *Driver) RequestInstall(exePath, infPath string) (InstallResult, error) {
	token, err := randomToken()
	if err != nil {
		return InstallResult{}, fmt.Errorf("生成安装令牌失败: %w", err)
	}
	if path, err := ResultPath(); err == nil {
		_ = os.Remove(path) // drop stale result from a previous run
	}
	args := fmt.Sprintf(`--install-adb-driver "%s" --driver-token %s`, infPath, token)
	if err := launchElevated(exePath, args); err != nil {
		return InstallResult{}, err
	}
	return waitForResult(token, 120*time.Second)
}

// Install runs inside the elevated instance only. It stages the INF in the
// driver store, binds it to the device, then re-inspects the node.
func (d *Driver) Install(infPath string) (InstallOutcome, error) {
	// pnputil /add-driver has no /force flag; the driver may already be staged
	// from a previous run, in which case the command still succeeds.
	pnputilErr := runPnputil(infPath)
	if pnputilErr != nil {
		log.Printf("pnputil add-driver: %v", pnputilErr)
	}

	// The forced rebind is a secondary helper: on signed-driver enforcement it
	// can fail for an unsigned INF, and that is not fatal because pnputil
	// /install may already have rebound the node.
	reboot, rebindErr := updateDriverForDevice(DeviceHardwareID, infPath)

	// Success is decided by a present, ADB-capable node, not command output or
	// merely seeing an arbitrary oem*.inf filename.
	info, inspectErr := d.FindDevice()
	if inspectErr != nil {
		return InstallOutcome{RebootRequired: reboot}, fmt.Errorf("安装后无法检查设备: %w", inspectErr)
	}
	switch ClassifyDevice(info) {
	case DeviceNotPresent:
		return InstallOutcome{RebootRequired: reboot}, errors.New("Windows 未检测到设备的 USB 接口；驱动无法安装到未枚举的设备")
	case DevicePresentDriverMismatch:
		if rebindErr != nil {
			return InstallOutcome{RebootRequired: reboot}, fmt.Errorf("绑定驱动失败: %w", rebindErr)
		}
		if pnputilErr != nil {
			return InstallOutcome{RebootRequired: reboot}, pnputilErr
		}
		return InstallOutcome{RebootRequired: reboot},
			errors.New("驱动修复完成，但设备仍未注册可用的 ADB 接口，请重启设备和电脑后重试")
	case DevicePresentDriverGood:
		return InstallOutcome{RebootRequired: reboot}, nil
	}
	return InstallOutcome{RebootRequired: reboot}, errors.New("无法识别安装后的设备状态")
}

// IsElevated reports whether the current process runs with an admin token.
func IsElevated() bool {
	return windows.GetCurrentProcessToken().IsElevated()
}

// launchElevated starts exePath with the "runas" verb so Windows shows a UAC
// prompt. A return value of 5 means the user declined.
func launchElevated(exePath, args string) error {
	verb, err := syscall.UTF16PtrFromString("runas")
	if err != nil {
		return err
	}
	exe, err := syscall.UTF16PtrFromString(exePath)
	if err != nil {
		return err
	}
	params, err := syscall.UTF16PtrFromString(args)
	if err != nil {
		return err
	}
	dir, err := syscall.UTF16PtrFromString(filepath.Dir(exePath))
	if err != nil {
		return err
	}
	r, _, _ := procShellExecuteW.Call(
		0,
		uintptr(unsafe.Pointer(verb)),
		uintptr(unsafe.Pointer(exe)),
		uintptr(unsafe.Pointer(params)),
		uintptr(unsafe.Pointer(dir)),
		1, // SW_SHOWNORMAL
	)
	if r <= 32 {
		if r == 5 {
			return errors.New("已取消管理员授权")
		}
		return fmt.Errorf("启动提权进程失败（代码 %d）", r)
	}
	return nil
}

// updateDriverForDevice force-rebinds the hardware ID to the given INF through
// the newdev API. Returns whether a reboot was requested.
func updateDriverForDevice(hardwareID, infPath string) (bool, error) {
	hwid, err := syscall.UTF16PtrFromString(hardwareID)
	if err != nil {
		return false, err
	}
	inf, err := syscall.UTF16PtrFromString(infPath)
	if err != nil {
		return false, err
	}
	var reboot int32
	r, _, callErr := procUpdateDriver.Call(
		0,
		uintptr(unsafe.Pointer(hwid)),
		uintptr(unsafe.Pointer(inf)),
		0, // INSTALLFLAG_NONINTERACTIVE off: keep the signing prompt interactive
		uintptr(unsafe.Pointer(&reboot)),
	)
	if r == 0 {
		if callErr != nil {
			return reboot != 0, callErr
		}
		return reboot != 0, errors.New("UpdateDriverForPlugAndPlayDevices 失败")
	}
	return reboot != 0, nil
}

// runPnputil stages the INF in the driver store and installs it on any
// matching device. Exit code is the success signal, not the output text.
func runPnputil(infPath string) error {
	command := exec.Command(
		filepath.Join(os.Getenv("SystemRoot"), "System32", "pnputil.exe"),
		"/add-driver", infPath, "/install",
	)
	command.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = &stderr
	if err := command.Run(); err != nil {
		detail := strings.TrimSpace(stderr.String())
		if detail == "" {
			detail = strings.TrimSpace(stdout.String())
		}
		if detail == "" {
			detail = err.Error()
		}
		return fmt.Errorf("pnputil: %s", detail)
	}
	return nil
}
