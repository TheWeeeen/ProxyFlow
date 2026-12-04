package main

import "testing"

func TestDesktopAutostartOptions(t *testing.T) {
	t.Setenv("PROXYFLOW_DIR", `C:\environment data`)
	got, err := parseDesktopOptions([]string{"--background", "--dir", `C:\selected data`})
	if err != nil || !got.Background || got.Dir != `C:\selected data` {
		t.Fatal(got, err)
	}
	got, err = parseDesktopOptions(nil)
	if err != nil || got.Background || got.Dir != `C:\environment data` {
		t.Fatal(got, err)
	}
	if _, err := parseDesktopOptions([]string{"unexpected"}); err == nil {
		t.Fatal("accepted unknown argument")
	}
}
