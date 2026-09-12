//go:build windows

package main

import (
	"fmt"
	"log"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/lxn/walk"
	"github.com/lxn/walk/declarative"
	"github.com/lxn/win"

	"open-huntkey/internal/autostart"
	"open-huntkey/internal/lcd"
)

var procGetDoubleClickTime = syscall.NewLazyDLL("user32.dll").NewProc("GetDoubleClickTime")

func systemDoubleClickInterval() time.Duration {
	milliseconds, _, _ := procGetDoubleClickTime.Call()
	if milliseconds == 0 {
		return 500 * time.Millisecond
	}
	return time.Duration(milliseconds) * time.Millisecond
}

type application struct {
	manager     *lcd.Manager
	iconPath    string
	startHidden bool

	window            *walk.MainWindow
	tray              *walk.NotifyIcon
	icon              *walk.Icon
	statusLabel       *walk.Label
	messageLabel      *walk.Label
	deviceLabel       *walk.Label
	heartbeatLabel    *walk.Label
	mediaLabel        *walk.TextLabel
	errorLabel        *walk.TextLabel
	imageButton       *walk.PushButton
	videoButton       *walk.PushButton
	reconnectButton   *walk.PushButton
	autostartCheckBox *walk.CheckBox
	driverLabel       *walk.Label
	driverButton      *walk.PushButton
	statusBar         *walk.StatusBarItem

	imageAction *walk.Action
	videoAction *walk.Action
	openAction  *walk.Action

	lastTrayClick     time.Time
	updatingAutostart bool
	exiting           bool
}

func newApplication(manager *lcd.Manager, iconPath string, startHidden bool) *application {
	return &application{manager: manager, iconPath: iconPath, startHidden: startHidden}
}

func (app *application) run() error {
	icon, err := walk.NewIconFromFile(app.iconPath)
	if err != nil {
		return fmt.Errorf("load embedded application icon: %w", err)
	}
	app.icon = icon
	defer icon.Dispose()

	if err := app.createWindow(); err != nil {
		return err
	}
	defer app.window.Dispose()

	if err := app.createTray(); err != nil {
		return err
	}
	defer app.tray.Dispose()

	app.window.Closing().Attach(func(canceled *bool, reason walk.CloseReason) {
		if app.exiting {
			return
		}
		*canceled = true
		app.hideWindow()
	})
	app.manager.Subscribe(func(state lcd.State) {
		app.window.Synchronize(func() {
			app.applyState(state)
		})
	})
	app.manager.Start()

	if err := app.tray.SetVisible(true); err != nil {
		return fmt.Errorf("show tray icon: %w", err)
	}
	if !app.startHidden {
		_ = app.tray.ShowInfo(appTitle, "后台保活已启动。关闭窗口不会退出，双击托盘图标可再次打开。")
		app.window.Show()
	}
	returnCode := app.window.Run()
	app.exiting = true
	// Stop all publishers before the window and tray are disposed below.
	app.manager.Stop()
	if returnCode != 0 {
		return fmt.Errorf("window message loop exited with code %d", returnCode)
	}
	return nil
}

func (app *application) createWindow() error {
	const (
		primaryText = walk.Color(0x00211B18)
		mutedText   = walk.Color(0x00756860)
		accent      = walk.Color(0x00946914)
		danger      = walk.Color(0x003D2AAB)
	)

	startupEnabled, err := autostart.Enabled()
	if err != nil {
		log.Printf("read autostart setting: %v", err)
	}

	app.updatingAutostart = true
	err = declarative.MainWindow{
		// Walk shows declarative windows during Create unless explicitly hidden.
		// run decides whether to show it after the tray is ready.
		Visible:  false,
		AssignTo: &app.window,
		Title:    appTitle,
		Icon:     app.icon,
		Size:     declarative.Size{Width: 680, Height: 520},
		MinSize:  declarative.Size{Width: 620, Height: 470},
		Font:     declarative.Font{Family: "Microsoft YaHei UI", PointSize: 10},
		Layout: declarative.VBox{
			Margins: declarative.Margins{Left: 24, Top: 20, Right: 24, Bottom: 16},
			Spacing: 12,
		},
		OnSizeChanged: func() {
			if app.window != nil && win.IsIconic(app.window.Handle()) {
				app.hideWindow()
			}
		},
		StatusBarItems: []declarative.StatusBarItem{
			{AssignTo: &app.statusBar, Text: "正在启动后台保活…", Width: 560},
		},
		Children: []declarative.Widget{
			declarative.Label{
				Text:      "水冷 LCD 显示管理",
				Font:      declarative.Font{Family: "Microsoft YaHei UI", PointSize: 18, Bold: true},
				TextColor: primaryText,
			},
			declarative.Label{
				Text:      "选择图片或视频后，程序会留在托盘中维持设备连接。",
				TextColor: mutedText,
			},
			declarative.GroupBox{
				Title:  "设备与后台保活",
				Layout: declarative.Grid{Columns: 2, Margins: declarative.Margins{Left: 16, Top: 14, Right: 16, Bottom: 14}, Spacing: 10},
				Children: []declarative.Widget{
					declarative.Label{Text: "当前状态", TextColor: mutedText},
					declarative.Label{
						AssignTo:  &app.statusLabel,
						Text:      "正在启动",
						Font:      declarative.Font{Family: "Microsoft YaHei UI", PointSize: 10, Bold: true},
						TextColor: accent,
					},
					declarative.Label{Text: "状态说明", TextColor: mutedText},
					declarative.Label{AssignTo: &app.messageLabel, Text: "正在准备内置组件…", EllipsisMode: declarative.EllipsisEnd},
					declarative.Label{Text: "显示设备", TextColor: mutedText},
					declarative.Label{AssignTo: &app.deviceLabel, Text: "正在检测…", EllipsisMode: declarative.EllipsisEnd},
					declarative.Label{Text: "最近心跳", TextColor: mutedText},
					declarative.Label{AssignTo: &app.heartbeatLabel, Text: "尚未建立", EllipsisMode: declarative.EllipsisEnd},
					declarative.Label{Text: "ADB 驱动", TextColor: mutedText},
					declarative.Composite{
						Layout: declarative.HBox{MarginsZero: true, Spacing: 8},
						Children: []declarative.Widget{
							declarative.Label{AssignTo: &app.driverLabel, Text: "检测中…", EllipsisMode: declarative.EllipsisEnd},
							declarative.PushButton{
								AssignTo: &app.driverButton,
								Text:     "修复 ADB 驱动",
								Visible:  false,
								OnClicked: func() {
									if err := app.manager.RequestDriverInstall(); err != nil {
										walk.MsgBox(app.window, appTitle, err.Error(), walk.MsgBoxIconWarning)
									}
								},
							},
						},
					},
					declarative.Label{Text: "随系统启动", TextColor: mutedText},
					declarative.CheckBox{
						AssignTo:         &app.autostartCheckBox,
						Text:             "登录 Windows 后自动在托盘运行",
						Checked:          startupEnabled,
						OnCheckedChanged: app.changeAutostart,
						ToolTipText:      "仅为当前 Windows 用户注册，不需要管理员权限",
					},
				},
			},
			declarative.GroupBox{
				Title: "切换显示内容",
				Layout: declarative.VBox{
					Margins: declarative.Margins{Left: 16, Top: 14, Right: 16, Bottom: 14},
					Spacing: 10,
				},
				Children: []declarative.Widget{
					declarative.TextLabel{
						AssignTo:  &app.mediaLabel,
						Text:      "尚未选择媒体。支持 JPG、PNG、GIF、BMP 图片和 MP4 视频。",
						MinSize:   declarative.Size{Width: 560},
						TextColor: primaryText,
					},
					declarative.Composite{
						Layout: declarative.HBox{MarginsZero: true, Spacing: 10},
						Children: []declarative.Widget{
							declarative.PushButton{
								AssignTo:    &app.imageButton,
								Text:        "选择并切换图片…",
								MinSize:     declarative.Size{Width: 190, Height: 38},
								OnClicked:   func() { app.chooseMedia(lcd.MediaImage) },
								ToolTipText: "选择 JPG、PNG、GIF 或 BMP 图片并发送到显示屏",
							},
							declarative.PushButton{
								AssignTo:    &app.videoButton,
								Text:        "选择并切换视频…",
								MinSize:     declarative.Size{Width: 190, Height: 38},
								OnClicked:   func() { app.chooseMedia(lcd.MediaVideo) },
								ToolTipText: "选择 MP4 视频并发送到显示屏",
							},
							declarative.HSpacer{},
						},
					},
					declarative.Label{
						Text:      "较大的视频上传需要一些时间；上传期间现有内容和保活心跳不会中断。",
						TextColor: mutedText,
					},
				},
			},
			declarative.TextLabel{
				AssignTo:  &app.errorLabel,
				Text:      "",
				MinSize:   declarative.Size{Width: 580, Height: 34},
				TextColor: danger,
			},
			declarative.VSpacer{},
			declarative.Composite{
				Layout: declarative.HBox{MarginsZero: true, Spacing: 10},
				Children: []declarative.Widget{
					declarative.PushButton{
						AssignTo:  &app.reconnectButton,
						Text:      "立即重新连接",
						OnClicked: app.manager.Reconnect,
						MinSize:   declarative.Size{Width: 130, Height: 34},
					},
					declarative.HSpacer{},
					declarative.PushButton{
						Text:      "隐藏到托盘",
						OnClicked: app.hideWindow,
						MinSize:   declarative.Size{Width: 120, Height: 34},
					},
				},
			},
		},
	}.Create()
	app.updatingAutostart = false
	return err
}

func (app *application) createTray() error {
	tray, err := walk.NewNotifyIcon(app.window)
	if err != nil {
		return fmt.Errorf("create tray icon: %w", err)
	}
	app.tray = tray
	if err := tray.SetIcon(app.icon); err != nil {
		return err
	}
	if err := tray.SetToolTip("OpenHuntkey · LCD 后台保活"); err != nil {
		return err
	}

	// The vendored Walk patch publishes WM_LBUTTONDBLCLK as a second mouse
	// down event. Timing the two events preserves normal right-click behavior.
	tray.MouseDown().Attach(func(x, y int, button walk.MouseButton) {
		if button != walk.LeftButton {
			return
		}
		now := time.Now()
		if !app.lastTrayClick.IsZero() && now.Sub(app.lastTrayClick) <= systemDoubleClickInterval() {
			app.lastTrayClick = time.Time{}
			app.showWindow()
			return
		}
		app.lastTrayClick = now
	})

	app.openAction = walk.NewAction()
	_ = app.openAction.SetText("打开管理界面")
	app.openAction.Triggered().Attach(app.showWindow)

	app.imageAction = walk.NewAction()
	_ = app.imageAction.SetText("切换图片…")
	app.imageAction.Triggered().Attach(func() {
		app.showWindow()
		app.chooseMedia(lcd.MediaImage)
	})

	app.videoAction = walk.NewAction()
	_ = app.videoAction.SetText("切换视频…")
	app.videoAction.Triggered().Attach(func() {
		app.showWindow()
		app.chooseMedia(lcd.MediaVideo)
	})

	reconnectAction := walk.NewAction()
	_ = reconnectAction.SetText("立即重新连接")
	reconnectAction.Triggered().Attach(app.manager.Reconnect)

	exitAction := walk.NewAction()
	_ = exitAction.SetText("退出 OpenHuntkey")
	exitAction.Triggered().Attach(func() {
		app.exiting = true
		_ = app.tray.SetVisible(false)
		walk.App().Exit(0)
	})

	actions := tray.ContextMenu().Actions()
	for _, action := range []*walk.Action{
		app.openAction,
		walk.NewSeparatorAction(),
		app.imageAction,
		app.videoAction,
		walk.NewSeparatorAction(),
		reconnectAction,
		walk.NewSeparatorAction(),
		exitAction,
	} {
		if err := actions.Add(action); err != nil {
			return err
		}
	}
	return nil
}

func (app *application) chooseMedia(kind lcd.MediaKind) {
	dialog := new(walk.FileDialog)
	if kind == lcd.MediaImage {
		dialog.Title = "选择要显示的图片"
		dialog.Filter = "支持的图片 (*.jpg;*.jpeg;*.png;*.gif;*.bmp)|*.jpg;*.jpeg;*.png;*.gif;*.bmp|所有文件 (*.*)|*.*"
	} else {
		dialog.Title = "选择要播放的视频"
		dialog.Filter = "MP4 视频 (*.mp4)|*.mp4|所有文件 (*.*)|*.*"
	}
	state := app.manager.Snapshot()
	if state.CurrentMedia != "" {
		dialog.FilePath = state.CurrentMedia
	}
	accepted, err := dialog.ShowOpen(app.window)
	if err != nil {
		walk.MsgBox(app.window, appTitle, "无法打开文件选择器：\n"+err.Error(), walk.MsgBoxIconError)
		return
	}
	if !accepted {
		return
	}
	if err := app.manager.SelectMedia(dialog.FilePath, kind); err != nil {
		walk.MsgBox(app.window, appTitle, err.Error(), walk.MsgBoxIconWarning)
	}
}

func (app *application) applyState(state lcd.State) {
	statusText := connectionStatusText(state)
	statusColor := walk.RGB(170, 78, 54)
	switch state.Phase {
	case lcd.PhaseConnecting:
		statusColor = walk.RGB(170, 111, 22)
	case lcd.PhaseActive:
		statusColor = walk.RGB(20, 132, 101)
	case lcd.PhaseError:
		statusColor = walk.RGB(178, 73, 45)
	}
	_ = app.statusLabel.SetText(statusText)
	app.statusLabel.SetTextColor(statusColor)
	_ = app.messageLabel.SetText(state.Message)

	device := "未检测到"
	if state.Serial != "" {
		device = state.Serial
		if state.DeviceModel != "" {
			device += "  ·  " + state.DeviceModel
		}
		if state.ForwardPort > 0 {
			device += fmt.Sprintf("  ·  本地端口 %d", state.ForwardPort)
		}
	}
	_ = app.deviceLabel.SetText(device)

	heartbeat := "尚未建立"
	if !state.LastHeartbeat.IsZero() {
		heartbeat = state.LastHeartbeat.Format("15:04:05") + "  ·  每秒自动保持"
	}
	_ = app.heartbeatLabel.SetText(heartbeat)

	media := "尚未选择媒体。支持 JPG、PNG、GIF、BMP 图片和 MP4 视频。"
	if state.CurrentMedia != "" {
		kind := "图片"
		if state.CurrentKind == lcd.MediaVideo {
			kind = "视频"
		}
		media = fmt.Sprintf("当前%s：%s\n%s", kind, filepath.Base(state.CurrentMedia), state.CurrentMedia)
	}
	_ = app.mediaLabel.SetText(media)

	errorText := ""
	if state.LastError != "" {
		errorText = "提示：" + strings.TrimSpace(state.LastError)
	}
	_ = app.errorLabel.SetText(errorText)

	// ADB driver row: show the button only when an install is offered or
	// running, and keep it disabled while media is uploading.
	driverText := "正常"
	switch {
	case state.DriverInstallBusy:
		driverText = state.DriverInstallStatus
		if driverText == "" {
			driverText = "正在安装…"
		}
		app.driverButton.SetEnabled(false)
		app.driverButton.SetVisible(true)
	case state.DriverNeedsInstall:
		driverText = state.DriverInstallStatus
		if driverText == "" {
			driverText = "缺少 ADB 驱动"
		}
		app.driverButton.SetEnabled(!state.Busy)
		app.driverButton.SetVisible(true)
	default:
		app.driverButton.SetVisible(false)
		if state.DriverInstallStatus != "" {
			driverText = state.DriverInstallStatus
		}
	}
	_ = app.driverLabel.SetText(driverText)

	enabled := !state.Busy
	app.imageButton.SetEnabled(enabled)
	app.videoButton.SetEnabled(enabled)
	app.imageAction.SetEnabled(enabled)
	app.videoAction.SetEnabled(enabled)
	app.reconnectButton.SetEnabled(!state.Busy)
	app.statusBar.SetText(state.Message)
	_ = app.tray.SetToolTip("OpenHuntkey · " + statusText)
}

func connectionStatusText(state lcd.State) string {
	switch state.Phase {
	case lcd.PhaseConnecting:
		return "正在连接"
	case lcd.PhaseActive:
		return "保活正常"
	case lcd.PhaseError:
		switch {
		case strings.Contains(state.DriverInstallStatus, "USB 未枚举") || strings.Contains(state.Message, "Windows 未检测到"):
			return "USB 未检测"
		case state.DriverNeedsInstall:
			return "ADB 驱动异常"
		case strings.Contains(state.Message, "允许 USB 调试"):
			return "等待 USB 授权"
		default:
			return "等待重连"
		}
	default:
		return "未连接"
	}
}

func (app *application) showWindow() {
	app.refreshAutostart()
	app.window.SetVisible(true)
	win.ShowWindow(app.window.Handle(), win.SW_RESTORE)
	_ = app.window.Activate()
}

func (app *application) hideWindow() {
	if app.window != nil {
		app.window.Hide()
	}
}

func (app *application) changeAutostart() {
	if app.updatingAutostart || app.autostartCheckBox == nil {
		return
	}
	enabled := app.autostartCheckBox.Checked()
	if err := autostart.SetEnabled(enabled); err != nil {
		log.Printf("update autostart setting: %v", err)
		app.refreshAutostart()
		walk.MsgBox(
			app.window,
			appTitle,
			"无法更新开机启动设置：\n"+err.Error(),
			walk.MsgBoxIconError,
		)
		return
	}
	message := "已关闭开机自动启动"
	if enabled {
		message = "已开启开机自动启动；下次登录后将直接在托盘运行"
	}
	app.statusBar.SetText(message)
}

func (app *application) refreshAutostart() {
	if app.autostartCheckBox == nil {
		return
	}
	enabled, err := autostart.Enabled()
	if err != nil {
		log.Printf("refresh autostart setting: %v", err)
		return
	}
	app.updatingAutostart = true
	app.autostartCheckBox.SetChecked(enabled)
	app.updatingAutostart = false
}
