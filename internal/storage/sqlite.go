package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"time"

	_ "modernc.org/sqlite"
	"proxyflow/internal/domain"
)

type Store struct{ db *sql.DB }

func Open(ctx context.Context, dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	path := filepath.Join(dir, "inventory.db")
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err = file.Close(); err != nil {
		return nil, err
	}
	uriPath := filepath.ToSlash(path)
	if runtime.GOOS == "windows" && !filepath.IsAbs(path) {
		return nil, errors.New("ожидается абсолютный путь к SQLite")
	}
	if runtime.GOOS == "windows" && len(uriPath) > 1 && uriPath[1] == ':' {
		uriPath = "/" + uriPath
	}
	dsn := url.URL{Scheme: "file", Path: uriPath, RawQuery: "_pragma=busy_timeout%3D5000&_pragma=foreign_keys%3DON&_txlock=immediate"}
	db, err := sql.Open("sqlite", dsn.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	_, err = db.ExecContext(ctx, `
	CREATE TABLE IF NOT EXISTS sources (
		id INTEGER PRIMARY KEY, name TEXT NOT NULL UNIQUE, url TEXT UNIQUE,
		interval_seconds INTEGER NOT NULL DEFAULT 0, updated INTEGER NOT NULL DEFAULT 0
	);
	INSERT OR IGNORE INTO sources (id,name) VALUES (0,'manual');
	CREATE TABLE IF NOT EXISTS nodes (
		id TEXT PRIMARY KEY, name TEXT NOT NULL, protocol TEXT NOT NULL, config BLOB NOT NULL
	);
	CREATE TABLE IF NOT EXISTS memberships (
		source_id INTEGER NOT NULL REFERENCES sources(id) ON DELETE CASCADE,
		node_id TEXT NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
		PRIMARY KEY(source_id,node_id)
	);
	CREATE INDEX IF NOT EXISTS memberships_node ON memberships(node_id);
	CREATE TABLE IF NOT EXISTS node_groups (name TEXT PRIMARY KEY, data BLOB NOT NULL);
	CREATE TABLE IF NOT EXISTS public_catalog (name TEXT PRIMARY KEY, url TEXT NOT NULL UNIQUE, enabled BOOLEAN NOT NULL);
	INSERT OR IGNORE INTO public_catalog VALUES
		('nodes-radar','https://radarhub.top/clash.yaml',1),
		('morpheus-lite','https://raw.githubusercontent.com/morpheusadam/v2ray-config/main/subs/bundles/lite.txt',1),
		('v2rayroot-vless','https://raw.githubusercontent.com/V2RayRoot/V2RayConfig/main/Config/vless.txt',1);
	CREATE TABLE IF NOT EXISTS profiles (
		name TEXT PRIMARY KEY, address TEXT NOT NULL, port INTEGER NOT NULL UNIQUE,
		kind TEXT NOT NULL, node_id TEXT NOT NULL REFERENCES nodes(id), enabled BOOLEAN NOT NULL
	);`)
	if err != nil {
		db.Close()
		return nil, errors.New("не удалось открыть схему SQLite")
	}
	if err := migrate(ctx, db); err != nil {
		db.Close()
		return nil, err
	}
	return &Store{db}, nil
}

func migrate(ctx context.Context, db *sql.DB) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var version int
	if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	if version > 5 {
		return errors.New("неподдерживаемая версия базы данных")
	}
	if version == 0 {
		_, err := tx.ExecContext(ctx, `
		ALTER TABLE profiles RENAME TO legacy_profiles;
		CREATE TABLE profiles (
			name TEXT PRIMARY KEY,address TEXT NOT NULL,port INTEGER NOT NULL UNIQUE,kind TEXT NOT NULL,
			node_id TEXT REFERENCES nodes(id),enabled BOOLEAN NOT NULL,policy BLOB NOT NULL DEFAULT '{}'
		);
		INSERT INTO profiles(name,address,port,kind,node_id,enabled)
			SELECT name,address,port,kind,node_id,enabled FROM legacy_profiles;
		DROP TABLE legacy_profiles;
		ALTER TABLE sources ADD COLUMN public BOOLEAN NOT NULL DEFAULT 0;
		CREATE TABLE observations (
			sequence INTEGER PRIMARY KEY, observed INTEGER NOT NULL,
			node_id TEXT NOT NULL REFERENCES nodes(id) ON DELETE CASCADE, data BLOB NOT NULL
		);
		CREATE INDEX observations_time ON observations(observed);
		CREATE INDEX observations_node ON observations(node_id,observed);
		PRAGMA user_version=1;`)
		if err != nil {
			return err
		}
	}
	if version < 2 {
		if _, err := tx.ExecContext(ctx, "ALTER TABLE profiles ADD COLUMN auth BOOLEAN NOT NULL DEFAULT 0; PRAGMA user_version=2;"); err != nil {
			return err
		}
	}
	if version < 3 {
		_, err := tx.ExecContext(ctx, `
			ALTER TABLE sources ADD COLUMN last_attempt INTEGER NOT NULL DEFAULT 0;
			ALTER TABLE sources ADD COLUMN last_error BOOLEAN NOT NULL DEFAULT 0;
			PRAGMA user_version=3;`)
		if err != nil {
			return err
		}
	}
	if version < 4 {
		_, err := tx.ExecContext(ctx, `
			ALTER TABLE sources ADD COLUMN revision INTEGER NOT NULL DEFAULT 0;
			UPDATE sources SET revision=updated;
			CREATE TABLE source_refreshes (
				source_id INTEGER PRIMARY KEY REFERENCES sources(id) ON DELETE CASCADE
			);
			CREATE TABLE refresh_memberships (
				source_id INTEGER NOT NULL REFERENCES source_refreshes(source_id) ON DELETE CASCADE,
				node_id TEXT NOT NULL REFERENCES nodes(id),
				PRIMARY KEY(source_id,node_id)
			);
			CREATE INDEX refresh_memberships_node ON refresh_memberships(node_id);
			PRAGMA user_version=4;`)
		if err != nil {
			return err
		}
	}
	if version < 5 {
		if _, err := tx.ExecContext(ctx, `CREATE TABLE traffic_config (id INTEGER PRIMARY KEY CHECK(id=1), data BLOB NOT NULL); PRAGMA user_version=5;`); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) Import(ctx context.Context, source domain.Subscription, nodes []domain.Server) (int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	id := source.ID
	if source.Name != "" && id == 0 {
		r, err := tx.ExecContext(ctx, "INSERT INTO sources(name,url,interval_seconds,public) VALUES(?,NULLIF(?,''),?,?)", source.Name, source.URL, int64(source.Interval/time.Second), source.Public)
		if err != nil {
			return 0, errors.New("не удалось добавить подписку: проверьте уникальность имени и URL")
		}
		id, err = r.LastInsertId()
		if err != nil {
			return 0, err
		}
	}
	if id != 0 {
		stmt := `UPDATE sources SET revision=MAX(?,revision+1), last_attempt=0, last_error=0,
			updated=CASE WHEN ? THEN updated ELSE MAX(?,updated+1) END
			WHERE id=? AND revision=? AND COALESCE(url,'')=? AND name=?
			AND NOT EXISTS(SELECT 1 FROM source_refreshes WHERE source_id=sources.id)`
		stage := source.StageRefresh && source.ID != 0
		if err := changed(tx.ExecContext(ctx, stmt, time.Now().UnixNano(), stage, time.Now().Unix(), id, source.Revision, source.URL, source.Name)); err != nil {
			return 0, errors.New("подписка изменилась во время обновления или уже применяется")
		}
		if stage {
			if _, err := tx.ExecContext(ctx, "INSERT INTO source_refreshes(source_id) VALUES(?)", id); err != nil {
				return 0, err
			}
			if _, err := tx.ExecContext(ctx, "INSERT INTO refresh_memberships SELECT source_id,node_id FROM memberships WHERE source_id=?", id); err != nil {
				return 0, err
			}
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM memberships WHERE source_id=?", id); err != nil {
			return 0, err
		}
	}
	for _, node := range nodes {
		if _, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO nodes(id,name,protocol,config) VALUES(?,?,?,?)", node.ID, node.Name, node.Type, []byte(node.Config)); err != nil {
			return 0, err
		}
		if _, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO memberships VALUES(?,?)", id, node.ID); err != nil {
			return 0, err
		}
	}
	if err := prune(ctx, tx); err != nil {
		return 0, err
	}
	return id, tx.Commit()
}

func prune(ctx context.Context, tx *sql.Tx) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM nodes WHERE NOT EXISTS
		(SELECT 1 FROM memberships WHERE node_id=nodes.id) AND NOT EXISTS
		(SELECT 1 FROM profiles WHERE node_id=nodes.id) AND NOT EXISTS
		(SELECT 1 FROM refresh_memberships WHERE node_id=nodes.id)`)
	return err
}

func (s *Store) Snapshot(ctx context.Context) (domain.Inventory, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.Inventory{}, err
	}
	defer tx.Rollback()
	nodes, err := query(ctx, tx, `SELECT id,name,protocol,config,
		COALESCE((SELECT json_group_array(s.name) FROM memberships m JOIN sources s ON s.id=m.source_id WHERE m.node_id=nodes.id AND (s.public=0 OR s.url NOT IN (SELECT url FROM public_catalog WHERE NOT enabled))),'[]'),
		NOT EXISTS(
			SELECT 1 FROM memberships m JOIN sources s ON s.id=m.source_id WHERE m.node_id=nodes.id AND s.public=0)
		FROM nodes WHERE EXISTS(SELECT 1 FROM memberships m JOIN sources s ON s.id=m.source_id
			WHERE m.node_id=nodes.id AND (s.public=0 OR s.url NOT IN (SELECT url FROM public_catalog WHERE NOT enabled)))
			OR (NOT EXISTS(SELECT 1 FROM memberships m WHERE m.node_id=nodes.id)
				AND EXISTS(SELECT 1 FROM profiles p WHERE p.node_id=nodes.id))
		ORDER BY id`, func(rows *sql.Rows, n *domain.Server) error {
		var config []byte
		var sources string
		if err := rows.Scan(&n.ID, &n.Name, &n.Type, &config, &sources, &n.PublicOnly); err != nil {
			return err
		}
		n.Config = config
		return json.Unmarshal([]byte(sources), &n.Sources)
	})
	if err != nil {
		return domain.Inventory{}, err
	}
	profiles, err := query(ctx, tx, "SELECT name,address,port,kind,COALESCE(node_id,''),enabled,policy,auth FROM profiles ORDER BY name", func(rows *sql.Rows, p *domain.Profile) error {
		var policy []byte
		if err := rows.Scan(&p.Name, &p.Address, &p.Port, &p.Type, &p.ServerID, &p.Enabled, &policy, &p.Auth); err != nil {
			return err
		}
		return json.Unmarshal(policy, &p.Policy)
	})
	if err != nil {
		return domain.Inventory{}, err
	}
	groups, err := readGroups(ctx, tx)
	if err != nil {
		return domain.Inventory{}, err
	}
	revisions, err := sourceRevisions(ctx, tx)
	if err != nil {
		return domain.Inventory{}, err
	}
	traffic, err := readTraffic(ctx, tx)
	if err != nil {
		return domain.Inventory{}, err
	}
	return domain.Inventory{Servers: nodes, Profiles: profiles, Groups: groups, SourceRevisions: revisions, Traffic: traffic}, tx.Commit()
}

func (s *Store) Subscriptions(ctx context.Context) ([]domain.Subscription, error) {
	return query(ctx, s.db, `SELECT id,name,COALESCE(url,''),interval_seconds,updated,public,last_attempt,last_error,revision,
		EXISTS(SELECT 1 FROM source_refreshes WHERE source_id=sources.id) FROM sources WHERE id<>0 ORDER BY id`, func(rows *sql.Rows, item *domain.Subscription) error {
		var seconds int64
		err := rows.Scan(&item.ID, &item.Name, &item.URL, &seconds, &item.Updated, &item.Public, &item.LastAttempt, &item.LastError, &item.Revision, &item.Pending)
		item.Interval = time.Duration(seconds) * time.Second
		return err
	})
}

func (s *Store) RecordRefreshFailure(ctx context.Context, source domain.Subscription) error {
	_, err := s.db.ExecContext(ctx, "UPDATE sources SET last_attempt=?,last_error=1 WHERE id=? AND revision=? AND NOT EXISTS(SELECT 1 FROM source_refreshes WHERE source_id=sources.id)", time.Now().Unix(), source.ID, source.Revision)
	return err
}

type reader interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func query[T any](ctx context.Context, db reader, stmt string, scan func(*sql.Rows, *T) error) ([]T, error) {
	rows, err := db.QueryContext(ctx, stmt)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]T, 0)
	for rows.Next() {
		var item T
		if err := scan(rows, &item); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *Store) SaveProfile(ctx context.Context, p domain.Profile, edit bool) error {
	policy, err := json.Marshal(p.Policy)
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, name := range p.Policy.Groups {
		var exists int
		if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM node_groups WHERE name=?", name).Scan(&exists); err != nil {
			return err
		}
		if exists == 0 {
			return errors.New("выбранная группа отсутствует")
		}
	}
	if !edit {
		_, err := tx.ExecContext(ctx, "INSERT INTO profiles(name,address,port,kind,node_id,enabled,policy,auth) VALUES(?,?,?,?,NULLIF(?,''),?,?,?)", p.Name, p.Address, p.Port, p.Type, p.ServerID, p.Enabled, policy, p.Auth)
		if err != nil {
			return err
		}
		return tx.Commit()
	}
	r, err := tx.ExecContext(ctx, "UPDATE profiles SET address=?,port=?,kind=?,node_id=NULLIF(?,''),enabled=?,policy=?,auth=? WHERE name=?", p.Address, p.Port, p.Type, p.ServerID, p.Enabled, policy, p.Auth, p.Name)
	if err := changed(r, err); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) Record(ctx context.Context, sample domain.Observation) error {
	data, err := json.Marshal(sample)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, "INSERT INTO observations(observed,node_id,data) SELECT ?,id,? FROM nodes WHERE id=?", sample.At.Unix(), data, sample.ServerID)
	return err
}

func (s *Store) History(ctx context.Context, since time.Time, limit int) ([]domain.Observation, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT data FROM (SELECT sequence,observed,data FROM observations WHERE observed>=? ORDER BY observed DESC,sequence DESC LIMIT ?) ORDER BY observed,sequence", since.Unix(), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.Observation, 0)
	for rows.Next() {
		var data []byte
		var sample domain.Observation
		if err := rows.Scan(&data); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(data, &sample); err != nil {
			return nil, err
		}
		out = append(out, sample)
	}
	return out, rows.Err()
}

func (s *Store) PruneHistory(ctx context.Context, before time.Time) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM observations WHERE observed<?", before.Unix())
	return err
}

func (s *Store) Remove(ctx context.Context, kind, name string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if kind == "profile" {
		traffic, err := readTraffic(ctx, tx)
		if err != nil {
			return err
		}
		for _, rule := range traffic.Rules {
			if rule.Profile == name {
				return errors.New("профиль используется правилами трафика; сначала измените правила")
			}
		}
	}
	stmt := "DELETE FROM profiles WHERE name=?"
	if kind == "subscription" {
		stmt = "DELETE FROM sources WHERE name=? AND id<>0 AND public=0"
	}
	if kind == "discovery" {
		stmt = "DELETE FROM sources WHERE name=? AND public=1"
	}
	if err = changed(tx.ExecContext(ctx, stmt, name)); err != nil {
		return err
	}
	if err = prune(ctx, tx); err != nil {
		return err
	}
	return tx.Commit()
}

func changed(result sql.Result, err error) error {
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n == 0 {
		return errors.New("запись не найдена")
	}
	return err
}
