//go:build windows

package lcd

import "testing"

func TestPrivateADBEnvironmentOverridesExistingPort(t *testing.T) {
	environment := privateADBEnvironment([]string{
		"Path=C:\\Windows",
		"ANDROID_ADB_SERVER_PORT=5037",
		"android_adb_server_port=7555",
	})
	if len(environment) != 2 {
		t.Fatalf("unexpected environment: %#v", environment)
	}
	if environment[0] != "Path=C:\\Windows" || environment[1] != "ANDROID_ADB_SERVER_PORT=15037" {
		t.Fatalf("ADB port was not isolated: %#v", environment)
	}
}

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

func TestSelectDevicePrefersHuntkeyAmongOtherADBDevices(t *testing.T) {
	selected, err := selectDevice([]deviceRow{
		{serial: "PHONE", state: "device", model: "phone"},
		{serial: "HRBDFUN", state: "device", model: "bd10_hangjia"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if selected.serial != "HRBDFUN" {
		t.Fatalf("selected wrong device: %#v", selected)
	}
}

func TestSelectDeviceKeepsSingleCompatibleFallback(t *testing.T) {
	selected, err := selectDevice([]deviceRow{{serial: "NEW-HUNTKEY", state: "device", model: "future_model"}})
	if err != nil {
		t.Fatal(err)
	}
	if selected.serial != "NEW-HUNTKEY" {
		t.Fatalf("selected wrong device: %#v", selected)
	}
}

func TestSelectDeviceReportsBlockedDevice(t *testing.T) {
	_, err := selectDevice([]deviceRow{{serial: "HRBDFUN", state: "unauthorized", model: "bd10_hangjia"}})
	if err == nil || err.Error() != "没有已授权的显示设备；当前设备: HRBDFUN (unauthorized)" {
		t.Fatalf("unexpected error: %v", err)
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
