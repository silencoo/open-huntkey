package assets

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestExtractToProducesCompleteRuntime(t *testing.T) {
	base := t.TempDir()

	runtime, err := ExtractTo(base)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.ADBPath != filepath.Join(runtime.Dir, "adb.exe") {
		t.Fatalf("unexpected adb path: %s", runtime.ADBPath)
	}

	for _, name := range runtimeFiles {
		got, readErr := os.ReadFile(filepath.Join(runtime.Dir, name))
		if readErr != nil {
			t.Fatalf("read extracted %s: %v", name, readErr)
		}
		want, readErr := payload.ReadFile("runtime/" + name)
		if readErr != nil {
			t.Fatal(readErr)
		}
		if !bytes.Equal(got, want) {
			t.Fatalf("extracted %s differs from embedded payload", name)
		}
	}
}

func TestExtractToRepairsChangedFile(t *testing.T) {
	base := t.TempDir()
	runtime, err := ExtractTo(base)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(runtime.ADBPath, []byte("broken"), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := ExtractTo(base); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(runtime.ADBPath)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(got, []byte("broken")) {
		t.Fatal("changed embedded runtime file was not repaired")
	}
}
