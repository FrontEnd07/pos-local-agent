package httpapi

import (
	"bytes"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os/exec"
)

func registerLAN(mux *http.ServeMux) {
	mux.HandleFunc("GET /setup/network", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		io.WriteString(w, lanPage)
	})
	for _, action := range []string{"status", "apply", "confirm"} {
		action := action
		method := "POST"
		if action == "status" {
			method = "GET"
		}
		mux.HandleFunc(method+" /v1/network/"+action, func(w http.ResponseWriter, r *http.Request) {
			peer, _, _ := net.SplitHostPort(r.RemoteAddr)
			host, _, _ := net.SplitHostPort(r.Host)
			if !net.ParseIP(peer).IsLoopback() || (host != "localhost" && !net.ParseIP(host).IsLoopback()) {
				writeError(w, 403, "Настройка LAN доступна только на самой кассе")
				return
			}
			if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+r.Host {
				writeError(w, 403, "Недопустимый источник запроса")
				return
			}
			body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4096))
			if err != nil {
				writeError(w, 400, "Запрос слишком большой")
				return
			}
			cmd := exec.CommandContext(r.Context(), "sudo", "-n", "/usr/local/sbin/pos-lan-helper", action)
			cmd.Stdin = bytes.NewReader(body)
			output, err := cmd.Output()
			if err != nil {
				writeError(w, 400, "Не удалось настроить LAN: "+string(output))
				return
			}
			if !json.Valid(output) {
				writeError(w, 500, "Некорректный ответ службы LAN")
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.Write(output)
		})
	}
}

const lanPage = `<!doctype html><html lang="ru"><meta charset="utf-8"><meta name="viewport" content="width=device-width"><title>Сеть LAN</title>
<style>body{font:18px system-ui;background:#f3f5f7;color:#26323d;margin:0}main{max-width:650px;margin:30px auto;padding:30px;background:white;border-radius:12px}label{display:block;margin:18px 0}input,select{display:block;box-sizing:border-box;width:100%;padding:14px;margin-top:8px;font:inherit;border:1px solid #ccd3da}button,a{font:inherit;padding:12px;cursor:pointer}button{margin:5px;background:#f36b21;color:white;border:0;border-radius:5px}#message{white-space:pre-wrap;margin:20px 0}</style>
<main><a href="/setup">← Подключение кассы</a><h1>Сеть LAN</h1><p>Настройки сохраняются после перезагрузки. Если связь пропадёт и вы не подтвердите изменение, прежние настройки вернутся через 90 секунд.</p>
<form id="lan"><label>Режим<select id="mode"><option value="dhcp">Автоматически (DHCP)</option><option value="static">Статический IP</option></select></label><div id="static"><label>IP кассы / длина маски<input id="address" placeholder="192.168.2.200/24"></label><label>Шлюз<input id="gateway" placeholder="192.168.2.1"></label><label>DNS через запятую<input id="dns" placeholder="192.168.2.1, 8.8.8.8"></label></div><button>Сохранить и применить</button><button type="button" id="confirm">Связь работает — подтвердить</button><button type="button" id="test">Проверить сервер</button><button type="button" id="exit">Выйти из настроек</button></form><div id="message" role="status"></div></main>
<script>
const $=id=>document.getElementById(id);let dirty=false,pending=false;
function show(){ $('static').hidden=$('mode').value!=='static'; }
async function api(path,body){const r=await fetch(path,{method:body?'POST':'GET',headers:{'Content-Type':'application/json'},body:body&&JSON.stringify(body)});const d=await r.json();if(!r.ok)throw Error(d.error||'Ошибка');return d;}
api('/v1/network/status').then(d=>{$('mode').value=d.mode;$('address').value=d.address;$('gateway').value=d.gateway;$('dns').value=d.dns.join(', ');pending=d.pending;show();}).catch(e=>$('message').textContent=e.message);
$('lan').oninput=()=>{dirty=true;show()};$('mode').onchange=show;
$('lan').onsubmit=async e=>{e.preventDefault();try{const d=await api('/v1/network/apply',{mode:$('mode').value,address:$('address').value.trim(),gateway:$('gateway').value.trim(),dns:$('dns').value.split(',').map(x=>x.trim()).filter(Boolean)});dirty=false;pending=true;$('message').textContent='Настройки применяются. Проверьте сервер и подтвердите связь в течение 90 секунд.';}catch(e){$('message').textContent=e.message}};
$('test').onclick=async()=>{try{const d=await api('/v1/connectivity');$('message').textContent=d.online?'Сервер доступен':'Сервер недоступен — не подтверждайте настройки';}catch(e){$('message').textContent=e.message}};
$('confirm').onclick=async()=>{try{const d=await api('/v1/connectivity');if(!d.online)throw Error('Сервер недоступен. Дождитесь отката.');await api('/v1/network/confirm',{});pending=false;$('message').textContent='Настройки сохранены и подтверждены';}catch(e){$('message').textContent=e.message}};
$('exit').onclick=async()=>{if(pending){$('message').textContent='Сначала подтвердите связь или дождитесь отката';return}if(dirty&&!window.confirm('Выйти без сохранения сетевых настроек?'))return;const d=await api('/healthz');location.href=d.configured?d.pos_start_path:'/bootstrap'};
window.onbeforeunload=e=>{if(dirty||pending){e.preventDefault();e.returnValue=''}};
</script></html>`
