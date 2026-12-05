package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"html/template"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/FrontEnd07/pos-local-agent/agent/internal/config"
)

type setupRequest struct {
	CentralURL  string `json:"central_url"`
	PairingCode string `json:"pairing_code"`
}

type enrollmentResponse struct {
	OK           bool   `json:"ok"`
	Error        string `json:"error"`
	StoreNumber  int    `json:"store_number"`
	POSConfigID  int    `json:"pos_config_id"`
	AgentID      string `json:"agent_id"`
	SharedSecret string `json:"shared_secret"`
	POSStartPath string `json:"pos_start_path"`
	POSName      string `json:"pos_name"`
}

func RunSetup(ctx context.Context, configPath string, cfg config.Config) error {
	mux := http.NewServeMux()
	registerLAN(mux)
	mux.HandleFunc("GET /v1/connectivity", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]bool{"online": testCentral(r.Context(), cfg.CentralURL) == nil})
	})
	done := make(chan struct{})
	var finishOnce sync.Once

	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "setup_required": true, "pos_start_path": "/bootstrap"})
	})
	mux.HandleFunc("GET /v1/setup", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"configured": false, "central_url": cfg.CentralURL,
		})
	})
	mux.HandleFunc("POST /v1/setup/test", func(w http.ResponseWriter, r *http.Request) {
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
	})
	mux.HandleFunc("POST /v1/setup", func(w http.ResponseWriter, r *http.Request) {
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
			cfg, enrollment.StoreNumber, enrollment.POSConfigID, request.CentralURL,
			enrollment.AgentID, enrollment.SharedSecret, enrollment.POSStartPath,
		)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if err := config.Save(configPath, configured); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok": true, "pos_start_path": configured.POSStartPath,
		})
		finishOnce.Do(func() { close(done) })
	})
	mux.HandleFunc("GET /setup", setupPage)
	mux.HandleFunc("GET /bootstrap", bootstrapPage)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/bootstrap", http.StatusTemporaryRedirect)
	})

	httpServer := &http.Server{Addr: cfg.ListenAddress, Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	listener, err := net.Listen("tcp", cfg.ListenAddress)
	if err != nil {
		return err
	}
	serveResult := make(chan error, 1)
	go func() { serveResult <- httpServer.Serve(listener) }()

	select {
	case <-ctx.Done():
	case <-done:
	case err := <-serveResult:
		if err != http.ErrServerClosed {
			return err
		}
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	return httpServer.Shutdown(shutdown)
}

func decodeSetupRequest(w http.ResponseWriter, r *http.Request, request *setupRequest) error {
	defer r.Body.Close()
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(request); err != nil {
		return fmt.Errorf("неверный формат данных")
	}
	request.PairingCode = strings.ReplaceAll(strings.TrimSpace(request.PairingCode), " ", "")
	if !regexp.MustCompile(`^\d{8}$`).MatchString(request.PairingCode) {
		return fmt.Errorf("код подключения должен содержать 8 цифр")
	}
	parsed, err := url.Parse(strings.TrimSpace(request.CentralURL))
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" || parsed.User != nil {
		return fmt.Errorf("укажите адрес вида http://192.168.1.10:8069")
	}
	return nil
}

func testCentral(parent context.Context, centralURL string) error {
	ctx, cancel := context.WithTimeout(parent, 4*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(centralURL, "/")+"/web/static/img/favicon.ico", nil)
	if err != nil {
		return err
	}
	response, err := (&http.Client{Timeout: 4 * time.Second}).Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode >= 500 {
		return fmt.Errorf("сервер ответил кодом %d", response.StatusCode)
	}
	return nil
}

func enrollAgent(parent context.Context, centralURL, pairingCode string) (enrollmentResponse, error) {
	ctx, cancel := context.WithTimeout(parent, 5*time.Second)
	defer cancel()
	payload, err := json.Marshal(map[string]string{
		"pairing_code": pairingCode,
		"device_name":  deviceName(),
	})
	if err != nil {
		return enrollmentResponse{}, err
	}
	endpoint := strings.TrimRight(centralURL, "/") + "/pos_local_agent/v1/enroll"
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(string(payload)))
	if err != nil {
		return enrollmentResponse{}, err
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := (&http.Client{Timeout: 5 * time.Second}).Do(request)
	if err != nil {
		return enrollmentResponse{}, fmt.Errorf("не удалось подключить кассу: %w", err)
	}
	defer response.Body.Close()
	var result enrollmentResponse
	if err := json.NewDecoder(response.Body).Decode(&result); err != nil {
		return enrollmentResponse{}, fmt.Errorf("сервер не поддерживает подключение кассы: обновите модуль pos_local_agent")
	}
	if response.StatusCode != http.StatusOK || !result.OK {
		if result.Error != "" {
			return enrollmentResponse{}, fmt.Errorf("%s", result.Error)
		}
		return enrollmentResponse{}, fmt.Errorf("Odoo отклонил подключение кассы")
	}
	return result, nil
}

func deviceName() string {
	name, err := os.Hostname()
	if err != nil || strings.TrimSpace(name) == "" {
		return "pos-terminal"
	}
	return name
}

func setupPage(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = setupTemplate.Execute(w, nil)
}

func bootstrapPage(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(bootstrapHTML))
}

var setupTemplate = template.Must(template.New("setup").Parse(setupHTML))

const setupHTML = `<!doctype html>
<html lang="ru"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>Настройка кассы</title><style>
*{box-sizing:border-box}body{margin:0;background:#eef1f3;color:#20252b;font:18px system-ui,sans-serif}
.bar{height:44px;padding:0 24px;display:flex;align-items:center;background:linear-gradient(90deg,#d9520f,#f36b21);color:#fff;font-weight:700}
.page{min-height:calc(100vh - 44px);display:grid;place-items:center;padding:24px}.card{width:min(620px,100%);padding:34px 42px;background:#fff;box-shadow:0 18px 55px #26354322}
h1{margin:0 0 8px;font-size:30px}.hint{margin:0 0 28px;color:#68717c}.row{display:grid;grid-template-columns:1fr 1fr;gap:18px}
label{display:block;margin:0 0 18px;font-weight:650}input{width:100%;height:56px;margin-top:8px;padding:0 14px;border:2px solid #d6dce1;font:inherit}
input:focus{outline:0;border-color:#f36b21}.actions{display:flex;gap:12px;margin-top:8px}button{min-height:54px;padding:0 22px;border:0;font:700 17px system-ui;cursor:pointer}
.test{background:#e8ecef;color:#26323d}.save{flex:1;background:#f36b21;color:#fff}button:disabled{opacity:.55;cursor:wait}.status{min-height:28px;margin-top:18px;font-weight:650}.ok{color:#21833a}.error{color:#c52f2f}
@media(max-width:600px){.card{padding:26px 20px}.row{grid-template-columns:1fr}.actions{flex-direction:column}.page{padding:12px}}
</style></head><body><div class="bar">Первоначальная настройка кассы</div><main class="page"><form class="card" id="form">
<h1>Подключение кассы</h1><p class="hint">Создайте одноразовый код в Odoo и введите его здесь.</p>
<div class="actions"><a href="/setup/network">Настройки LAN</a><button type="button" id="exit">Выйти из настроек</button></div>
<label>IP или адрес сервера<input id="central" type="url" required placeholder="http://192.168.1.10:8069"></label>
<label>Код подключения<input id="pairing" type="text" inputmode="numeric" pattern="[0-9 ]{8,10}" maxlength="9" required placeholder="1234 5678"></label>
<div class="actions"><button class="test" type="button" id="test">Проверить связь</button><button class="save" type="submit">Сохранить и запустить кассу</button></div>
<div class="status" id="status"></div></form></main><script>
const form=document.querySelector('#form'),statusEl=document.querySelector('#status');
const payload=()=>({central_url:central.value.trim(),pairing_code:pairing.value.replace(/\s/g,'')});
let savedURL='';fetch('/v1/setup').then(r=>r.json()).then(d=>{if(d.central_url)central.value=d.central_url;savedURL=central.value}).catch(()=>{});
document.querySelector('#exit').onclick=async()=>{if((central.value!==savedURL||pairing.value)&&!confirm('Выйти без сохранения изменений?'))return;const r=await fetch('/healthz'),d=await r.json();location.href=d.configured?d.pos_start_path:'/bootstrap'};
async function send(url){statusEl.className='status';statusEl.textContent='Проверяем…';document.querySelectorAll('button').forEach(b=>b.disabled=true);try{const r=await fetch(url,{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify(payload())});const data=await r.json();if(!r.ok)throw new Error(data.error||'Ошибка');statusEl.className='status ok';statusEl.textContent=url.endsWith('/test')?'Связь с сервером установлена':'Настройка сохранена. Запускаем кассу…';return data}catch(e){statusEl.className='status error';statusEl.textContent=e.message;throw e}finally{document.querySelectorAll('button').forEach(b=>b.disabled=false)}}
test.onclick=()=>send('/v1/setup/test').catch(()=>{});form.onsubmit=async e=>{e.preventDefault();try{const d=await send('/v1/setup');setTimeout(()=>location.href=d.pos_start_path,4500)}catch{}};
</script></body></html>`

const bootstrapHTML = `<!doctype html>
<html lang="ru"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>Вход в настройки кассы</title><style>
*{box-sizing:border-box}body{margin:0;background:#eef1f3;color:#20252b;font:18px system-ui,sans-serif}.bar{height:44px;padding:0 24px;display:flex;align-items:center;background:linear-gradient(90deg,#d9520f,#f36b21);color:#fff;font-weight:700}
.page{min-height:calc(100vh - 44px);display:grid;place-items:center;padding:20px}.card{width:min(470px,100%);padding:34px 52px;background:#fff;box-shadow:0 18px 55px #26354322;text-align:center}h1{margin:0 0 10px;font-size:27px}.hint{margin:0 0 22px;color:#68717c}.pin{height:58px;border-bottom:2px solid #d6dce1;display:flex;align-items:center;justify-content:center;font-size:30px;letter-spacing:12px}.keys{margin-top:18px;display:grid;grid-template-columns:repeat(3,1fr);gap:8px 14px}.keys button{height:62px;border:0;background:#f5f7f8;font:26px system-ui;cursor:pointer}.keys button:active{background:#ffe4d5}.enter{background:#f36b21!important;color:#fff}.clear{color:#68717c}.error{min-height:26px;margin-top:14px;color:#c52f2f;font-weight:650}
@media(max-width:520px){.card{padding:26px 22px}}
</style></head><body><div class="bar">Касса не настроена</div><main class="page"><section class="card"><h1>Введите сервисный PIN</h1><p class="hint">Для первоначальной настройки кассы</p><div class="pin" id="display"></div><div class="keys" id="keys">
<button>1</button><button>2</button><button>3</button><button>4</button><button>5</button><button>6</button><button>7</button><button>8</button><button>9</button><button class="clear" data-action="clear">⌫</button><button>0</button><button class="enter" data-action="enter">→</button>
</div><div class="error" id="error"></div></section></main><script>
let pin='';const display=document.querySelector('#display'),error=document.querySelector('#error');function render(){display.textContent='•'.repeat(pin.length)}
keys.onclick=e=>{const b=e.target.closest('button');if(!b)return;error.textContent='';if(b.dataset.action==='clear'){pin=pin.slice(0,-1)}else if(b.dataset.action==='enter'){if(pin==='00000'){location.href='/setup';return}error.textContent='Неверный сервисный PIN';pin=''}else if(pin.length<8){pin+=b.textContent}render()};
</script></body></html>`
