package storage

import (
	"context"
	"errors"
	"time"
)

func (s *Store) UpdateSubscriptionInterval(ctx context.Context, name string, interval time.Duration) error {
	if interval < time.Minute || interval > 30*24*time.Hour {
		return errors.New("интервал обновления должен быть от минуты до 30 дней")
	}
	return changed(s.db.ExecContext(ctx, "UPDATE sources SET interval_seconds=? WHERE name=? AND url IS NOT NULL AND url<>''", int64(interval/time.Second), name))
}
