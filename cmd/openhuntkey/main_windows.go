//go:build windows

package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"syscall"
	"time"
	"unsafe"

	"github.com/lxn/walk"

	"open-huntkey/internal/assets"
	"open-huntkey/internal/driver"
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
	if args, ok := parseInstallDriverArgs(os.Args[1:]); ok {
		os.Exit(runInstallDriver(args.infPath, args.token))
	}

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
	manager, err := lcd.NewManager(runtime.ADBPath, runtime.INFPath, config)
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

// installDriverArgs carries the parameters of an elevated driver-install run.
type installDriverArgs struct {
	infPath string
	token   string
}

// parseInstallDriverArgs recognizes the argument pair that the normal process
// passes when it relaunches itself elevated.
func parseInstallDriverArgs(args []string) (installDriverArgs, bool) {
	var parsed installDriverArgs
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--install-adb-driver":
			if i+1 < len(args) {
				i++
				parsed.infPath = args[i]
			}
		case "--driver-token":
			if i+1 < len(args) {
				i++
				parsed.token = args[i]
			}
		}
	}
	return parsed, parsed.infPath != ""
}

// runInstallDriver performs the driver install inside the elevated instance.
// It writes a result marker for the normal process to pick up, then exits.
func runInstallDriver(infPath, token string) int {
	if !driver.IsElevated() {
		log.Printf("install-driver invoked without elevation")
		return 1
	}

	// Re-derive the INF path from the extracted runtime if the passed path is
	// stale (e.g. the runtime directory changed between request and launch).
	if _, err := os.Stat(infPath); err != nil {
		if runtime, err := assets.Extract(); err == nil {
			infPath = runtime.INFPath
		}
	}

	result := driver.InstallResult{
		Token:       token,
		RequestedAt: time.Now(),
		CompletedAt: time.Now(),
	}
	outcome, err := driver.New().Install(infPath)
	if err != nil {
		result.Message = err.Error()
		log.Printf("driver install failed: %v", err)
		_ = driver.WriteResult(result)
		return 1
	}
	result.Success = true
	if outcome.RebootRequired {
		result.Message = "驱动已安装，需要重启电脑后生效"
	}
	log.Printf("driver install succeeded (reboot=%v)", outcome.RebootRequired)
	_ = driver.WriteResult(result)
	return 0
}
