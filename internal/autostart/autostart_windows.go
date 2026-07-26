//go:build windows

package autostart

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

const (
	runKeyPath   = `Software\Microsoft\Windows\CurrentVersion\Run`
	runValueName = "OpenHuntkey"

	hkeyCurrentUser = 0x80000001
	keyQueryValue   = 0x0001
	keySetValue     = 0x0002
	regSZ           = 1

	errorFileNotFound = 2
)

var (
	advapi32             = syscall.NewLazyDLL("advapi32.dll")
	procRegCloseKey      = advapi32.NewProc("RegCloseKey")
	procRegCreateKeyExW  = advapi32.NewProc("RegCreateKeyExW")
	procRegDeleteValueW  = advapi32.NewProc("RegDeleteValueW")
	procRegOpenKeyExW    = advapi32.NewProc("RegOpenKeyExW")
	procRegQueryValueExW = advapi32.NewProc("RegQueryValueExW")
	procRegSetValueExW   = advapi32.NewProc("RegSetValueExW")
)

// Enabled reports whether the current executable is registered to start for
// the current Windows user. A stale entry pointing at a moved executable is
// intentionally reported as disabled so enabling it repairs the path.
func Enabled() (bool, error) {
	expected, err := currentCommand()
	if err != nil {
		return false, err
	}
	actual, exists, err := readRunValue()
	if err != nil {
		return false, err
	}
	return exists && commandsEqual(actual, expected), nil
}

// SetEnabled creates or removes the per-user Windows startup entry.
func SetEnabled(enabled bool) error {
	if !enabled {
		return deleteRunValue()
	}
	command, err := currentCommand()
	if err != nil {
		return err
	}
	return writeRunValue(command)
}

func currentCommand() (string, error) {
	executable, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("定位 OpenHuntkey.exe: %w", err)
	}
	executable, err = filepath.Abs(executable)
	if err != nil {
		return "", fmt.Errorf("解析 OpenHuntkey.exe 路径: %w", err)
	}
	return commandForExecutable(executable)
}

func commandForExecutable(executable string) (string, error) {
	executable = filepath.Clean(strings.TrimSpace(executable))
	if executable == "" || executable == "." {
		return "", errors.New("OpenHuntkey.exe 路径为空")
	}
	if strings.ContainsRune(executable, '"') {
		return "", errors.New(`OpenHuntkey.exe 路径不能包含双引号`)
	}
	return `"` + executable + `" --startup`, nil
}

func commandsEqual(actual, expected string) bool {
	return strings.EqualFold(strings.TrimSpace(actual), strings.TrimSpace(expected))
}

func readRunValue() (value string, exists bool, err error) {
	key, exists, err := openRunKey(keyQueryValue, false)
	if err != nil || !exists {
		return "", false, err
	}
	defer closeKey(key)

	name, err := syscall.UTF16PtrFromString(runValueName)
	if err != nil {
		return "", false, err
	}
	var valueType uint32
	var byteCount uint32
	result, _, _ := procRegQueryValueExW.Call(
		key,
		uintptr(unsafe.Pointer(name)),
		0,
		uintptr(unsafe.Pointer(&valueType)),
		0,
		uintptr(unsafe.Pointer(&byteCount)),
	)
	if result == errorFileNotFound {
		return "", false, nil
	}
	if result != 0 {
		return "", false, registryError("读取开机启动项", result)
	}
	if valueType != regSZ {
		return "", false, fmt.Errorf("读取开机启动项: 注册表值类型 %d 不是 REG_SZ", valueType)
	}
	if byteCount == 0 {
		return "", true, nil
	}

	buffer := make([]uint16, (byteCount+1)/2)
	result, _, _ = procRegQueryValueExW.Call(
		key,
		uintptr(unsafe.Pointer(name)),
		0,
		uintptr(unsafe.Pointer(&valueType)),
		uintptr(unsafe.Pointer(&buffer[0])),
		uintptr(unsafe.Pointer(&byteCount)),
	)
	if result != 0 {
		return "", false, registryError("读取开机启动项内容", result)
	}
	return syscall.UTF16ToString(buffer), true, nil
}

func writeRunValue(command string) error {
	key, _, err := openRunKey(keySetValue, true)
	if err != nil {
		return err
	}
	defer closeKey(key)

	name, err := syscall.UTF16PtrFromString(runValueName)
	if err != nil {
		return err
	}
	data, err := syscall.UTF16FromString(command)
	if err != nil {
		return fmt.Errorf("编码开机启动命令: %w", err)
	}
	result, _, _ := procRegSetValueExW.Call(
		key,
		uintptr(unsafe.Pointer(name)),
		0,
		regSZ,
		uintptr(unsafe.Pointer(&data[0])),
		uintptr(len(data)*2),
	)
	if result != 0 {
		return registryError("写入开机启动项", result)
	}
	return nil
}

func deleteRunValue() error {
	key, exists, err := openRunKey(keySetValue, false)
	if err != nil || !exists {
		return err
	}
	defer closeKey(key)

	name, err := syscall.UTF16PtrFromString(runValueName)
	if err != nil {
		return err
	}
	result, _, _ := procRegDeleteValueW.Call(key, uintptr(unsafe.Pointer(name)))
	if result == errorFileNotFound {
		return nil
	}
	if result != 0 {
		return registryError("删除开机启动项", result)
	}
	return nil
}

func openRunKey(access uintptr, create bool) (key uintptr, exists bool, err error) {
	subKey, err := syscall.UTF16PtrFromString(runKeyPath)
	if err != nil {
		return 0, false, err
	}

	if create {
		var disposition uint32
		result, _, _ := procRegCreateKeyExW.Call(
			hkeyCurrentUser,
			uintptr(unsafe.Pointer(subKey)),
			0,
			0,
			0,
			access,
			0,
			uintptr(unsafe.Pointer(&key)),
			uintptr(unsafe.Pointer(&disposition)),
		)
		if result != 0 {
			return 0, false, registryError("打开开机启动注册表", result)
		}
		return key, true, nil
	}

	result, _, _ := procRegOpenKeyExW.Call(
		hkeyCurrentUser,
		uintptr(unsafe.Pointer(subKey)),
		0,
		access,
		uintptr(unsafe.Pointer(&key)),
	)
	if result == errorFileNotFound {
		return 0, false, nil
	}
	if result != 0 {
		return 0, false, registryError("打开开机启动注册表", result)
	}
	return key, true, nil
}

func closeKey(key uintptr) {
	if key != 0 {
		_, _, _ = procRegCloseKey.Call(key)
	}
}

func registryError(operation string, result uintptr) error {
	return fmt.Errorf("%s: %w", operation, syscall.Errno(result))
}
