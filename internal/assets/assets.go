package assets

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// payload contains the complete private runtime needed by the application.
// The files are embedded in the final executable and never loaded from the
// original Huntkey installation or the system PATH.
//
//go:embed runtime/*
var payload embed.FS

var runtimeFiles = []string{
	"adb.exe",
	"AdbWinApi.dll",
	"AdbWinUsbApi.dll",
	"tray.ico",
	"openhuntkey_adb.inf",
}

// Runtime identifies files extracted from the executable into a versioned,
// per-user cache directory.
type Runtime struct {
	Dir      string
	ADBPath  string
	IconPath string
	INFPath  string
}

// Extract installs the embedded runtime into the current user's local cache.
func Extract() (Runtime, error) {
	cacheDir, err := os.UserCacheDir()
	if err != nil {
		return Runtime{}, fmt.Errorf("locate user cache directory: %w", err)
	}
	return ExtractTo(filepath.Join(cacheDir, "OpenHuntkey"))
}

// ExtractTo is exported for deterministic offline tests.
func ExtractTo(baseDir string) (Runtime, error) {
	version, err := payloadVersion()
	if err != nil {
		return Runtime{}, err
	}

	runtimeDir := filepath.Join(baseDir, "runtime", version)
	if err := os.MkdirAll(runtimeDir, 0o755); err != nil {
		return Runtime{}, fmt.Errorf("create embedded runtime directory: %w", err)
	}

	for _, name := range runtimeFiles {
		data, readErr := fs.ReadFile(payload, "runtime/"+name)
		if readErr != nil {
			return Runtime{}, fmt.Errorf("read embedded %s: %w", name, readErr)
		}
		target := filepath.Join(runtimeDir, name)
		if err := writeIfChanged(target, data); err != nil {
			return Runtime{}, fmt.Errorf("extract embedded %s: %w", name, err)
		}
	}

	return Runtime{
		Dir:      runtimeDir,
		ADBPath:  filepath.Join(runtimeDir, "adb.exe"),
		IconPath: filepath.Join(runtimeDir, "tray.ico"),
		INFPath:  filepath.Join(runtimeDir, "openhuntkey_adb.inf"),
	}, nil
}

func payloadVersion() (string, error) {
	hash := sha256.New()
	for _, name := range runtimeFiles {
		data, err := fs.ReadFile(payload, "runtime/"+name)
		if err != nil {
			return "", fmt.Errorf("hash embedded %s: %w", name, err)
		}
		_, _ = hash.Write([]byte(name))
		_, _ = hash.Write(data)
	}
	return fmt.Sprintf("%x", hash.Sum(nil)[:8]), nil
}

func writeIfChanged(target string, data []byte) error {
	if current, err := os.ReadFile(target); err == nil && bytes.Equal(current, data) {
		return nil
	}

	tmp, err := os.CreateTemp(filepath.Dir(target), filepath.Base(target)+".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}

	// Windows cannot atomically replace an existing file with os.Rename. The
	// versioned directory makes concurrent changes unlikely; remove only the
	// exact stale payload file before completing the replacement.
	if err := os.Remove(target); err != nil && !os.IsNotExist(err) {
		return err
	}
	return os.Rename(tmpName, target)
}
