package store

import "context"

func (s *Store) PendingReceiptCount(ctx context.Context) (int, error) {
	var count int
	err := s.db.QueryRowContext(ctx, `SELECT
 (SELECT COUNT(*) FROM outbox_orders WHERE state IN ('pending','syncing')) +
 (SELECT COUNT(*) FROM operation_queue WHERE kind='order' AND state='pending')`).Scan(&count)
	return count, err
}
