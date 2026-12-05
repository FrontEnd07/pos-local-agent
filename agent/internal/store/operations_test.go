package store

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
)

func TestOperationsOrderedAcrossRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "queue.sqlite")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	events := []Operation{{"open-a", "a", "open", json.RawMessage(`{}`)}, {"sale-a", "a", "order", json.RawMessage(`{}`)}, {"cash-a", "a", "cash", json.RawMessage(`{}`)}, {"close-a", "a", "close", json.RawMessage(`{}`)}, {"open-b", "b", "open", json.RawMessage(`{}`)}, {"sale-b", "b", "order", json.RawMessage(`{}`)}, {"close-b", "b", "close", json.RawMessage(`{}`)}}
	for _, op := range events {
		if err = s.AppendOperation(ctx, op); err != nil {
			t.Fatal(err)
		}
		if err = s.AppendOperation(ctx, op); err != nil {
			t.Fatal(err)
		}
	}
	s.Close()
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for _, want := range events {
		got, err := s.FirstOperation(ctx)
		if err != nil || got == nil || got.ID != want.ID {
			t.Fatalf("got %+v %v want %s", got, err, want.ID)
		}
		if err = s.FinishOperation(ctx, got.ID, nil); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.FirstOperation(ctx)
	if err != nil || got != nil {
		t.Fatalf("queue not empty: %+v %v", got, err)
	}
	if err = s.AppendOperation(ctx, Operation{"late", "a", "order", json.RawMessage(`{}`)}); err == nil {
		t.Fatal("accepted sale in closed shift")
	}
}
