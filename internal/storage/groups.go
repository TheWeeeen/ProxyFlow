package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"proxyflow/internal/domain"
)

func readGroups(ctx context.Context, db reader) ([]domain.Group, error) {
	return query(ctx, db, "SELECT data FROM node_groups ORDER BY name", func(rows *sql.Rows, item *domain.Group) error {
		var data []byte
		if err := rows.Scan(&data); err != nil {
			return err
		}
		return json.Unmarshal(data, item)
	})
}

func (s *Store) SaveGroup(ctx context.Context, g domain.Group) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	groups, err := readGroups(ctx, tx)
	if err != nil {
		return err
	}
	parents := make(map[string]string, len(groups))
	for _, group := range groups {
		parents[group.Name] = group.Parent
	}
	for parent := g.Parent; parent != ""; parent = parents[parent] {
		if parent == g.Name {
			return errors.New("нельзя включить группу в саму себя")
		}
		if _, found := parents[parent]; !found {
			return errors.New("родительская группа отсутствует")
		}
	}
	data, err := json.Marshal(g)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO node_groups(name,data) VALUES(?,?) ON CONFLICT(name) DO UPDATE SET data=excluded.data", g.Name, data); err != nil {
		return errors.New("не удалось сохранить группу")
	}
	return tx.Commit()
}

func (s *Store) RemoveGroup(ctx context.Context, name string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var n int
	err = tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM node_groups WHERE json_extract(data,'$.parent')=?", name).Scan(&n)
	if err != nil {
		return err
	}
	if n > 0 {
		return errors.New("сначала переместите подгруппы")
	}
	err = tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM profiles, json_each(json_extract(profiles.policy,'$.groups')) AS g WHERE g.value=?", name).Scan(&n)
	if err != nil {
		return err
	}
	if n > 0 {
		return errors.New("группа используется прокси-профилем: сначала измените его группы")
	}
	if err := changed(tx.ExecContext(ctx, "DELETE FROM node_groups WHERE name=?", name)); err != nil {
		return errors.New("группа отсутствует")
	}
	return tx.Commit()
}

func (s *Store) Catalog(ctx context.Context) ([]domain.CatalogEntry, error) {
	return query(ctx, s.db, "SELECT name,url,enabled FROM public_catalog ORDER BY name", func(rows *sql.Rows, item *domain.CatalogEntry) error {
		return rows.Scan(&item.Name, &item.URL, &item.Enabled)
	})
}

func (s *Store) SaveCatalog(ctx context.Context, entry domain.CatalogEntry) error {
	result, err := s.db.ExecContext(ctx, "INSERT INTO public_catalog(name,url,enabled) VALUES(?,?,?) ON CONFLICT(name) DO UPDATE SET enabled=excluded.enabled WHERE url=excluded.url", entry.Name, entry.URL, entry.Enabled)
	if changed(result, err) != nil {
		return errors.New("проверьте уникальность имени и URL каталога")
	}
	return nil
}
