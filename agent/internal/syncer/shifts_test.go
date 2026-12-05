package syncer

import (
	"context"
	"encoding/json"
	"github.com/FrontEnd07/pos-local-agent/agent/internal/config"
	"github.com/FrontEnd07/pos-local-agent/agent/internal/store"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

func TestOfflineRestartAndOrderedReplay(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "agent.sqlite")
	db, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	events := []store.Operation{{"open-a", "a", "open", json.RawMessage(`{}`)}, {"sale-a", "a", "order", json.RawMessage(`{}`)}, {"close-a", "a", "close", json.RawMessage(`{}`)}, {"open-b", "b", "open", json.RawMessage(`{}`)}, {"sale-b", "b", "order", json.RawMessage(`{}`)}, {"close-b", "b", "close", json.RawMessage(`{}`)}}
	for _, event := range events {
		if err = db.AppendOperation(ctx, event); err != nil {
			t.Fatal(err)
		}
	}
	online := false
	received := []string{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !online {
			w.WriteHeader(503)
			return
		}
		var op store.Operation
		json.NewDecoder(r.Body).Decode(&op)
		received = append(received, op.ID)
		json.NewEncoder(w).Encode(map[string]any{"idempotency_key": op.ID, "accepted": true})
	}))
	defer server.Close()
	cfg := config.Config{CentralURL: server.URL, AgentID: "test", SharedSecret: "test"}
	New(db, cfg).Drain(ctx)
	first, _ := db.FirstOperation(ctx)
	if first == nil || first.ID != "open-a" {
		t.Fatal("failed event was lost")
	}
	db.Close()
	db, err = store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	online = true
	New(db, cfg).Drain(ctx)
	New(db, cfg).Drain(ctx)
	if len(received) != len(events) {
		t.Fatalf("received %v", received)
	}
	for i, event := range events {
		if received[i] != event.ID {
			t.Fatalf("wrong replay sequence %v", received)
		}
	}
}
