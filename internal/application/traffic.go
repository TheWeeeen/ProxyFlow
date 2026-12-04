package application

import (
	"context"
	"errors"
	"proxyflow/internal/domain"
)

func (s Service) TrafficPermission() error {
	if s.CheckTrafficPermission == nil {
		return errors.New("включение TUN недоступно в этом режиме")
	}
	return s.CheckTrafficPermission()
}

func (s Service) SaveTraffic(ctx context.Context, config domain.TrafficConfig) error {
	config, err := domain.NormalizeTraffic(config)
	if err != nil {
		return err
	}
	if config.Enabled {
		if err := s.TrafficPermission(); err != nil {
			return err
		}
	}
	return s.Store.SaveTraffic(ctx, config)
}
