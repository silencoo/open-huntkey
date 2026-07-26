package settings

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSaveAndLoad(t *testing.T) {
	root := t.TempDir()
	t.Setenv("AppData", root)

	want := Config{
		LastLocalPath: `C:\media\演示.mp4`,
		LastRemote:    "lcd_0123456789abcdef.mp4",
		LastMediaKind: "video",
	}
	if err := Save(want); err != nil {
		t.Fatal(err)
	}
	got, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("got %#v, want %#v", got, want)
	}

	path, err := Path()
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(path) != filepath.Join(root, "OpenHuntkey") {
		t.Fatalf("settings written outside expected directory: %s", path)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
}

func TestLoadMigratesLegacyLiquidViewSettings(t *testing.T) {
	root := t.TempDir()
	t.Setenv("AppData", root)

	oldDir := filepath.Join(root, "LiquidView")
	if err := os.MkdirAll(oldDir, 0o755); err != nil {
		t.Fatal(err)
	}
	oldData := []byte(`{"lastLocalPath":"C:\\media\\old.mp4","lastRemote":"lcd_old.mp4","lastMediaKind":"video"}`)
	if err := os.WriteFile(filepath.Join(oldDir, "config.json"), oldData, 0o644); err != nil {
		t.Fatal(err)
	}

	got, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if got.LastRemote != "lcd_old.mp4" || got.LastMediaKind != "video" {
		t.Fatalf("unexpected migrated config: %#v", got)
	}
	newPath, err := Path()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(newPath); err != nil {
		t.Fatalf("migrated config was not written to OpenHuntkey path: %v", err)
	}
}
