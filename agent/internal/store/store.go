package store

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"

	"github.com/FrontEnd07/pos-local-agent/agent/internal/domain"
)

var ErrPayloadConflict = errors.New("idempotency key has different payload")

type Store struct{ db *sql.DB }

func Open(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=synchronous(FULL)&_pragma=foreign_keys(ON)")
	if err != nil {
		return nil, err
	}
	s := &Store{db: db}
	db.SetMaxOpenConns(1)
	if _, err = db.Exec(`CREATE TABLE IF NOT EXISTS operation_queue (
 sequence INTEGER PRIMARY KEY AUTOINCREMENT, event_uuid TEXT UNIQUE NOT NULL,
 shift_uuid TEXT NOT NULL, kind TEXT NOT NULL, payload BLOB NOT NULL,
 state TEXT NOT NULL DEFAULT 'pending', last_error TEXT NOT NULL DEFAULT ''
);`); err != nil {
		db.Close()
		return nil, err
	}
	_, err = db.Exec(`CREATE TABLE IF NOT EXISTS device_shifts (
 uuid TEXT PRIMARY KEY, state TEXT NOT NULL CHECK(state IN ('open','closed'))
); CREATE UNIQUE INDEX IF NOT EXISTS device_shift_one_open ON device_shifts(state) WHERE state='open';
CREATE TABLE IF NOT EXISTS shift_events (
 sequence INTEGER PRIMARY KEY AUTOINCREMENT,
 event_uuid TEXT NOT NULL UNIQUE,
 shift_uuid TEXT NOT NULL REFERENCES device_shifts(uuid),
 kind TEXT NOT NULL CHECK(kind IN ('open','close')),
 payload BLOB NOT NULL,
 state TEXT NOT NULL DEFAULT 'pending' CHECK(state IN ('pending','synced'))
);`)
	if err != nil {
		db.Close()
		return nil, err
	}
	_, err = db.Exec(`CREATE TABLE IF NOT EXISTS outbox_orders (
 idempotency_key TEXT PRIMARY KEY,
 payload BLOB NOT NULL,
 state TEXT NOT NULL CHECK(state IN ('pending','syncing','synced')),
 attempts INTEGER NOT NULL DEFAULT 0,
 last_error TEXT NOT NULL DEFAULT '',
 created_at TEXT NOT NULL,
 updated_at TEXT NOT NULL,
 synced_at TEXT
); CREATE INDEX IF NOT EXISTS outbox_orders_pending ON outbox_orders(state, created_at);`)
	if err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) Recover(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `UPDATE outbox_orders SET state='pending', updated_at=? WHERE state='syncing'`, now())
	return err
}

func (s *Store) Enqueue(ctx context.Context, key string, payload []byte) (bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var existing []byte
	var state string
	err = tx.QueryRowContext(ctx, `SELECT payload,state FROM outbox_orders WHERE idempotency_key=?`, key).Scan(&existing, &state)
	if err == nil {
		// Once the original receipt has reached Odoo, a retry with the same UUID
		// is already satisfied. Odoo may have changed transient fields locally
		// after validation, but the synced receipt must remain immutable here.
		if state != "synced" && string(existing) != string(payload) {
			return false, ErrPayloadConflict
		}
		return false, tx.Commit()
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}
	t := now()
	_, err = tx.ExecContext(ctx, `INSERT INTO outbox_orders(idempotency_key,payload,state,created_at,updated_at) VALUES(?,?,'pending',?,?)`, key, payload, t, t)
	if err != nil {
		return false, err
	}
	return true, tx.Commit()
}

func (s *Store) Next(ctx context.Context) (*domain.StoredOrder, error) {
	row := s.db.QueryRowContext(ctx, `SELECT idempotency_key,payload,state,attempts,last_error FROM outbox_orders WHERE state='pending' ORDER BY created_at LIMIT 1`)
	var item domain.StoredOrder
	if err := row.Scan(&item.IdempotencyKey, &item.Payload, &item.State, &item.Attempts, &item.LastError); errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	_, err := s.db.ExecContext(ctx, `UPDATE outbox_orders SET state='syncing',attempts=attempts+1,updated_at=? WHERE idempotency_key=?`, now(), item.IdempotencyKey)
	if err != nil {
		return nil, err
	}
	return &item, nil
}

func (s *Store) MarkSynced(ctx context.Context, key string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE outbox_orders SET state='synced',last_error='',synced_at=?,updated_at=? WHERE idempotency_key=?`, now(), now(), key)
	return err
}

func (s *Store) MarkPending(ctx context.Context, key string, cause error) error {
	_, err := s.db.ExecContext(ctx, `UPDATE outbox_orders SET state='pending',last_error=?,updated_at=? WHERE idempotency_key=?`, cause.Error(), now(), key)
	return err
}

func (s *Store) Counts(ctx context.Context) (map[string]int, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT state, COUNT(*) FROM (SELECT state FROM outbox_orders UNION ALL SELECT state FROM operation_queue) GROUP BY state`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := map[string]int{"pending": 0, "syncing": 0, "synced": 0}
	for rows.Next() {
		var state string
		var count int
		if err := rows.Scan(&state, &count); err != nil {
			return nil, err
		}
		result[state] = count
	}
	return result, rows.Err()
}

func now() string { return time.Now().UTC().Format(time.RFC3339Nano) }
