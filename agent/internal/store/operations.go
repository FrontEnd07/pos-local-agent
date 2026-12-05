package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

type Operation struct {
	ID      string          `json:"event_uuid"`
	Shift   string          `json:"shift_uuid"`
	Kind    string          `json:"kind"`
	Payload json.RawMessage `json:"payload"`
}

func (s *Store) CurrentShift(ctx context.Context) (string, error) {
	var id string
	err := s.db.QueryRowContext(ctx, `SELECT uuid FROM device_shifts WHERE state='open'`).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return id, err
}

func (s *Store) AppendOperation(ctx context.Context, op Operation) error {
	if op.ID == "" || op.Shift == "" || !json.Valid(op.Payload) {
		return errors.New("invalid operation")
	}
	if op.Kind != "open" && op.Kind != "close" && op.Kind != "order" && op.Kind != "cash" {
		return errors.New("invalid operation kind")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var prior Operation
	err = tx.QueryRowContext(ctx, `SELECT event_uuid,shift_uuid,kind,payload FROM operation_queue WHERE event_uuid=?`, op.ID).Scan(&prior.ID, &prior.Shift, &prior.Kind, &prior.Payload)
	if err == nil {
		if prior.Shift != op.Shift || prior.Kind != op.Kind || string(prior.Payload) != string(op.Payload) {
			return ErrPayloadConflict
		}
		return tx.Commit()
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if op.Kind == "open" {
		_, err = tx.ExecContext(ctx, `INSERT INTO device_shifts(uuid,state) VALUES(?,'open')`, op.Shift)
	} else {
		var state string
		err = tx.QueryRowContext(ctx, `SELECT state FROM device_shifts WHERE uuid=?`, op.Shift).Scan(&state)
		if err == nil && state != "open" {
			return errors.New("shift is closed")
		}
		if err == nil && op.Kind == "close" {
			_, err = tx.ExecContext(ctx, `UPDATE device_shifts SET state='closed' WHERE uuid=?`, op.Shift)
		}
	}
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO operation_queue(event_uuid,shift_uuid,kind,payload) VALUES(?,?,?,?)`, op.ID, op.Shift, op.Kind, []byte(op.Payload))
	if err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) FirstOperation(ctx context.Context) (*Operation, error) {
	var op Operation
	err := s.db.QueryRowContext(ctx, `SELECT event_uuid,shift_uuid,kind,payload FROM operation_queue WHERE state='pending' ORDER BY sequence LIMIT 1`).Scan(&op.ID, &op.Shift, &op.Kind, &op.Payload)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &op, err
}
func (s *Store) FinishOperation(ctx context.Context, id string, cause error) error {
	if cause != nil {
		_, err := s.db.ExecContext(ctx, `UPDATE operation_queue SET last_error=? WHERE event_uuid=?`, cause.Error(), id)
		return err
	}
	_, err := s.db.ExecContext(ctx, `UPDATE operation_queue SET state='synced',last_error='' WHERE event_uuid=?`, id)
	return err
}
