//go:build windows

package main

import (
	"runtime"
	"testing"

	"github.com/lxn/walk"
	"github.com/lxn/win"

	"open-huntkey/internal/lcd"
)

func TestWindowVisibilityLifecycle(t *testing.T) {
	// Walk windows and their message loop must stay on the same OS thread.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	icon, err := walk.NewIconFromFile("../../internal/assets/runtime/tray.ico")
	if err != nil {
		t.Fatal(err)
	}
	defer icon.Dispose()

	app := newApplication(&lcd.Manager{}, "", true)
	app.icon = icon
	if err := app.createWindow(); err != nil {
		t.Fatal(err)
	}
	defer app.window.Dispose()
	if app.window.Visible() {
		t.Fatal("creating the window must not show it before startup visibility is decided")
	}

	checked := false
	app.window.Synchronize(func() {
		defer app.window.Dispose()
		checked = true
		if app.window.Visible() {
			t.Error("starting the message loop must keep the startup window hidden")
		}

		app.showWindow()
		if !app.window.Visible() || win.IsIconic(app.window.Handle()) {
			t.Error("opening from the tray must show a restored window")
		}
		app.hideWindow()
		if app.window.Visible() {
			t.Error("hiding to the tray must hide the window")
		}

		app.showWindow()
		win.ShowWindow(app.window.Handle(), win.SW_MINIMIZE)
		if app.window.Visible() {
			t.Error("minimizing must hide the window to the tray")
		}
		app.showWindow()
		if !app.window.Visible() || win.IsIconic(app.window.Handle()) {
			t.Error("opening after minimizing must restore the window")
		}
	})
	if code := app.window.Run(); code != 0 {
		t.Fatalf("message loop exited with code %d", code)
	}
	if !checked {
		t.Fatal("message loop exited without checking visibility")
	}
}
