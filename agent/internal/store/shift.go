package store

import (
	"context"
	"database/sql"
	"errors"
)

// RecordShiftEvent commits a shift transition and its immutable event together.
// Sequence numbers are allocated by SQLite and do not depend on the clock.
func (s *Store) RecordShiftEvent(ctx context.Context, eventID, shiftID, kind string, payload []byte) error {
	if eventID == "" || shiftID == "" || (kind != "open" && kind != "close") {
		return errors.New("invalid shift event")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var oldShift, oldKind string
	var oldPayload []byte
	err = tx.QueryRowContext(ctx, `SELECT shift_uuid,kind,payload FROM shift_events WHERE event_uuid=?`, eventID).Scan(&oldShift, &oldKind, &oldPayload)
	if err == nil {
		if oldShift != shiftID || oldKind != kind || string(oldPayload) != string(payload) {
			return ErrPayloadConflict
		}
		return tx.Commit()
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if kind == "open" {
		_, err = tx.ExecContext(ctx, `INSERT INTO device_shifts(uuid,state) VALUES(?,'open')`, shiftID)
	} else {
		var result sql.Result
		result, err = tx.ExecContext(ctx, `UPDATE device_shifts SET state='closed' WHERE uuid=? AND state='open'`, shiftID)
		if err == nil {
			n, _ := result.RowsAffected()
			if n != 1 {
				return errors.New("shift is not open")
			}
		}
	}
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO shift_events(event_uuid,shift_uuid,kind,payload) VALUES(?,?,?,?)`, eventID, shiftID, kind, payload)
	if err != nil {
		return err
	}
	return tx.Commit()
}
