package storage

import (
	"context"
	"time"
)

func sourceRevisions(ctx context.Context, db reader) (map[int64]int64, error) {
	rows, err := db.QueryContext(ctx, `SELECT s.id,s.revision FROM sources s JOIN source_refreshes r ON r.source_id=s.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	revisions := make(map[int64]int64)
	for rows.Next() {
		var id, revision int64
		if err := rows.Scan(&id, &revision); err != nil {
			return nil, err
		}
		revisions[id] = revision
	}
	return revisions, rows.Err()
}

func (s *Store) ResolveRefreshes(ctx context.Context, revisions map[int64]int64, applied bool) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	current, err := sourceRevisions(ctx, tx)
	if err != nil {
		return err
	}
	now := time.Now().Unix()
	for id, revision := range revisions {
		if current[id] != revision {
			continue
		}
		if applied {
			if _, err := tx.ExecContext(ctx, "UPDATE sources SET updated=MAX(?,updated+1) WHERE id=?", now, id); err != nil {
				return err
			}
		} else {
			if _, err := tx.ExecContext(ctx, "UPDATE sources SET last_attempt=?,last_error=1 WHERE id=?", now, id); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, "DELETE FROM memberships WHERE source_id=?", id); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, "INSERT INTO memberships SELECT source_id,node_id FROM refresh_memberships WHERE source_id=?", id); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM source_refreshes WHERE source_id=?", id); err != nil {
			return err
		}
	}
	if err := prune(ctx, tx); err != nil {
		return err
	}
	return tx.Commit()
}
