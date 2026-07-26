//go:build windows

package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"syscall"
	"unsafe"

	"github.com/lxn/walk"

	"open-huntkey/internal/assets"
	"open-huntkey/internal/lcd"
	"open-huntkey/internal/settings"
)

const appTitle = "OpenHuntkey · AIO LCD 管理器"

var (
	kernel32          = syscall.NewLazyDLL("kernel32.dll")
	procCreateMutexW  = kernel32.NewProc("CreateMutexW")
	procReleaseMutex  = kernel32.NewProc("ReleaseMutex")
	procCloseHandle   = kernel32.NewProc("CloseHandle")
	singleInstanceKey = `Local\OpenHuntkey-AIO-LCD-Manager-7E324C76`
)

type instanceMutex struct {
	handle syscall.Handle
}

func acquireInstanceMutex() (*instanceMutex, bool, error) {
	name, err := syscall.UTF16PtrFromString(singleInstanceKey)
	if err != nil {
		return nil, false, err
	}
	handle, _, callErr := procCreateMutexW.Call(0, 1, uintptr(unsafe.Pointer(name)))
	if handle == 0 {
		return nil, false, fmt.Errorf("创建单实例锁失败: %w", callErr)
	}
	if errno, ok := callErr.(syscall.Errno); ok && errno == syscall.ERROR_ALREADY_EXISTS {
		_, _, _ = procCloseHandle.Call(handle)
		return nil, false, nil
	}
	return &instanceMutex{handle: syscall.Handle(handle)}, true, nil
}

func (mutex *instanceMutex) Close() {
	if mutex == nil || mutex.handle == 0 {
		return
	}
	_, _, _ = procReleaseMutex.Call(uintptr(mutex.handle))
	_, _, _ = procCloseHandle.Call(uintptr(mutex.handle))
	mutex.handle = 0
}

func configureLogging() {
	cacheDir, err := os.UserCacheDir()
	if err != nil {
		return
	}
	logDir := filepath.Join(cacheDir, "OpenHuntkey", "logs")
	if err := os.MkdirAll(logDir, 0o755); err != nil {
		return
	}
	file, err := os.OpenFile(filepath.Join(logDir, "openhuntkey.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	log.SetOutput(file)
	log.SetFlags(log.Ldate | log.Ltime | log.Lmicroseconds)
}

func main() {
	configureLogging()
	startedByWindows := false
	for _, argument := range os.Args[1:] {
		if argument == "--startup" {
			startedByWindows = true
			break
		}
	}

	mutex, first, err := acquireInstanceMutex()
	if err != nil {
		walk.MsgBox(nil, appTitle, err.Error(), walk.MsgBoxIconError)
		return
	}
	if !first {
		if !startedByWindows {
			walk.MsgBox(nil, appTitle, "OpenHuntkey 已在后台运行。\n请双击任务栏通知区域中的图标打开管理界面。", walk.MsgBoxIconInformation)
		}
		return
	}
	defer mutex.Close()

	runtime, err := assets.Extract()
	if err != nil {
		log.Printf("extract runtime: %v", err)
		walk.MsgBox(nil, appTitle, "无法准备内置运行组件：\n"+err.Error(), walk.MsgBoxIconError)
		return
	}
	config, err := settings.Load()
	if err != nil {
		log.Printf("load settings: %v", err)
		config = settings.Config{}
	}
	manager, err := lcd.NewManager(runtime.ADBPath, config)
	if err != nil {
		log.Printf("create manager: %v", err)
		walk.MsgBox(nil, appTitle, "无法启动显示管理器：\n"+err.Error(), walk.MsgBoxIconError)
		return
	}
	defer manager.Stop()

	application := newApplication(manager, runtime.IconPath, startedByWindows)
	if err := application.run(); err != nil {
		log.Printf("run UI: %v", err)
		walk.MsgBox(nil, appTitle, "界面启动失败：\n"+err.Error(), walk.MsgBoxIconError)
	}
}
