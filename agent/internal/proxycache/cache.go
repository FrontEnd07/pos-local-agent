package proxycache

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"
)

type metadata struct {
	Key      string      `json:"key"`
	Status   int         `json:"status"`
	Header   http.Header `json:"header"`
	StoredAt time.Time   `json:"stored_at"`
}

type Entry struct {
	Status int
	Header http.Header
	Body   []byte
}

type Cache struct {
	dir string
	mu  sync.RWMutex
}

func New(dir string) (*Cache, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("create proxy cache: %w", err)
	}
	return &Cache{dir: dir}, nil
}

func (c *Cache) Put(key string, status int, header http.Header, body []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	base := c.basePath(key)
	meta := metadata{Key: key, Status: status, Header: cloneSafeHeaders(header), StoredAt: time.Now().UTC()}
	encoded, err := json.Marshal(meta)
	if err != nil {
		return err
	}
	if err := writeAtomic(base+".body", body, 0o600); err != nil {
		return err
	}
	if err := writeAtomic(base+".json", encoded, 0o600); err != nil {
		_ = os.Remove(base + ".body")
		return err
	}
	return nil
}

func (c *Cache) Get(key string) (Entry, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()

	base := c.basePath(key)
	encoded, err := os.ReadFile(base + ".json")
	if err != nil {
		return Entry{}, err
	}
	var meta metadata
	if err := json.Unmarshal(encoded, &meta); err != nil {
		return Entry{}, err
	}
	if meta.Key != key {
		return Entry{}, errors.New("cache key mismatch")
	}
	body, err := os.ReadFile(base + ".body")
	if err != nil {
		return Entry{}, err
	}
	return Entry{Status: meta.Status, Header: meta.Header, Body: body}, nil
}

func (c *Cache) Count() int {
	c.mu.RLock()
	defer c.mu.RUnlock()
	matches, _ := filepath.Glob(filepath.Join(c.dir, "*.json"))
	return len(matches)
}

func (c *Cache) basePath(key string) string {
	sum := sha256.Sum256([]byte(key))
	return filepath.Join(c.dir, hex.EncodeToString(sum[:]))
}

func writeAtomic(path string, data []byte, mode os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".cache-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(mode); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}

func cloneSafeHeaders(source http.Header) http.Header {
	result := make(http.Header)
	for key, values := range source {
		switch http.CanonicalHeaderKey(key) {
		case "Connection", "Keep-Alive", "Proxy-Authenticate", "Proxy-Authorization", "Te", "Trailer", "Transfer-Encoding", "Upgrade", "Content-Length", "Set-Cookie":
			continue
		}
		result[key] = append([]string(nil), values...)
	}
	return result
}
