package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
)

func newTestStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "outbox.sqlite"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func TestEnqueueIsIdempotent(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	payload := []byte(`{"idempotency_key":"order-1","order":{"uuid":"order-1"}}`)

	created, err := s.Enqueue(ctx, "order-1", payload)
	if err != nil || !created {
		t.Fatalf("first enqueue: created=%v err=%v", created, err)
	}
	created, err = s.Enqueue(ctx, "order-1", payload)
	if err != nil || created {
		t.Fatalf("same enqueue: created=%v err=%v", created, err)
	}
	_, err = s.Enqueue(ctx, "order-1", []byte(`{"different":true}`))
	if !errors.Is(err, ErrPayloadConflict) {
		t.Fatalf("different payload error=%v, want ErrPayloadConflict", err)
	}

	counts, err := s.Counts(ctx)
	if err != nil || counts["pending"] != 1 {
		t.Fatalf("pending count=%d err=%v, want 1", counts["pending"], err)
	}
}

func TestRecoverReturnsInterruptedOrderToPending(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	if _, err := s.Enqueue(ctx, "order-2", []byte(`{"idempotency_key":"order-2"}`)); err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	item, err := s.Next(ctx)
	if err != nil || item == nil || item.IdempotencyKey != "order-2" {
		t.Fatalf("next: item=%+v err=%v", item, err)
	}
	if err := s.Recover(ctx); err != nil {
		t.Fatalf("recover: %v", err)
	}
	counts, err := s.Counts(ctx)
	if err != nil || counts["pending"] != 1 || counts["syncing"] != 0 {
		t.Fatalf("counts=%v err=%v, want one pending and no syncing", counts, err)
	}
}
