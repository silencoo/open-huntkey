//go:build windows

package lcd

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	deviceServicePort = 22222
	// HangJia moves off the standard 5037 port to 5555. OpenHuntkey uses a
	// separate port as well so it cannot be blocked by MuMu, Android Studio, or
	// a stale HangJia ADB server.
	adbServerPort       = "15037"
	huntkeySerial       = "HRBDFUN"
	huntkeyModel        = "bd10_hangjia"
	huntkeyWakeupAction = "mmi.turn.on.screen"
)

type commandResult struct {
	stdout string
	stderr string
}

type ADB struct {
	path   string
	serial string
	model  string
}

func NewADB(path string) *ADB {
	return &ADB{path: path}
}

func (adb *ADB) Path() string {
	return adb.path
}

func (adb *ADB) Serial() string {
	return adb.serial
}

func (adb *ADB) Model() string {
	return adb.model
}

func (adb *ADB) raw(ctx context.Context, args ...string) (commandResult, error) {
	command := exec.CommandContext(ctx, adb.path, args...)
	command.Dir = filepath.Dir(adb.path)
	command.Env = privateADBEnvironment(os.Environ())
	command.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = &stderr
	err := command.Run()
	result := commandResult{
		stdout: strings.TrimSpace(stdout.String()),
		stderr: strings.TrimSpace(stderr.String()),
	}
	if ctx.Err() != nil {
		return result, fmt.Errorf("ADB 操作超时或已取消: %w", ctx.Err())
	}
	if err != nil {
		detail := result.stderr
		if detail == "" {
			detail = result.stdout
		}
		if detail == "" {
			detail = err.Error()
		}
		return result, fmt.Errorf("ADB 命令失败: %s", detail)
	}
	return result, nil
}

func privateADBEnvironment(base []string) []string {
	const key = "ANDROID_ADB_SERVER_PORT"
	environment := make([]string, 0, len(base)+1)
	for _, entry := range base {
		name, _, _ := strings.Cut(entry, "=")
		if strings.EqualFold(name, key) {
			continue
		}
		environment = append(environment, entry)
	}
	return append(environment, key+"="+adbServerPort)
}

func (adb *ADB) run(ctx context.Context, args ...string) (commandResult, error) {
	if adb.serial == "" {
		return commandResult{}, errors.New("尚未选择 ADB 设备")
	}
	withSerial := append([]string{"-s", adb.serial}, args...)
	return adb.raw(ctx, withSerial...)
}

type deviceRow struct {
	serial string
	state  string
	model  string
}

func parseDevices(output string) []deviceRow {
	var rows []deviceRow
	for _, line := range strings.Split(output, "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) < 2 || strings.HasPrefix(line, "List of devices") {
			continue
		}
		row := deviceRow{serial: fields[0], state: fields[1]}
		for _, field := range fields[2:] {
			if strings.HasPrefix(field, "model:") {
				row.model = strings.TrimPrefix(field, "model:")
				break
			}
		}
		rows = append(rows, row)
	}
	return rows
}

func isHuntkeyDevice(row deviceRow) bool {
	return strings.EqualFold(row.serial, huntkeySerial) || strings.EqualFold(row.model, huntkeyModel)
}

func selectDevice(rows []deviceRow) (deviceRow, error) {
	var active []deviceRow
	var huntkey []deviceRow
	var blocked []string
	for _, row := range rows {
		if row.state != "device" {
			blocked = append(blocked, fmt.Sprintf("%s (%s)", row.serial, row.state))
			continue
		}
		active = append(active, row)
		if isHuntkeyDevice(row) {
			huntkey = append(huntkey, row)
		}
	}

	// The vendor program explicitly looks for HRBDFUN. Prefer that device when
	// a phone or emulator is also connected, while retaining the existing
	// single-device fallback for compatible Huntkey firmware variants.
	if len(huntkey) == 1 {
		return huntkey[0], nil
	}
	if len(huntkey) > 1 {
		serials := make([]string, 0, len(huntkey))
		for _, row := range huntkey {
			serials = append(serials, row.serial)
		}
		return deviceRow{}, fmt.Errorf("检测到多个航嘉显示设备，暂时无法自动选择: %s", strings.Join(serials, "、"))
	}

	switch len(active) {
	case 0:
		if len(blocked) > 0 {
			return deviceRow{}, fmt.Errorf("没有已授权的显示设备；当前设备: %s", strings.Join(blocked, "、"))
		}
		return deviceRow{}, errors.New("未检测到显示设备，请检查 USB 连接和设备供电")
	case 1:
		return active[0], nil
	default:
		serials := make([]string, 0, len(active))
		for _, row := range active {
			serials = append(serials, row.serial)
		}
		return deviceRow{}, fmt.Errorf("检测到多个 ADB 设备，暂时无法自动选择: %s", strings.Join(serials, "、"))
	}
}

func (adb *ADB) EnsureDevice(ctx context.Context) (string, error) {
	// HangJia keeps an ADB server alive with `nodaemon server`. `start-server`
	// provides the same transport initialization without leaving a child
	// console process owned by the GUI.
	if _, err := adb.raw(ctx, "start-server"); err != nil {
		return "", fmt.Errorf("无法启动 ADB 服务: %w", err)
	}
	result, err := adb.raw(ctx, "devices", "-l")
	if err != nil {
		return "", err
	}
	selected, err := selectDevice(parseDevices(result.stdout))
	if err != nil {
		return "", err
	}
	adb.serial = selected.serial
	adb.model = selected.model
	return selected.serial, nil
}

// WakeScreen mirrors the vendor program's device-specific startup broadcast.
// Some firmware leaves the Android side alive while its display service is
// asleep, so an otherwise valid ADB forward is not enough to restore control.
func (adb *ADB) WakeScreen(ctx context.Context) error {
	if _, err := adb.run(ctx, "shell", "am", "broadcast", "-a", huntkeyWakeupAction); err != nil {
		return fmt.Errorf("唤醒显示设备失败: %w", err)
	}
	return nil
}

type forwardRow struct {
	serial string
	local  int
	remote int
}

func parseForwards(output string) []forwardRow {
	var rows []forwardRow
	for _, line := range strings.Split(output, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 3 || !strings.HasPrefix(fields[1], "tcp:") || !strings.HasPrefix(fields[2], "tcp:") {
			continue
		}
		local, localErr := strconv.Atoi(strings.TrimPrefix(fields[1], "tcp:"))
		remote, remoteErr := strconv.Atoi(strings.TrimPrefix(fields[2], "tcp:"))
		if localErr == nil && remoteErr == nil {
			rows = append(rows, forwardRow{serial: fields[0], local: local, remote: remote})
		}
	}
	return rows
}

func (adb *ADB) forwardRows(ctx context.Context) ([]forwardRow, error) {
	result, err := adb.run(ctx, "forward", "--list")
	if err != nil {
		return nil, err
	}
	return parseForwards(result.stdout), nil
}

func (adb *ADB) existingForward(ctx context.Context) (int, bool, error) {
	rows, err := adb.forwardRows(ctx)
	if err != nil {
		return 0, false, err
	}
	var ports []int
	for _, row := range rows {
		if row.serial == adb.serial && row.remote == deviceServicePort {
			ports = append(ports, row.local)
		}
	}
	if len(ports) == 0 {
		return 0, false, nil
	}
	sort.Slice(ports, func(i, j int) bool {
		// 3535 is commonly owned by the original HangJia program. Prefer a
		// manager-created or neutral forward when one is available.
		if ports[i] == 3535 {
			return false
		}
		if ports[j] == 3535 {
			return true
		}
		return ports[i] < ports[j]
	})
	return ports[0], true, nil
}

func (adb *ADB) EnsureForward(ctx context.Context) (int, error) {
	if port, ok, err := adb.existingForward(ctx); err != nil {
		return 0, err
	} else if ok {
		return port, nil
	}

	// Let adb select a free local port. This avoids colliding with the original
	// vendor application or another service.
	result, dynamicErr := adb.run(ctx, "forward", "tcp:0", fmt.Sprintf("tcp:%d", deviceServicePort))
	if dynamicErr == nil {
		if port, err := strconv.Atoi(strings.TrimSpace(result.stdout)); err == nil && port > 0 {
			return port, nil
		}
		if port, ok, err := adb.existingForward(ctx); err == nil && ok {
			return port, nil
		}
	}

	var lastErr error = dynamicErr
	for _, port := range []int{22222, 22223, 22224, 22225, 3535} {
		_, err := adb.run(ctx, "forward", fmt.Sprintf("tcp:%d", port), fmt.Sprintf("tcp:%d", deviceServicePort))
		if err == nil {
			return port, nil
		}
		lastErr = err
	}
	return 0, fmt.Errorf("无法建立显示服务转发: %w", lastErr)
}

func (adb *ADB) PushMedia(ctx context.Context, localPath, remoteName string) error {
	if _, err := displayFrame(remoteName); err != nil {
		return err
	}
	remotePath := "/sdcard/" + remoteName
	if _, err := adb.run(ctx, "push", localPath, remotePath); err != nil {
		return fmt.Errorf("上传媒体失败: %w", err)
	}

	// The display protocol selects by filename directly. Media scanning is a
	// best-effort compatibility step for firmware versions that consult the
	// Android media index.
	scanCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	_, _ = adb.run(
		scanCtx,
		"shell",
		"am",
		"broadcast",
		"-a",
		"android.intent.action.MEDIA_SCANNER_SCAN_FILE",
		"-d",
		"file://"+remotePath,
	)
	return nil
}
