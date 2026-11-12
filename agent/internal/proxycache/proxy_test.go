package proxycache

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestProxyServesCachedGETWhenCentralIsOffline(t *testing.T) {
	central := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = io.WriteString(w, "<html>cached POS</html>")
	}))
	proxy, err := NewProxy(central.URL, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	local := httptest.NewServer(proxy)
	defer local.Close()

	response, err := http.Get(local.URL + "/pos/ui/1/login")
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	central.Close()

	response, err = http.Get(local.URL + "/pos/ui/1/login")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, _ := io.ReadAll(response.Body)
	if string(body) != "<html>cached POS</html>" {
		t.Fatalf("unexpected cached body: %s", body)
	}
	if response.Header.Get("X-Odoo-POS-Agent-Cache") != "HIT" {
		t.Fatal("missing cache hit header")
	}
}

func TestProxyDoesNotReplayPOSTFromCache(t *testing.T) {
	central := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) }))
	proxy, err := NewProxy(central.URL, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	local := httptest.NewServer(proxy)
	defer local.Close()
	central.Close()

	response, err := http.Post(local.URL+"/web/dataset/call_kw", "application/json", strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d", response.StatusCode)
	}
}
