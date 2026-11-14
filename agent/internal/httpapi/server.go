package httpapi

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/FrontEnd07/pos-local-agent/agent/internal/config"
	"github.com/FrontEnd07/pos-local-agent/agent/internal/domain"
	"github.com/FrontEnd07/pos-local-agent/agent/internal/hardware"
	"github.com/FrontEnd07/pos-local-agent/agent/internal/proxycache"
	"github.com/FrontEnd07/pos-local-agent/agent/internal/store"
)

type Server struct {
	cfg     config.Config
	store   *store.Store
	trigger func()
	proxy   *proxycache.Proxy
	scanner *hardware.ScannerDetector
}

func New(cfg config.Config, s *store.Store, trigger func()) (*Server, error) {
	proxy, err := proxycache.NewProxy(cfg.CentralURL, cfg.CacheDirectory)
	if err != nil {
		return nil, err
	}
	return &Server{
		cfg: cfg, store: s, trigger: trigger, proxy: proxy,
		scanner: hardware.NewScannerDetector(cfg.ScannerMatchers),
	}, nil
}

func (s *Server) Run(ctx context.Context) error {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.health)
	mux.HandleFunc("GET /v1/queue", s.queue)
	mux.HandleFunc("POST /v1/orders", s.orders)
	mux.HandleFunc("GET /v1/hardware", s.hardware)
	mux.Handle("/", s.proxy)
	httpServer := &http.Server{Addr: s.cfg.ListenAddress, Handler: s.cors(mux), ReadHeaderTimeout: 5 * time.Second}
	ln, err := net.Listen("tcp", s.cfg.ListenAddress)
	if err != nil {
		return err
	}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = httpServer.Shutdown(shutdown)
	}()
	err = httpServer.Serve(ln)
	if err == http.ErrServerClosed {
		return nil
	}
	return err
}

func (s *Server) cors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		for _, allowed := range s.cfg.AllowedOrigins {
			if origin != "" && origin == allowed {
				w.Header().Set("Access-Control-Allow-Origin", origin)
				w.Header().Set("Vary", "Origin")
				w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
				w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
				break
			}
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	scanner := s.scanner.Status()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":                true,
		"central_online":    s.proxy.Online(),
		"cache_entries":     s.proxy.CacheEntries(),
		"pos_start_path":    s.cfg.POSStartPath,
		"scanner_connected": scanner.Connected,
	})
}

func (s *Server) hardware(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"scanner": s.scanner.Status(),
	})
}
func (s *Server) queue(w http.ResponseWriter, r *http.Request) {
	counts, err := s.store.Counts(r.Context())
	if err != nil {
		writeError(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, counts)
}

func (s *Server) orders(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()
	var request domain.EnqueueRequest
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil || request.IdempotencyKey == "" || len(request.Order) == 0 {
		writeError(w, 400, "idempotency_key and order are required")
		return
	}
	var order struct {
		UUID string `json:"uuid"`
	}
	if json.Unmarshal(request.Order, &order) != nil || order.UUID != request.IdempotencyKey {
		writeError(w, 400, "order.uuid must equal idempotency_key")
		return
	}
	payload, err := json.Marshal(request)
	if err != nil {
		writeError(w, 400, err.Error())
		return
	}
	created, err := s.store.Enqueue(r.Context(), request.IdempotencyKey, payload)
	if err == store.ErrPayloadConflict {
		writeError(w, 409, err.Error())
		return
	}
	if err != nil {
		writeError(w, 500, err.Error())
		return
	}
	s.trigger()
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	writeJSON(w, status, map[string]any{"idempotency_key": request.IdempotencyKey, "durably_saved": true})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": strings.TrimSpace(message)})
}
