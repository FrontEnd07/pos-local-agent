package httpapi

import (
	"context"
	"encoding/json"
	"log"
	"net"
	"net/http"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/FrontEnd07/pos-local-agent/agent/internal/config"
	"github.com/FrontEnd07/pos-local-agent/agent/internal/domain"
	"github.com/FrontEnd07/pos-local-agent/agent/internal/hardware"
	"github.com/FrontEnd07/pos-local-agent/agent/internal/proxycache"
	"github.com/FrontEnd07/pos-local-agent/agent/internal/store"
)

type Server struct {
	cfg         config.Config
	configPath  string
	store       *store.Store
	trigger     func()
	proxy       *proxycache.Proxy
	scanner     *hardware.ScannerDetector
	restart     chan struct{}
	restartOnce sync.Once
}

func New(cfg config.Config, configPath string, s *store.Store, trigger func()) (*Server, error) {
	proxy, err := proxycache.NewProxy(cfg.CentralURL, cfg.CacheDirectory)
	if err != nil {
		return nil, err
	}
	return &Server{
		cfg: cfg, configPath: configPath, store: s, trigger: trigger, proxy: proxy,
		scanner: hardware.NewScannerDetector(cfg.ScannerMatchers),
		restart: make(chan struct{}),
	}, nil
}

func (s *Server) Run(ctx context.Context) error {
	mux := http.NewServeMux()
	registerLAN(mux)
	mux.HandleFunc("GET /healthz", s.health)
	mux.HandleFunc("GET /v1/shifts/current", s.currentShift)
	mux.HandleFunc("POST /v1/operations", s.operation)
	mux.HandleFunc("GET /v1/connectivity", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, "GET", strings.TrimRight(s.cfg.CentralURL, "/")+"/web/static/img/favicon.ico", nil)
		online := false
		if err == nil {
			resp, e := http.DefaultClient.Do(req)
			if e == nil {
				online = resp.StatusCode == 200
				resp.Body.Close()
			}
		}
		writeJSON(w, 200, map[string]bool{"online": online})
	})
	mux.HandleFunc("GET /v1/queue", s.queue)
	mux.HandleFunc("POST /v1/orders", s.orders)
	mux.HandleFunc("GET /v1/hardware", s.hardware)
	mux.HandleFunc("GET /setup", setupPage)
	mux.HandleFunc("GET /v1/setup", s.setupState)
	mux.HandleFunc("POST /v1/setup/test", s.setupTest)
	mux.HandleFunc("POST /v1/setup", s.setupSave)
	mux.HandleFunc("POST /v1/system/reboot", s.systemReboot)
	mux.HandleFunc("POST /v1/system/poweroff", s.systemPoweroff)
	mux.Handle("/", s.proxy)
	httpServer := &http.Server{Addr: s.cfg.ListenAddress, Handler: s.cors(mux), ReadHeaderTimeout: 5 * time.Second}
	ln, err := net.Listen("tcp", s.cfg.ListenAddress)
	if err != nil {
		return err
	}
	go func() {
		select {
		case <-ctx.Done():
		case <-s.restart:
		}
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

func (s *Server) systemReboot(w http.ResponseWriter, _ *http.Request) {
	s.runSystemAction(w, "reboot")
}

func (s *Server) systemPoweroff(w http.ResponseWriter, _ *http.Request) {
	s.runSystemAction(w, "poweroff")
}

func (s *Server) runSystemAction(w http.ResponseWriter, action string) {
	writeJSON(w, http.StatusAccepted, map[string]any{"accepted": true, "action": action})
	go func() {
		time.Sleep(350 * time.Millisecond)
		if err := exec.Command("sudo", "-n", "/usr/bin/systemctl", action).Run(); err != nil {
			log.Printf("system action %s failed: %v", action, err)
		}
	}()
}

func (s *Server) setupState(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"configured":  s.cfg.Configured,
		"central_url": s.cfg.CentralURL,
	})
}

func (s *Server) setupTest(w http.ResponseWriter, r *http.Request) {
	var request setupRequest
	if err := decodeSetupRequest(w, r, &request); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := testCentral(r.Context(), request.CentralURL); err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) setupSave(w http.ResponseWriter, r *http.Request) {
	var request setupRequest
	if err := decodeSetupRequest(w, r, &request); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := testCentral(r.Context(), request.CentralURL); err != nil {
		writeError(w, http.StatusBadGateway, "сервер недоступен: "+err.Error())
		return
	}
	enrollment, err := enrollAgent(r.Context(), request.CentralURL, request.PairingCode)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	configured, err := config.ConfigureEnrolled(
		s.cfg, enrollment.StoreNumber, enrollment.POSConfigID, request.CentralURL,
		enrollment.AgentID, enrollment.SharedSecret, enrollment.POSStartPath,
	)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := config.Save(s.configPath, configured); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "pos_start_path": configured.POSStartPath})
	s.restartOnce.Do(func() { close(s.restart) })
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
		"configured":        s.cfg.Configured,
		"store_number":      s.cfg.StoreNumber,
		"register_number":   s.cfg.RegisterNumber,
		"agent_id":          s.cfg.AgentID,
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
	receipts, err := s.store.PendingReceiptCount(r.Context())
	if err != nil {
		writeError(w, 500, err.Error())
		return
	}
	counts["pending_receipts"] = receipts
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
