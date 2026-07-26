package lcd

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCapturedDisplayFrames(t *testing.T) {
	tests := []struct {
		name string
		hex  []byte
	}{
		{
			name: "VD_20240702190407534.mp4",
			hex: []byte{
				0xaa, 0xf5, 0x23, 0x00, 0x01, 0x1f, 0x56, 0x44, 0x5f, 0x32,
				0x30, 0x32, 0x34, 0x30, 0x37, 0x30, 0x32, 0x31, 0x39, 0x30,
				0x34, 0x30, 0x37, 0x35, 0x33, 0x34, 0x2e, 0x6d, 0x70, 0x34,
				0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x7c,
			},
		},
		{
			name: "20240318025405975.jpg",
			hex: []byte{
				0xaa, 0xf5, 0x23, 0x00, 0x01, 0x1f, 0x32, 0x30, 0x32, 0x34,
				0x30, 0x33, 0x31, 0x38, 0x30, 0x32, 0x35, 0x34, 0x30, 0x35,
				0x39, 0x37, 0x35, 0x2e, 0x6a, 0x70, 0x67, 0x00, 0x00, 0x00,
				0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0xba,
			},
		},
	}

	for _, test := range tests {
		got, err := displayFrame(test.name)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != string(test.hex) {
			t.Fatalf("%s frame mismatch:\n%x\n%x", test.name, got, test.hex)
		}
	}
}

func TestHeartbeatFrame(t *testing.T) {
	if err := validateHeartbeat(); err != nil {
		t.Fatal(err)
	}
}

func TestDeviceFilenameIsStableAndProtocolSafe(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "一个很长很长的水冷屏幕演示视频文件名.mp4")
	if err := os.WriteFile(path, []byte("video"), 0o644); err != nil {
		t.Fatal(err)
	}

	first, err := DeviceFilename(path, MediaVideo)
	if err != nil {
		t.Fatal(err)
	}
	second, err := DeviceFilename(path, MediaVideo)
	if err != nil {
		t.Fatal(err)
	}
	if first != second {
		t.Fatalf("device filename is not stable: %q != %q", first, second)
	}
	if len([]byte(first)) > filenameSize {
		t.Fatalf("device filename is too long: %q", first)
	}
	if _, err := displayFrame(first); err != nil {
		t.Fatal(err)
	}
}

func TestValidateMediaRejectsWrongKind(t *testing.T) {
	path := filepath.Join(t.TempDir(), "image.png")
	if err := os.WriteFile(path, []byte("not important"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ValidateMedia(path, MediaVideo); err == nil {
		t.Fatal("expected image selected as video to fail")
	}
}
