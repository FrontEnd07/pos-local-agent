package syncer

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/FrontEnd07/pos-local-agent/agent/internal/config"
	"github.com/FrontEnd07/pos-local-agent/agent/internal/store"
)

type Worker struct {
	store  *store.Store
	cfg    config.Config
	client *http.Client
	wake   chan struct{}
}

func New(s *store.Store, cfg config.Config) *Worker {
	return &Worker{store: s, cfg: cfg, client: &http.Client{Timeout: 15 * time.Second}, wake: make(chan struct{}, 1)}
}

func (w *Worker) Trigger() {
	select {
	case w.wake <- struct{}{}:
	default:
	}
}

func (w *Worker) Run(ctx context.Context, every time.Duration) {
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			w.Drain(ctx)
		case <-w.wake:
			w.Drain(ctx)
		}
	}
}

func (w *Worker) Drain(ctx context.Context) {
	for {
		item, err := w.store.Next(ctx)
		if err != nil || item == nil {
			return
		}
		if err = w.send(ctx, item.Payload, item.IdempotencyKey); err != nil {
			_ = w.store.MarkPending(ctx, item.IdempotencyKey, err)
			return
		}
		if err = w.store.MarkSynced(ctx, item.IdempotencyKey); err != nil {
			return
		}
	}
}

func (w *Worker) send(ctx context.Context, body []byte, key string) error {
	url := strings.TrimRight(w.cfg.CentralURL, "/") + "/pos_local_agent/v1/orders"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	mac := hmac.New(sha256.New, []byte(w.cfg.SharedSecret))
	mac.Write(body)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-POS-Agent-ID", w.cfg.AgentID)
	req.Header.Set("X-POS-Agent-Signature", hex.EncodeToString(mac.Sum(nil)))
	resp, err := w.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("central Odoo returned %s", resp.Status)
	}
	var ack struct {
		IdempotencyKey string `json:"idempotency_key"`
		Accepted       bool   `json:"accepted"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&ack); err != nil {
		return err
	}
	if !ack.Accepted || ack.IdempotencyKey != key {
		return fmt.Errorf("invalid central acknowledgement")
	}
	return nil
}
