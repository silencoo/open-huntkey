//go:build windows

package lcd

import (
	"context"
	"fmt"
	"path/filepath"
	"sync"
	"time"

	"open-huntkey/internal/settings"
)

type Phase string

const (
	PhaseDisconnected Phase = "disconnected"
	PhaseConnecting   Phase = "connecting"
	PhaseActive       Phase = "active"
	PhaseError        Phase = "error"
)

type State struct {
	Phase         Phase
	Message       string
	Serial        string
	DeviceModel   string
	ForwardPort   int
	ADBPath       string
	CurrentMedia  string
	CurrentKind   MediaKind
	RemoteName    string
	Busy          bool
	LastHeartbeat time.Time
	LastError     string
}

type Manager struct {
	adb    *ADB
	client displayClient

	stateMu   sync.Mutex
	state     State
	listeners []func(State)

	adbMu sync.Mutex
	opMu  sync.Mutex

	configMu sync.Mutex
	config   settings.Config

	lifecycleMu sync.Mutex
	ctx         context.Context
	cancel      context.CancelFunc
	wake        chan struct{}
	wg          sync.WaitGroup
}

func NewManager(adbPath string, config settings.Config) (*Manager, error) {
	if err := validateHeartbeat(); err != nil {
		return nil, err
	}
	manager := &Manager{
		adb:    NewADB(adbPath),
		config: config,
		wake:   make(chan struct{}, 1),
		state: State{
			Phase:        PhaseDisconnected,
			Message:      "正在等待后台连接显示设备",
			ADBPath:      adbPath,
			CurrentMedia: config.LastLocalPath,
			CurrentKind:  MediaKind(config.LastMediaKind),
			RemoteName:   config.LastRemote,
		},
	}
	return manager, nil
}

func (manager *Manager) Subscribe(listener func(State)) {
	manager.stateMu.Lock()
	manager.listeners = append(manager.listeners, listener)
	state := manager.state
	manager.stateMu.Unlock()
	listener(state)
}

func (manager *Manager) publish(change func(*State)) {
	manager.stateMu.Lock()
	change(&manager.state)
	state := manager.state
	listeners := append([]func(State){}, manager.listeners...)
	manager.stateMu.Unlock()
	for _, listener := range listeners {
		listener(state)
	}
}

func (manager *Manager) Snapshot() State {
	manager.stateMu.Lock()
	defer manager.stateMu.Unlock()
	return manager.state
}

func (manager *Manager) Start() {
	manager.lifecycleMu.Lock()
	defer manager.lifecycleMu.Unlock()
	if manager.cancel != nil {
		return
	}
	manager.ctx, manager.cancel = context.WithCancel(context.Background())
	manager.wg.Add(1)
	go manager.keepAliveLoop()
}

func (manager *Manager) Stop() {
	manager.lifecycleMu.Lock()
	cancel := manager.cancel
	manager.cancel = nil
	manager.lifecycleMu.Unlock()
	if cancel == nil {
		return
	}

	cancel()
	manager.wg.Wait()
	manager.opMu.Lock()
	manager.client.Close()
	manager.opMu.Unlock()
}

func (manager *Manager) keepAliveLoop() {
	defer manager.wg.Done()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()

	var nextRetry time.Time
	run := true
	for {
		if run && (nextRetry.IsZero() || !time.Now().Before(nextRetry)) {
			if err := manager.maintainSession(); err != nil {
				nextRetry = time.Now().Add(5 * time.Second)
			} else {
				nextRetry = time.Time{}
			}
		}
		run = false

		select {
		case <-manager.ctx.Done():
			return
		case <-manager.wake:
			nextRetry = time.Time{}
			run = true
		case <-ticker.C:
			run = true
		}
	}
}

func (manager *Manager) maintainSession() error {
	manager.opMu.Lock()
	defer manager.opMu.Unlock()

	if !manager.client.Connected() {
		manager.publish(func(state *State) {
			state.Phase = PhaseConnecting
			state.Message = "正在连接显示设备…"
			state.LastError = ""
		})
		port, err := manager.ensureADB(manager.ctx)
		if err != nil {
			return manager.sessionError(err)
		}
		if err := manager.client.Connect(port); err != nil {
			return manager.sessionError(err)
		}

		state := manager.Snapshot()
		if state.RemoteName != "" {
			if err := manager.client.Select(state.RemoteName); err != nil {
				return manager.sessionError(fmt.Errorf("恢复上次显示内容失败: %w", err))
			}
		}
	}

	if err := manager.client.Heartbeat(); err != nil {
		return manager.sessionError(fmt.Errorf("保活心跳失败: %w", err))
	}
	manager.publish(func(state *State) {
		state.Phase = PhaseActive
		state.Message = "后台保活正常"
		state.LastHeartbeat = time.Now()
		state.LastError = ""
	})
	return nil
}

func (manager *Manager) sessionError(err error) error {
	manager.client.Close()
	manager.publish(func(state *State) {
		state.Phase = PhaseError
		state.Message = "连接中断，将在后台自动重试"
		state.LastError = err.Error()
	})
	return err
}

func (manager *Manager) ensureADB(ctx context.Context) (int, error) {
	manager.adbMu.Lock()
	defer manager.adbMu.Unlock()

	probeCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	serial, err := manager.adb.EnsureDevice(probeCtx)
	if err != nil {
		return 0, err
	}
	port, err := manager.adb.EnsureForward(probeCtx)
	if err != nil {
		return 0, err
	}
	manager.publish(func(state *State) {
		state.Serial = serial
		state.DeviceModel = manager.adb.Model()
		state.ForwardPort = port
	})
	return port, nil
}

// SelectMedia validates, uploads and switches an image or video without
// blocking the GUI or pausing heartbeats during the potentially long upload.
func (manager *Manager) SelectMedia(path string, kind MediaKind) error {
	manager.stateMu.Lock()
	if manager.state.Busy {
		manager.stateMu.Unlock()
		return fmt.Errorf("已有媒体正在上传，请稍候")
	}
	manager.state.Busy = true
	manager.state.Message = "正在检查媒体文件…"
	manager.state.LastError = ""
	state := manager.state
	listeners := append([]func(State){}, manager.listeners...)
	manager.stateMu.Unlock()
	for _, listener := range listeners {
		listener(state)
	}

	manager.lifecycleMu.Lock()
	ctx := manager.ctx
	manager.lifecycleMu.Unlock()
	if ctx == nil {
		manager.finishSelection(fmt.Errorf("后台管理器尚未启动"))
		return fmt.Errorf("后台管理器尚未启动")
	}

	manager.wg.Add(1)
	go func() {
		defer manager.wg.Done()
		remoteName, err := DeviceFilename(path, kind)
		if err != nil {
			manager.finishSelection(err)
			return
		}

		manager.publish(func(state *State) {
			state.Message = "正在准备设备连接…"
		})
		port, err := manager.ensureADB(ctx)
		if err != nil {
			manager.finishSelection(err)
			return
		}

		manager.publish(func(state *State) {
			state.Message = "正在上传 " + filepath.Base(path) + "…"
		})
		manager.adbMu.Lock()
		pushCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
		err = manager.adb.PushMedia(pushCtx, path, remoteName)
		cancel()
		manager.adbMu.Unlock()
		if err != nil {
			manager.finishSelection(err)
			return
		}

		manager.publish(func(state *State) {
			state.Message = "正在切换显示内容…"
		})
		manager.opMu.Lock()
		if err = manager.client.Connect(port); err == nil {
			err = manager.client.Select(remoteName)
		}
		manager.opMu.Unlock()
		if err != nil {
			manager.finishSelection(err)
			manager.signalReconnect()
			return
		}

		manager.configMu.Lock()
		manager.config.LastLocalPath = path
		manager.config.LastRemote = remoteName
		manager.config.LastMediaKind = string(kind)
		saveErr := settings.Save(manager.config)
		manager.configMu.Unlock()

		manager.publish(func(state *State) {
			state.Phase = PhaseActive
			state.Message = "已切换显示内容，后台保活正常"
			state.CurrentMedia = path
			state.CurrentKind = kind
			state.RemoteName = remoteName
			state.Busy = false
			state.LastError = ""
			if saveErr != nil {
				state.LastError = "显示已切换，但保存偏好失败: " + saveErr.Error()
			}
		})
		manager.signalReconnect()
	}()
	return nil
}

func (manager *Manager) finishSelection(err error) {
	manager.publish(func(state *State) {
		state.Busy = false
		state.Message = "切换失败，后台保活仍会继续重试"
		state.LastError = err.Error()
	})
}

func (manager *Manager) Reconnect() {
	manager.opMu.Lock()
	manager.client.Close()
	manager.opMu.Unlock()
	manager.publish(func(state *State) {
		state.Phase = PhaseConnecting
		state.Message = "正在重新连接…"
		state.LastError = ""
	})
	manager.signalReconnect()
}

func (manager *Manager) signalReconnect() {
	select {
	case manager.wake <- struct{}{}:
	default:
	}
}
