package autostart

import (
	"errors"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"proxyflow/internal/domain"
)

const valueName = "ProxyFlow"

func (m *Manager) owns(command string) bool {
	args, err := windows.DecomposeCommandLine(command)
	return err == nil && len(args) == 4 && strings.EqualFold(filepath.Base(args[0]), "ProxyFlow.exe") &&
		args[1] == "--background" && args[2] == "--dir" && strings.EqualFold(filepath.Clean(args[3]), filepath.Clean(m.dir))
}

func (m *Manager) read() (string, error) {
	key, err := registry.OpenKey(registry.CURRENT_USER, m.keyPath, registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	defer key.Close()
	command, _, err := key.GetStringValue(valueName)
	if errors.Is(err, registry.ErrNotExist) {
		return "", nil
	}
	return command, err
}

func (m *Manager) State() (domain.AutostartState, error) {
	command, err := m.read()
	if err != nil {
		return domain.AutostartState{}, errors.New("не удалось прочитать автозапуск Windows")
	}
	state := domain.AutostartState{Supported: true, Enabled: command != "" && m.owns(command)}
	if err := m.validate(); err != nil && !state.Enabled {
		state.Supported = false
		state.Reason = err.Error()
	}
	if command != "" && !m.owns(command) {
		state.Reason = "Автозапуск назначен другой копии ProxyFlow. Включение переназначит его этой копии."
	}
	return state, nil
}

func (m *Manager) Set(enabled bool) error {
	if enabled {
		if err := m.validate(); err != nil {
			return err
		}
		key, _, err := registry.CreateKey(registry.CURRENT_USER, m.keyPath, registry.SET_VALUE)
		if err != nil {
			return errors.New("не удалось включить автозапуск Windows")
		}
		defer key.Close()
		if err := key.SetStringValue(valueName, windows.ComposeCommandLine([]string{m.launcher, "--background", "--dir", m.dir})); err != nil {
			return errors.New("не удалось сохранить автозапуск Windows")
		}
		return nil
	}
	command, err := m.read()
	if err != nil {
		return errors.New("не удалось прочитать автозапуск Windows")
	}
	if command == "" {
		return nil
	}
	if !m.owns(command) {
		return errors.New("автозапуск принадлежит другой копии ProxyFlow")
	}
	key, err := registry.OpenKey(registry.CURRENT_USER, m.keyPath, registry.SET_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return nil
	}
	if err != nil {
		return errors.New("не удалось отключить автозапуск Windows")
	}
	defer key.Close()
	if err := key.DeleteValue(valueName); err != nil && !errors.Is(err, registry.ErrNotExist) {
		return errors.New("не удалось отключить автозапуск Windows")
	}
	return nil
}
