//go:build windows

package main

import "testing"

func TestParseInstallDriverArgs(t *testing.T) {
	cases := []struct {
		name    string
		args    []string
		ok      bool
		infPath string
		token   string
	}{
		{name: "no args", args: nil, ok: false},
		{name: "startup only", args: []string{"--startup"}, ok: false},
		{name: "install pair", args: []string{"--install-adb-driver", `C:\tmp\a.inf`, "--driver-token", "abc"}, ok: true, infPath: `C:\tmp\a.inf`, token: "abc"},
		{name: "install with surrounding args", args: []string{"--startup", "--install-adb-driver", `C:\p b\a.inf`, "--driver-token", "tok"}, ok: true, infPath: `C:\p b\a.inf`, token: "tok"},
		{name: "missing value", args: []string{"--install-adb-driver"}, ok: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := parseInstallDriverArgs(tc.args)
			if ok != tc.ok {
				t.Fatalf("ok = %v, want %v", ok, tc.ok)
			}
			if !ok {
				return
			}
			if got.infPath != tc.infPath || got.token != tc.token {
				t.Fatalf("parsed = %+v, want infPath=%q token=%q", got, tc.infPath, tc.token)
			}
		})
	}
}
