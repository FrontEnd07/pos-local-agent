package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestEnrollAgent(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/pos_local_agent/v1/enroll" || r.Method != http.MethodPost {
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		var payload map[string]string
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Fatal(err)
		}
		if payload["pairing_code"] != "12345678" || payload["device_name"] == "" {
			t.Fatalf("unexpected enrollment payload: %#v", payload)
		}
		_ = json.NewEncoder(w).Encode(enrollmentResponse{
			OK: true, StoreNumber: 2, POSConfigID: 5,
			AgentID: "store-002-pos-005", SharedSecret: "secret",
			POSStartPath: "/pos/ui/5/login", POSName: "Касса 5",
		})
	}))
	defer server.Close()

	result, err := enrollAgent(context.Background(), server.URL, "12345678")
	if err != nil {
		t.Fatal(err)
	}
	if result.POSConfigID != 5 || result.AgentID != "store-002-pos-005" {
		t.Fatalf("unexpected enrollment response: %#v", result)
	}
}

func TestEnrollAgentReportsServerError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(enrollmentResponse{Error: "код уже использован"})
	}))
	defer server.Close()

	if _, err := enrollAgent(context.Background(), server.URL, "12345678"); err == nil || err.Error() != "код уже использован" {
		t.Fatalf("unexpected error: %v", err)
	}
}
