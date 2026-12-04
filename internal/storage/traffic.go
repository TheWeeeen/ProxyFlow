package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"proxyflow/internal/domain"
)

func readTraffic(ctx context.Context, db interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}) (domain.TrafficConfig, error) {
	config := domain.TrafficConfig{Rules: []domain.TrafficRule{}}
	var data []byte
	err := db.QueryRowContext(ctx, "SELECT data FROM traffic_config WHERE id=1").Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return config, nil
	}
	if err != nil {
		return config, err
	}
	if err := json.Unmarshal(data, &config); err != nil {
		return config, errors.New("повреждены настройки трафика")
	}
	return config, nil
}

func (s *Store) SaveTraffic(ctx context.Context, config domain.TrafficConfig) error {
	config, err := domain.NormalizeTraffic(config)
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, rule := range config.Rules {
		var count int
		if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM profiles WHERE name=?", rule.Profile).Scan(&count); err != nil {
			return err
		}
		if count == 0 {
			return errors.New("прокси-профиль правила отсутствует")
		}
	}
	data, err := json.Marshal(config)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO traffic_config(id,data) VALUES(1,?) ON CONFLICT(id) DO UPDATE SET data=excluded.data", data); err != nil {
		return err
	}
	return tx.Commit()
}
