package main

import (
	"crypto/subtle"
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

type controlStatus struct {
	BuyEnabled      bool    `json:"buyEnabled"`
	TradingHalted   bool    `json:"tradingHalted"`
	EmergencyHalt   bool    `json:"emergencyHalt"`
	OpenTrades      int     `json:"openTrades"`
	PendingBuys     int     `json:"pendingBuys"`
	DailyLossUSDT   float64 `json:"dailyLossUSDT"`
	DailyProfitUSDT float64 `json:"dailyProfitUSDT"`
}

func startControlServer(addr, token string, manager *TradeManager) {
	addr = strings.TrimSpace(addr)
	token = strings.TrimSpace(token)
	if addr == "" {
		addr = "127.0.0.1:8088"
	}
	if manager == nil {
		Log("[CONTROL] Disabled: TradeManager is nil")
		return
	}
	if len(token) < 32 {
		Log("[CONTROL] Disabled: BOT_CONTROL_TOKEN must contain at least 32 characters")
		return
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" || r.Method != http.MethodGet {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(controlHTML))
	})

	authorized := func(r *http.Request) bool {
		got := strings.TrimSpace(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
		if len(got) != len(token) {
			return false
		}
		return subtle.ConstantTimeCompare([]byte(got), []byte(token)) == 1
	}
	protect := func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if !authorized(r) {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			next(w, r)
		}
	}

	mux.HandleFunc("/api/status", protect(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		manager.mu.Lock()
		status := controlStatus{
			BuyEnabled: manager.buyEnabled, TradingHalted: manager.tradingHalted,
			EmergencyHalt: manager.emergencyHalt, OpenTrades: manager.openTrades,
			PendingBuys: manager.pendingBuys, DailyLossUSDT: manager.dailyLossUSDT,
			DailyProfitUSDT: manager.dailyProfitUSDT,
		}
		manager.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(status)
	}))
	mux.HandleFunc("/api/buy/stop", protect(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		manager.SetBuyEnabled(false)
		w.WriteHeader(http.StatusNoContent)
	}))
	mux.HandleFunc("/api/buy/start", protect(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		// START enables entries only. It never clears a daily/emergency halt.
		manager.SetBuyEnabled(true)
		w.WriteHeader(http.StatusNoContent)
	}))
	mux.HandleFunc("/api/trading/resume", protect(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if err := manager.ResumeTrading(); err != nil {
			http.Error(w, err.Error(), http.StatusConflict)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))

	server := &http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() {
		Log("[CONTROL] Remote BUY control listening on %s", addr)
		if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			Log("[CONTROL-ERROR] %v", err)
		}
	}()
}

const controlHTML = `<!doctype html><html><head><meta name="viewport" content="width=device-width,initial-scale=1"><title>Bot BUY Control</title><style>body{font:16px system-ui;max-width:520px;margin:40px auto;padding:0 16px;background:#101827;color:#eef2ff}input,button{font:inherit;padding:12px;border-radius:8px;border:1px solid #64748b}input{width:100%;box-sizing:border-box;margin:12px 0;background:#0b1220;color:white}button{margin:6px 6px 6px 0;cursor:pointer}pre{white-space:pre-wrap;background:#0b1220;padding:14px;border-radius:8px}</style></head><body><h2>Binance Bot Control</h2><label>Control token</label><input id="token" type="password" autocomplete="off"><div><button onclick="act('/api/buy/stop')">STOP NEW BUYS</button><button onclick="act('/api/buy/start')">START NEW BUYS</button><button onclick="act('/api/trading/resume')">RESUME AFTER SAFETY CHECK</button><button onclick="status()">Refresh status</button></div><pre id="out">Enter token and refresh status.</pre><script>async function call(path,method='GET'){const t=document.getElementById('token').value;const r=await fetch(path,{method,headers:{'Authorization':'Bearer '+t}});const body=await r.text();if(!r.ok)throw new Error(body||r.statusText);return body}async function act(path){try{await call(path,'POST');await status()}catch(e){document.getElementById('out').textContent='ERROR: '+e.message}}async function status(){try{const x=await call('/api/status');document.getElementById('out').textContent=JSON.stringify(JSON.parse(x),null,2)}catch(e){document.getElementById('out').textContent='ERROR: '+e.message}}</script></body></html>`

// package main

// import (
// 	"crypto/subtle"
// 	"encoding/json"
// 	"net/http"
// 	"strings"
// 	"time"
// )

// func startControlServer(addr, token string, manager *TradeManager) {
// 	addr = strings.TrimSpace(addr)
// 	token = strings.TrimSpace(token)

// 	if addr == "" {
// 		addr = "127.0.0.1:8088"
// 	}

// 	if len(token) < 32 {
// 		Log("[CONTROL] Disabled: BOT_CONTROL_TOKEN must contain at least 32 characters")
// 		return
// 	}

// 	mux := http.NewServeMux()

// 	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
// 		if r.URL.Path != "/" || r.Method != http.MethodGet {
// 			http.NotFound(w, r)
// 			return
// 		}

// 		w.Header().Set("Content-Type", "text/html; charset=utf-8")
// 		w.Write([]byte(controlHTML))
// 	})

// 	authorized := func(next http.HandlerFunc) http.HandlerFunc {
// 		return func(w http.ResponseWriter, r *http.Request) {
// 			provided := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")

// 			if provided == "" ||
// 				subtle.ConstantTimeCompare([]byte(provided), []byte(token)) != 1 {
// 				http.Error(w, "Unauthorized", http.StatusUnauthorized)
// 				return
// 			}

// 			next(w, r)
// 		}
// 	}

// 	mux.HandleFunc("/api/status", authorized(func(w http.ResponseWriter, r *http.Request) {
// 		if r.Method != http.MethodGet {
// 			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
// 			return
// 		}

// 		manager.mu.Lock()
// 		status := map[string]interface{}{
// 			"buyEnabled":    manager.buyEnabled,
// 			"tradingHalted": manager.tradingHalted,
// 			"openTrades":    manager.openTrades + manager.pendingBuys,
// 			"dailyLossUSDT": manager.dailyLossUSDT,
// 			"dailyProfitUSDT": manager.dailyProfitUSDT,
// 		}
// 		manager.mu.Unlock()

// 		writeControlJSON(w, status)
// 	}))

// 	mux.HandleFunc("/api/buy/stop", authorized(func(w http.ResponseWriter, r *http.Request) {
// 		if r.Method != http.MethodPost {
// 			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
// 			return
// 		}

// 		manager.SetBuyEnabled(false)
// 		writeControlJSON(w, map[string]interface{}{
// 			"ok":      true,
// 			"message": "New BUY entries stopped",
// 		})
// 	}))

// 	mux.HandleFunc("/api/buy/start", authorized(func(w http.ResponseWriter, r *http.Request) {
// 		if r.Method != http.MethodPost {
// 			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
// 			return
// 		}

// 		manager.SetBuyEnabled(true)
// 		writeControlJSON(w, map[string]interface{}{
// 			"ok":      true,
// 			"message": "BUY enabled; existing safety halts remain active",
// 		})
// 	}))

// 	server := &http.Server{
// 		Addr:              addr,
// 		Handler:           mux,
// 		ReadHeaderTimeout: 5 * time.Second,
// 	}

// 	go func() {
// 		Log("[CONTROL] BUY control panel listening on %s", addr)

// 		if err := server.ListenAndServe(); err != nil &&
// 			err != http.ErrServerClosed {
// 			Log("[CONTROL-ERROR] %v", err)
// 		}
// 	}()
// }

// func writeControlJSON(w http.ResponseWriter, value interface{}) {
// 	w.Header().Set("Content-Type", "application/json")
// 	w.Header().Set("Cache-Control", "no-store")
// 	_ = json.NewEncoder(w).Encode(value)
// }

// const controlHTML = `<!doctype html>
// <html>
// <head>
// <meta name="viewport" content="width=device-width,initial-scale=1">
// <title>Bot BUY Control</title>
// <style>
// body{font-family:Arial,sans-serif;background:#101827;color:#fff;
// display:flex;justify-content:center;align-items:center;min-height:100vh;margin:0}
// .panel{width:360px;max-width:90%;background:#1c293b;padding:25px;
// border-radius:16px}
// h2{margin-top:0}
// input{box-sizing:border-box;width:100%;padding:13px;margin:12px 0;
// border-radius:8px;border:1px solid #526176;background:#101827;color:white}
// button{width:100%;padding:14px;border:0;border-radius:8px;
// font-size:16px;font-weight:bold;margin:7px 0;cursor:pointer}
// .stop{background:#dc3545;color:white}
// .start{background:#16a34a;color:white}
// .refresh{background:#334155;color:white}
// .status{padding:12px;background:#101827;border-radius:8px;margin:12px 0;
// line-height:1.8}
// #message{font-size:13px;color:#cbd5e1;min-height:20px}
// </style>
// </head>
// <body>
// <div class="panel">
// <h2>Binance Bot Control</h2>
// <label>Control Token</label>
// <input id="token" type="password" placeholder="Enter BOT_CONTROL_TOKEN">
// <div class="status" id="status">Status not loaded</div>
// <button class="stop" onclick="action('stop')">STOP NEW BUY</button>
// <button class="start" onclick="action('start')">START BUY</button>
// <button class="refresh" onclick="refreshStatus()">REFRESH STATUS</button>
// <p id="message"></p>
// </div>
// <script>
// async function api(path,method='GET'){
//  const token=document.getElementById('token').value.trim();
//  if(!token) throw new Error('Enter control token first');
//  const response=await fetch(path,{
//   method,
//   headers:{'Authorization':'Bearer '+token}
//  });
//  const data=await response.json().catch(()=>({}));
//  if(!response.ok) throw new Error(data.message||'Request failed: '+response.status);
//  return data;
// }
// async function refreshStatus(){
//  try{
//   const s=await api('/api/status');
//   document.getElementById('status').innerHTML=
//    'BUY: <b>'+(s.buyEnabled?'ENABLED':'STOPPED')+'</b><br>'+
//    'Safety Halt: <b>'+(s.tradingHalted?'YES':'NO')+'</b><br>'+
//    'Open + Pending: '+s.openTrades+'<br>'+
//    'Daily Loss: '+Number(s.dailyLossUSDT).toFixed(4)+' USDT<br>'+
//    'Daily Profit: '+Number(s.dailyProfitUSDT).toFixed(4)+' USDT';
//   document.getElementById('message').textContent='Status updated';
//  }catch(e){
//   document.getElementById('message').textContent=e.message;
//  }
// }
// async function action(which){
//  try{
//   const result=await api('/api/buy/'+which,'POST');
//   document.getElementById('message').textContent=result.message;
//   await refreshStatus();
//  }catch(e){
//   document.getElementById('message').textContent=e.message;
//  }
// }
// </script>
// </body>
// </html>`
