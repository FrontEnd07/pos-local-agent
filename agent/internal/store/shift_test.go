package store

import (
	"context"
	"path/filepath"
	"testing"
)

func TestShiftTransitionsSurviveRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agent.sqlite")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err = s.RecordShiftEvent(ctx, "open-1", "shift-1", "open", []byte(`{}`)); err != nil {
		t.Fatal(err)
	}
	if err = s.RecordShiftEvent(ctx, "open-1", "shift-1", "open", []byte(`{}`)); err != nil {
		t.Fatal(err)
	}
	if err = s.RecordShiftEvent(ctx, "open-2", "shift-2", "open", []byte(`{}`)); err == nil {
		t.Fatal("two open shifts accepted")
	}
	s.Close()
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err = s.RecordShiftEvent(ctx, "close-1", "shift-1", "close", []byte(`{}`)); err != nil {
		t.Fatal(err)
	}
	if err = s.RecordShiftEvent(ctx, "close-1", "shift-1", "close", []byte(`{}`)); err != nil {
		t.Fatal(err)
	}
	if err = s.RecordShiftEvent(ctx, "open-2", "shift-2", "open", []byte(`{}`)); err != nil {
		t.Fatal(err)
	}
	if err = s.RecordShiftEvent(ctx, "open-2", "shift-2", "open", []byte(`{"changed":true}`)); err != ErrPayloadConflict {
		t.Fatalf("expected conflict, got %v", err)
	}
}
