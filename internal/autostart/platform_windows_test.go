package autostart

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

func TestNativeEntryUsesQuotedPathsAndCurrentData(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "app with spaces")
	if err := os.Mkdir(bin, 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"ProxyFlow.exe", "proxyflow-cli.exe"} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("fixture, never executed"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	m := &Manager{launcher: filepath.Join(bin, "ProxyFlow.exe"), dir: filepath.Join(dir, "private data"), keyPath: `Software\ProxyFlow\AutostartTests\` + filepath.Base(dir)}
	defer registry.DeleteKey(registry.CURRENT_USER, m.keyPath)
	state, err := m.State()
	if err != nil || !state.Supported || state.Enabled {
		t.Fatalf("initial: %+v %v", state, err)
	}
	if err := m.Set(true); err != nil {
		t.Fatal(err)
	}
	command, err := m.read()
	if err != nil {
		t.Fatal(err)
	}
	args, err := windows.DecomposeCommandLine(command)
	if err != nil || len(args) != 4 || args[0] != m.launcher || args[3] != m.dir {
		t.Fatalf("command did not preserve paths: %v %v", args, err)
	}
	state, err = m.State()
	if err != nil || !state.Enabled {
		t.Fatalf("enabled: %+v %v", state, err)
	}
	if err := m.Set(true); err != nil {
		t.Fatal(err)
	}
	other := *m
	other.dir = filepath.Join(dir, "other data")
	if state, err := other.State(); err != nil || state.Enabled {
		t.Fatal("claimed another data directory", err)
	}
	if err := other.Set(false); err == nil {
		t.Fatal("removed another data directory's startup")
	}
	if err := m.Set(false); err != nil {
		t.Fatal(err)
	}
	state, err = m.State()
	if err != nil || state.Enabled {
		t.Fatalf("disabled: %+v %v", state, err)
	}
	if err := m.Set(false); err != nil {
		t.Fatal(err)
	}
}

func TestMissingDistributionCannotEnable(t *testing.T) {
	m := &Manager{launcher: filepath.Join(t.TempDir(), "ProxyFlow.exe"), dir: t.TempDir(), keyPath: `Software\ProxyFlow\AutostartTests\missing-` + filepath.Base(t.TempDir())}
	state, err := m.State()
	if err != nil || state.Supported || state.Enabled {
		t.Fatalf("missing distribution: %+v %v", state, err)
	}
	if err := m.Set(true); err == nil {
		t.Fatal("enabled missing distribution")
	}
}
