package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestLANRejectsRemoteClients(t *testing.T) {
	mux := http.NewServeMux()
	registerLAN(mux)
	req := httptest.NewRequest("POST", "http://127.0.0.1:17861/v1/network/apply", nil)
	req.RemoteAddr = "192.168.2.10:1234"
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, req)
	if response.Code != 403 {
		t.Fatalf("remote LAN edit accepted: %d", response.Code)
	}
}
