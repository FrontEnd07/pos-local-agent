package domain

import "encoding/json"

type EnqueueRequest struct {
	IdempotencyKey string          `json:"idempotency_key"`
	Order          json.RawMessage `json:"order"`
	Context        json.RawMessage `json:"context"`
}

type StoredOrder struct {
	IdempotencyKey string
	Payload        []byte
	State          string
	Attempts       int
	LastError      string
}
