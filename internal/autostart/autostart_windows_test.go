//go:build windows

package autostart

import "testing"

func TestCommandForExecutable(t *testing.T) {
	got, err := commandForExecutable(`C:\Program Files\OpenHuntkey\OpenHuntkey.exe`)
	if err != nil {
		t.Fatal(err)
	}
	want := `"C:\Program Files\OpenHuntkey\OpenHuntkey.exe" --startup`
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestCommandForExecutableRejectsQuote(t *testing.T) {
	if _, err := commandForExecutable(`C:\bad"path\OpenHuntkey.exe`); err == nil {
		t.Fatal("expected an error for a quoted executable path")
	}
}

func TestCommandsEqualIgnoresCaseAndOuterWhitespace(t *testing.T) {
	actual := `  "C:\Apps\OPENHUNTKEY.EXE" --startup  `
	expected := `"c:\apps\openhuntkey.exe" --startup`
	if !commandsEqual(actual, expected) {
		t.Fatalf("commands should match: %q != %q", actual, expected)
	}
}
