package lcd

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	frameType       = byte(0x01)
	commandDisplay  = byte(0x1F)
	filenameSize    = 32
	displayFrameLen = 39
)

var heartbeatFrame = []byte{
	0xaa, 0xf5, 0x26, 0x00, 0x01, 0x15, 0xcc, 0x01,
	0x58, 0x02, 0x50, 0x00, 0x00, 0x00, 0x00, 0xfb,
	0x01, 0x50, 0x00, 0x43, 0x00, 0xe6, 0xc3, 0x00,
	0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00,
	0x00, 0x00, 0x00, 0x31, 0x00, 0x2a, 0x00, 0xff,
	0x00, 0x00, 0x00, 0x08, 0x07, 0xf3,
}

func checksum8(data []byte) byte {
	var sum byte
	for _, value := range data {
		sum += value
	}
	return sum
}

func frame(command byte, data []byte) []byte {
	payloadLength := 2 + len(data) + 1 // type + command + data + checksum
	packet := make([]byte, 0, 4+payloadLength)
	packet = append(packet, 0xaa, 0xf5, 0, 0, frameType, command)
	binary.LittleEndian.PutUint16(packet[2:4], uint16(payloadLength))
	packet = append(packet, data...)
	packet = append(packet, checksum8(packet))
	return packet
}

func displayFrame(filename string) ([]byte, error) {
	name := []byte(filename)
	if len(name) == 0 {
		return nil, fmt.Errorf("device filename is empty")
	}
	if len(name) > filenameSize {
		return nil, fmt.Errorf("device filename is %d UTF-8 bytes; maximum is %d", len(name), filenameSize)
	}
	padded := make([]byte, filenameSize)
	copy(padded, name)
	packet := frame(commandDisplay, padded)
	if len(packet) != displayFrameLen {
		return nil, fmt.Errorf("internal display frame length is %d, expected %d", len(packet), displayFrameLen)
	}
	return packet, nil
}

// MediaKind is used by the GUI and validates the selected file type.
type MediaKind string

const (
	MediaImage MediaKind = "image"
	MediaVideo MediaKind = "video"
)

var imageExtensions = map[string]bool{
	".jpg": true, ".jpeg": true, ".png": true, ".gif": true, ".bmp": true,
}

var videoExtensions = map[string]bool{
	".mp4": true,
}

func ValidateMedia(path string, kind MediaKind) error {
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("读取媒体文件失败: %w", err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("所选路径不是普通文件")
	}
	extension := strings.ToLower(filepath.Ext(path))
	switch kind {
	case MediaImage:
		if !imageExtensions[extension] {
			return fmt.Errorf("不支持的图片格式 %q，请选择 JPG、PNG、GIF 或 BMP", extension)
		}
	case MediaVideo:
		if !videoExtensions[extension] {
			return fmt.Errorf("不支持的视频格式 %q，请选择 MP4", extension)
		}
	default:
		return fmt.Errorf("未知媒体类型 %q", kind)
	}
	return nil
}

// DeviceFilename returns a stable ASCII filename that always fits the
// protocol's 32-byte field, even when the original path is long or non-ASCII.
func DeviceFilename(path string, kind MediaKind) (string, error) {
	if err := ValidateMedia(path, kind); err != nil {
		return "", err
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	identity := fmt.Sprintf("%s\x00%d\x00%d", filepath.Clean(path), info.Size(), info.ModTime().UnixNano())
	digest := sha256.Sum256([]byte(identity))
	extension := strings.ToLower(filepath.Ext(path))
	name := fmt.Sprintf("lcd_%x%s", digest[:8], extension)
	if len([]byte(name)) > filenameSize {
		return "", fmt.Errorf("generated device filename is too long")
	}
	return name, nil
}

func validateHeartbeat() error {
	if len(heartbeatFrame) != 46 {
		return fmt.Errorf("heartbeat is %d bytes, expected 46", len(heartbeatFrame))
	}
	if heartbeatFrame[0] != 0xaa || heartbeatFrame[1] != 0xf5 {
		return fmt.Errorf("heartbeat header is invalid")
	}
	if checksum8(heartbeatFrame[:len(heartbeatFrame)-1]) != heartbeatFrame[len(heartbeatFrame)-1] {
		return fmt.Errorf("heartbeat checksum is invalid")
	}
	return nil
}
