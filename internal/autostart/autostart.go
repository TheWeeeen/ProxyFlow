// Package autostart manages the current user's native application startup entry.
package autostart

import (
	"errors"
	"os"
	"path/filepath"
)

type Manager struct {
	launcher string
	dir      string
	keyPath  string
}

func Current(dataDir string) *Manager {
	exe, _ := os.Executable()
	return &Manager{launcher: filepath.Join(filepath.Dir(exe), "ProxyFlow.exe"), dir: dataDir, keyPath: `Software\Microsoft\Windows\CurrentVersion\Run`}
}

func (m *Manager) validate() error {
	if !filepath.IsAbs(m.launcher) || !filepath.IsAbs(m.dir) {
		return errors.New("для автозапуска нужны абсолютные пути приложения")
	}
	for _, path := range []string{m.launcher, filepath.Join(filepath.Dir(m.launcher), "proxyflow-cli.exe")} {
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() {
			return errors.New("для автозапуска нужна распакованная оконная сборка Windows x64 вместе с proxyflow-cli.exe")
		}
	}
	return nil
}
