package proxycache

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestBootstrapRefreshesSessionAndKeepsOfflineFallback(t *testing.T) {
	session := "24"
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("If-None-Match") != "" || r.Header.Get("If-Modified-Since") != "" {
			t.Error("conditional bootstrap request")
		}
		w.Header().Set("ETag", "old")
		w.Write([]byte(session))
	}))
	proxy, err := NewProxy(upstream.URL, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(proxy)
	defer server.Close()
	get := func(want string) {
		req, _ := http.NewRequest("GET", server.URL+"/pos/ui/1/login", nil)
		req.Header.Set("If-None-Match", "old")
		resp, e := http.DefaultClient.Do(req)
		if e != nil {
			t.Fatal(e)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		if string(body) != want {
			t.Fatalf("session %s want %s", body, want)
		}
		if resp.Header.Get("Cache-Control") != "no-store, max-age=0" {
			t.Fatal("bootstrap can be browser cached")
		}
	}
	get("24")
	session = "27"
	get("27")
	upstream.Close()
	get("27")
}
