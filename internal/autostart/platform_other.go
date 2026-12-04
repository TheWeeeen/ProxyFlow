//go:build !windows

package autostart

import (
	"errors"
	"proxyflow/internal/domain"
)

func (m *Manager) State() (domain.AutostartState, error) {
	return domain.AutostartState{Supported: false, Reason: "Автозапуск в приложении пока доступен для Windows x64."}, nil
}
func (m *Manager) Set(bool) error {
	return errors.New("автозапуск пока доступен для Windows x64")
}
