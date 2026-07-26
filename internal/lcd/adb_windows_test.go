//go:build windows

package lcd

import "testing"

func TestParseDevices(t *testing.T) {
	rows := parseDevices(
		"List of devices attached\n" +
			"HRBDFUN device product:full_bd10_hangjia model:bd10_hangjia\n" +
			"OTHER\toffline\n",
	)
	if len(rows) != 2 || rows[0].serial != "HRBDFUN" || rows[0].state != "device" || rows[0].model != "bd10_hangjia" || rows[1].state != "offline" {
		t.Fatalf("unexpected rows: %#v", rows)
	}
}

func TestParseForwards(t *testing.T) {
	rows := parseForwards(
		"HRBDFUN tcp:22222 tcp:22222\n" +
			"HRBDFUN tcp:3535 tcp:22222\n" +
			"ignored localabstract:x tcp:1234\n",
	)
	if len(rows) != 2 {
		t.Fatalf("unexpected rows: %#v", rows)
	}
	if rows[0].local != 22222 || rows[0].remote != 22222 {
		t.Fatalf("unexpected first row: %#v", rows[0])
	}
}
