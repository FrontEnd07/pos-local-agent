package proxycache

import (
	"bytes"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"time"
)

const maxCacheableResponse = 64 << 20

type Proxy struct {
	cache  *Cache
	http   *httputil.ReverseProxy
	online atomic.Bool
}

func NewProxy(centralURL, cacheDirectory string) (*Proxy, error) {
	target, err := url.Parse(centralURL)
	if err != nil || target.Scheme == "" || target.Host == "" {
		return nil, fmt.Errorf("invalid central_url %q", centralURL)
	}
	cache, err := New(cacheDirectory)
	if err != nil {
		return nil, err
	}
	p := &Proxy{cache: cache}
	reverse := httputil.NewSingleHostReverseProxy(target)
	originalDirector := reverse.Director
	reverse.Director = func(request *http.Request) {
		originalDirector(request)
		request.Host = target.Host
		request.Header.Del("Accept-Encoding")
		request.Header.Set("X-Odoo-POS-Agent", "1")
	}
	reverse.Transport = &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           (&net.Dialer{Timeout: 2 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		ForceAttemptHTTP2:     true,
		ResponseHeaderTimeout: 5 * time.Second,
		IdleConnTimeout:       30 * time.Second,
	}
	reverse.ModifyResponse = p.modifyResponse
	reverse.ErrorHandler = p.handleProxyError
	p.http = reverse
	return p, nil
}

func (p *Proxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/pos/ui") {
		// Bootstrap embeds the current session ID. Never reuse a browser 304
		// after closing/reopening a register; keep disk fallback for offline.
		r.Header.Del("If-None-Match")
		r.Header.Del("If-Modified-Since")
		r.Header.Set("Cache-Control", "no-cache")
	}
	p.http.ServeHTTP(w, r)
}
func (p *Proxy) Online() bool      { return p.online.Load() }
func (p *Proxy) CacheEntries() int { return p.cache.Count() }

func (p *Proxy) modifyResponse(response *http.Response) error {
	p.online.Store(true)
	if strings.HasPrefix(response.Request.URL.Path, "/pos/ui") {
		response.Header.Set("Cache-Control", "no-store, max-age=0")
		response.Header.Del("ETag")
		response.Header.Del("Last-Modified")
	}
	if response.Request.Method != http.MethodGet || response.StatusCode != http.StatusOK || !cacheablePath(response.Request.URL.Path) {
		return nil
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, maxCacheableResponse+1))
	if err != nil {
		return err
	}
	_ = response.Body.Close()
	response.Body = io.NopCloser(bytes.NewReader(body))
	response.ContentLength = int64(len(body))
	response.Header.Set("Content-Length", fmt.Sprint(len(body)))
	if len(body) > maxCacheableResponse {
		return nil
	}
	key := cacheKey(response.Request)
	if err := p.cache.Put(key, response.StatusCode, response.Header, body); err != nil {
		log.Printf("proxy cache put %s: %v", key, err)
	}
	return nil
}

func (p *Proxy) handleProxyError(w http.ResponseWriter, r *http.Request, err error) {
	p.online.Store(false)
	if r.Method == http.MethodGet {
		if entry, cacheErr := p.cache.Get(cacheKey(r)); cacheErr == nil {
			copyHeaders(w.Header(), entry.Header)
			w.Header().Set("X-Odoo-POS-Agent-Cache", "HIT")
			if strings.HasPrefix(r.URL.Path, "/pos/ui") {
				w.Header().Set("Cache-Control", "no-store, max-age=0")
			}
			w.Header().Set("Content-Length", fmt.Sprint(len(entry.Body)))
			w.WriteHeader(entry.Status)
			_, _ = w.Write(entry.Body)
			return
		} else if !os.IsNotExist(cacheErr) {
			log.Printf("proxy cache get %s: %v", cacheKey(r), cacheErr)
		}
	}
	// Odoo's POS switches to its IndexedDB data only for a real connection loss.
	// Returning an HTTP/JSON error here is interpreted as an RPC server error and
	// prevents the stock offline fallback. Never replay or cache writes; close the
	// local HTTP connection so the browser raises ConnectionLostError instead.
	if r.Method != http.MethodGet {
		if hijacker, ok := w.(http.Hijacker); ok {
			connection, _, hijackErr := hijacker.Hijack()
			if hijackErr == nil {
				_ = connection.Close()
				return
			}
		}
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusServiceUnavailable)
	_, _ = io.WriteString(w, `{"error":"central Odoo is unavailable","offline":true}`)
}

func cacheKey(request *http.Request) string {
	uri := request.URL.EscapedPath()
	if uri == "" {
		uri = "/"
	}
	if request.URL.RawQuery != "" {
		uri += "?" + request.URL.RawQuery
	}
	return uri
}

func cacheablePath(path string) bool {
	return !strings.HasPrefix(path, "/web/dataset") &&
		!strings.HasPrefix(path, "/websocket") &&
		!strings.HasPrefix(path, "/bus/")
}

func copyHeaders(destination, source http.Header) {
	for key, values := range source {
		destination[key] = append([]string(nil), values...)
	}
}
