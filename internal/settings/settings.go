package settings

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// Config is intentionally small. Media stays on the device; only enough state
// to restore the last selection after an application restart is persisted.
type Config struct {
	LastLocalPath string `json:"lastLocalPath,omitempty"`
	LastRemote    string `json:"lastRemote,omitempty"`
	LastMediaKind string `json:"lastMediaKind,omitempty"`
}

func Path() (string, error) {
	configDir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("locate user config directory: %w", err)
	}
	return filepath.Join(configDir, "OpenHuntkey", "config.json"), nil
}

func legacyPath() (string, error) {
	configDir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("locate user config directory: %w", err)
	}
	return filepath.Join(configDir, "LiquidView", "config.json"), nil
}

func Load() (Config, error) {
	path, err := Path()
	if err != nil {
		return Config{}, err
	}
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		// Migrate the short-lived pre-OpenHuntkey application name without
		// deleting the old file. This is safe to remove after a future release.
		oldPath, pathErr := legacyPath()
		if pathErr != nil {
			return Config{}, pathErr
		}
		data, err = os.ReadFile(oldPath)
		if os.IsNotExist(err) {
			return Config{}, nil
		}
		if err != nil {
			return Config{}, fmt.Errorf("read legacy settings: %w", err)
		}
		var migrated Config
		if err := json.Unmarshal(data, &migrated); err != nil {
			return Config{}, fmt.Errorf("decode legacy settings: %w", err)
		}
		if err := Save(migrated); err != nil {
			return Config{}, fmt.Errorf("migrate legacy settings: %w", err)
		}
		return migrated, nil
	}
	if err != nil {
		return Config{}, fmt.Errorf("read settings: %w", err)
	}
	var config Config
	if err := json.Unmarshal(data, &config); err != nil {
		return Config{}, fmt.Errorf("decode settings: %w", err)
	}
	return config, nil
}

func Save(config Config) error {
	path, err := Path()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create settings directory: %w", err)
	}
	data, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return fmt.Errorf("encode settings: %w", err)
	}

	tmp, err := os.CreateTemp(filepath.Dir(path), "config-*.tmp")
	if err != nil {
		return fmt.Errorf("create settings update: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write settings update: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close settings update: %w", err)
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("replace settings: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("commit settings: %w", err)
	}
	return nil
}
