package main

import (
	"context"
	"encoding/json"
	"log"
	"net"
	"net/http"

	// "os"
	"strconv"
	"strings"
	"time"

	"github.com/gorilla/websocket"
)

var (
	cfg             *Config
	tm              *TradeManager
	market          *Market
	liquidityFilter *LiquidityFilter
)

type AggTrade struct {
	Symbol       string
	Price        string
	Qty          string
	EventTime    int64
	IsBuyerMaker bool
}

// Binance aggTrade payloads contain both "e"/"E" and "m"/"M".
// Read exact JSON keys to avoid case-insensitive field collisions.
func (t *AggTrade) UnmarshalJSON(data []byte) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}

	if raw, ok := fields["s"]; ok {
		if err := json.Unmarshal(raw, &t.Symbol); err != nil {
			return err
		}
	}
	if raw, ok := fields["p"]; ok {
		if err := json.Unmarshal(raw, &t.Price); err != nil {
			return err
		}
	}
	if raw, ok := fields["q"]; ok {
		if err := json.Unmarshal(raw, &t.Qty); err != nil {
			return err
		}
	}
	if raw, ok := fields["E"]; ok {
		_ = json.Unmarshal(raw, &t.EventTime)
	}
	if raw, ok := fields["m"]; ok {
		if err := json.Unmarshal(raw, &t.IsBuyerMaker); err != nil {
			return err
		}
	}
	return nil
}

type AggTradeEnvelope struct {
	Stream string          `json:"stream"`
	Data   json.RawMessage `json:"data"`
}

type WSReq struct {
	Method string   `json:"method"`
	Params []string `json:"params"`
	ID     int      `json:"id"`
}

type WSResponse struct {
	Result json.RawMessage `json:"result"`
	ID     int             `json:"id"`
	Code   int             `json:"code"`
	Msg    string          `json:"msg"`
}

type Ticker24HrItem struct {
	Symbol string `json:"symbol"`
}

func main() {
	cfg = loadConfig()

	if cfg.APIKey == "" || cfg.APISecret == "" {
		log.Fatal("Missing BINANCE_API_KEY or BINANCE_SECRET_KEY in .env")
	}

	// if info, err := os.Stat("bot.log"); err == nil {
	// 	if time.Since(info.ModTime()) > 24*time.Hour || info.Size() > 10*1024*1024 {
	// 		_ = os.Remove("bot.log")
	// 	}
	// }

	InitLogger()

	defer CloseLogger()

	Log("Starting Binance Spot Bot [%s - %s] | Quote: %s | History: %dm | Amt: %.2f",
		cfg.ServerName, cfg.ServerRegion, cfg.QuoteCurrency, cfg.HistoryMinutes, cfg.AmountPerTrade)

	tm = NewTradeManager(cfg)
	defer tm.Close()
	market = NewMarket(cfg, tm)

	tm.SyncServerTime()
	tm.LoadExchangeFilters()

	liquidityFilter = NewLiquidityFilter(cfg)

	startControlServer(cfg.ControlAddr, cfg.ControlToken, tm)
	if tm.IsHalted() {
		Log("[STARTUP] Trading manager is halted; market data will still be monitored")
	}

	go scannerLoop()
	streamMarketData()
}

func scannerLoop() {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()

	sec10Counter := 0
	minCounter := 0
	syncCounter := 0

	for range ticker.C {
		tm.CheckDailyReset()

		sec10Counter++
		minCounter++
		syncCounter++

		if syncCounter >= 900 {
			go tm.SyncServerTime()
			syncCounter = 0
		}

		market.ManagePositionsFallback()

		warmupNeed := int64(600)
		if int64(cfg.HistoryMinutes*60) < warmupNeed {
			warmupNeed = int64(cfg.HistoryMinutes * 60)
		}

		market.mu.Lock()

		warmupSeconds := market.WarmupSeconds

		if warmupSeconds < warmupNeed {
			market.WarmupSeconds++
			warmupSeconds = market.WarmupSeconds
		}

		market.mu.Unlock()

		if warmupSeconds < warmupNeed {

			if minCounter >= 60 {
				market.mu.Lock()

				for _, cs := range market.coins {
					bucket := MinuteBucket{
						VolUSDT:    cs.CurMinVol,
						BuyVolUSDT: cs.CurMinBuyVol,
						Trades:     cs.CurMinTrades,
						ClosePrice: cs.LastPrice,
					}

					if len(cs.History) >= cfg.HistoryMinutes {
						cs.History = append(cs.History[1:], bucket)
					} else {
						cs.History = append(cs.History, bucket)
					}

					cs.CurMinVol = 0
					cs.CurMinBuyVol = 0
					cs.CurMinTrades = 0
					cs.CurMinStartP = cs.LastPrice
				}

				coinCount := len(market.coins)

				market.mu.Unlock()

				Log("[ALIVE] Warmup %d/%d sec | Coins: %d | Building history...",
					warmupSeconds, warmupNeed, coinCount)

				minCounter = 0
			}

			// Correct 10-second buyer sampling during warmup.
			if sec10Counter >= 10 {
				market.mu.Lock()

				for _, cs := range market.coins {

					// Only record a sample when real 10-second volume exists.
					if cs.Sec10Vol > 0 {
						inst := (cs.Sec10BuyVol / cs.Sec10Vol) * 100

						cs.BuyerHistory = append(cs.BuyerHistory, inst)

						maxBuyerSamples := (cfg.BuyerSmoothSec + 9) / 10
						if maxBuyerSamples < 1 {
							maxBuyerSamples = 1
						}

						if len(cs.BuyerHistory) > maxBuyerSamples {
							cs.BuyerHistory = cs.BuyerHistory[len(cs.BuyerHistory)-maxBuyerSamples:]
						}
					}

					// Reset only after calculating the actual buyer percentage.
					cs.Sec10Vol = 0
					cs.Sec10BuyVol = 0
					cs.Sec10Trades = 0
					cs.Sec10StartP = cs.LastPrice
				}

				market.mu.Unlock()

				sec10Counter = 0
			}

			continue
		}

		// Correct 10-second buyer sampling during live operation.
		if sec10Counter >= 10 {
			market.mu.Lock()

			for _, cs := range market.coins {

				// Calculate using the actual last 10 seconds,
				// not the cumulative current-minute volume.
				if cs.Sec10Vol > 0 {
					inst := (cs.Sec10BuyVol / cs.Sec10Vol) * 100

					cs.BuyerHistory = append(cs.BuyerHistory, inst)

					maxBuyerSamples := (cfg.BuyerSmoothSec + 9) / 10
					if maxBuyerSamples < 1 {
						maxBuyerSamples = 1
					}

					if len(cs.BuyerHistory) > maxBuyerSamples {
						cs.BuyerHistory = cs.BuyerHistory[len(cs.BuyerHistory)-maxBuyerSamples:]
					}
				}

				// Reset after sampling.
				cs.Sec10Vol = 0
				cs.Sec10BuyVol = 0
				cs.Sec10Trades = 0
				cs.Sec10StartP = cs.LastPrice
			}

			market.mu.Unlock()

			sec10Counter = 0
		}

		if minCounter >= 60 {
			market.mu.RLock()

			coinsCopy := make([]*CoinState, 0, len(market.coins))
			for _, cs := range market.coins {
				coinsCopy = append(coinsCopy, cs)
			}

			market.mu.RUnlock()

			Log("[ALIVE] Live | Coins: %d | Open Trades: %d | Halted: %v",
				len(coinsCopy), tm.OpenCount(), tm.IsHalted())

			for _, cs := range coinsCopy {

				if !tm.IsHalted() && tm.OpenCount() < cfg.MaxOpenTrades {
					market.CheckEntryLate(cs)
				}

				market.mu.Lock()

				bucket := MinuteBucket{
					VolUSDT:    cs.CurMinVol,
					BuyVolUSDT: cs.CurMinBuyVol,
					Trades:     cs.CurMinTrades,
					ClosePrice: cs.LastPrice,
				}

				if len(cs.History) >= cfg.HistoryMinutes {
					cs.History = append(cs.History[1:], bucket)
				} else {
					cs.History = append(cs.History, bucket)
				}

				cs.CurMinVol = 0
				cs.CurMinBuyVol = 0
				cs.CurMinTrades = 0
				cs.CurMinStartP = cs.LastPrice

				market.mu.Unlock()
			}

			minCounter = 0
		}
	}
}

func baseWSStreamURL(raw string) string {
	clean := strings.TrimRight(strings.TrimSpace(raw), "/")

	if clean == "" {
		return ""
	}

	if strings.HasSuffix(clean, "/stream") || strings.HasSuffix(clean, "/ws") {
		return clean
	}

	return clean + "/ws"
}

func fetchLiveQuoteSymbols(quote string) []string {
	q := strings.ToUpper(strings.TrimSpace(quote))

	if q == "" {
		q = "USDT"
	}

	base := strings.TrimRight(cfg.BaseURL, "/")

	if base == "" {
		base = "https://api.binance.com"
	}

	client := &http.Client{
		Timeout: 15 * time.Second,
		Transport: &http.Transport{
			ForceAttemptHTTP2: false,
		},
	}

	resp, err := client.Get(base + "/api/v3/ticker/24hr")
	if err != nil {
		Log("[WS-SYMBOLS] REST symbol fetch failed: %v", err)
		return nil
	}

	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		Log("[WS-SYMBOLS] REST symbol fetch returned HTTP %d", resp.StatusCode)
		return nil
	}

	var items []Ticker24HrItem

	if err := json.NewDecoder(resp.Body).Decode(&items); err != nil {
		Log("[WS-SYMBOLS] REST symbol decode failed: %v", err)
		return nil
	}

	syms := make([]string, 0, len(items))
	seen := make(map[string]bool, len(items))

	for _, item := range items {
		s := strings.ToUpper(strings.TrimSpace(item.Symbol))

		if s != "" && strings.HasSuffix(s, q) && !seen[s] {
			seen[s] = true
			syms = append(syms, s)
		}
	}

	return syms
}

// func buildAllSpotAggStreams() []string {
// 	tm.mu.Lock()

// 	syms := make([]string, 0, len(tm.filters))

// 	for symbol := range tm.filters {
// 		syms = append(syms, symbol)
// 	}

// 	tm.mu.Unlock()

// 	if len(syms) == 0 {
// 		syms = fetchLiveQuoteSymbols(cfg.QuoteCurrency)
// 	}

// 	streams := make([]string, 0, len(syms))
// 	seen := make(map[string]bool, len(syms))

// 	for _, symbol := range syms {
// 		s := strings.ToLower(strings.TrimSpace(symbol))

// 		if s == "" {
// 			continue
// 		}

// 		stream := s + "@aggTrade"

// 		if !seen[stream] {
// 			seen[stream] = true
// 			streams = append(streams, stream)
// 		}
// 	}

//		return streams
//	}
func buildAllSpotAggStreams() []string {
	if liquidityFilter == nil {
		Log("[LIQUIDITY] Filter not initialized; refusing unfiltered subscriptions")
		return nil
	}

	syms, err := liquidityFilter.Symbols()
	if err != nil {
		Log("[LIQUIDITY] Symbol filtering failed: %v", err)
		return nil
	}

	streams := make([]string, 0, len(syms))
	seen := make(map[string]bool, len(syms))

	for _, symbol := range syms {
		s := strings.ToLower(strings.TrimSpace(symbol))

		if s == "" {
			continue
		}

		stream := s + "@aggTrade"

		if !seen[stream] {
			seen[stream] = true
			streams = append(streams, stream)
		}
	}

	Log("[LIQUIDITY] WebSocket subscriptions prepared: %d symbols", len(streams))

	return streams
}

func sendJSONSubscribe(conn *websocket.Conn, params []string, id int) error {
	if len(params) == 0 {
		return nil
	}

	payload := WSReq{
		Method: "SUBSCRIBE",
		Params: params,
		ID:     id,
	}

	_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))

	return conn.WriteJSON(payload)
}

func sendJSONUnsubscribe(conn *websocket.Conn, params []string, id int) error {
	if len(params) == 0 {
		return nil
	}
	payload := WSReq{Method: "UNSUBSCRIBE", Params: params, ID: id}
	_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	return conn.WriteJSON(payload)
}

// refreshLiveSubscriptions updates the active aggTrade subscriptions without
// reconnecting the socket. Only one goroutine writes JSON subscription frames.
func refreshLiveSubscriptions(conn *websocket.Conn, done <-chan struct{}, initial []string) {
	interval := time.Duration(cfg.LiquidityRefreshSec) * time.Second
	if interval < 10*time.Second {
		interval = 30 * time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	active := make(map[string]bool, len(initial))
	for _, stream := range initial {
		active[stream] = true
	}
	requestID := 100000

	for {
		select {
		case <-done:
			return
		case <-ticker.C:
			latest := buildAllSpotAggStreams()
			if len(latest) == 0 {
				Log("[LIQUIDITY-WS] Refresh returned no eligible symbols; keeping current subscriptions")
				continue
			}
			desired := make(map[string]bool, len(latest))
			var add, remove []string
			for _, stream := range latest {
				desired[stream] = true
				if !active[stream] {
					add = append(add, stream)
				}
			}
			for stream := range active {
				if !desired[stream] {
					remove = append(remove, stream)
				}
			}
			const batchSize = 200
			failed := false
			for start := 0; start < len(remove); start += batchSize {
				end := start + batchSize
				if end > len(remove) {
					end = len(remove)
				}
				if err := sendJSONUnsubscribe(conn, remove[start:end], requestID); err != nil {
					Log("[LIQUIDITY-WS] UNSUBSCRIBE failed: %v", err)
					failed = true
					break
				}
				requestID++
			}
			if failed {
				continue
			}
			for start := 0; start < len(add); start += batchSize {
				end := start + batchSize
				if end > len(add) {
					end = len(add)
				}
				if err := sendJSONSubscribe(conn, add[start:end], requestID); err != nil {
					Log("[LIQUIDITY-WS] SUBSCRIBE failed: %v", err)
					failed = true
					break
				}
				requestID++
			}
			if failed {
				continue
			}
			active = desired
			if len(add) > 0 || len(remove) > 0 {
				Log("[LIQUIDITY-WS] Live subscriptions refreshed | Added=%d Removed=%d Active=%d", len(add), len(remove), len(active))
			}
		}
	}
}

func parseTradesFromPayload(msg []byte) []AggTrade {
	trimmed := strings.TrimSpace(string(msg))

	if trimmed == "" {
		return nil
	}

	if strings.HasPrefix(trimmed, "[") {
		var trades []AggTrade

		if err := json.Unmarshal(msg, &trades); err == nil {
			return trades
		}

		return nil
	}

	var envelope AggTradeEnvelope

	if err := json.Unmarshal(msg, &envelope); err == nil && len(envelope.Data) > 0 {
		data := strings.TrimSpace(string(envelope.Data))

		if strings.HasPrefix(data, "[") {
			var trades []AggTrade

			if json.Unmarshal(envelope.Data, &trades) == nil {
				return trades
			}

		} else if strings.HasPrefix(data, "{") {
			var trade AggTrade

			if json.Unmarshal(envelope.Data, &trade) == nil && trade.Symbol != "" {
				return []AggTrade{trade}
			}
		}
	}

	var trade AggTrade

	if err := json.Unmarshal(msg, &trade); err == nil && trade.Symbol != "" {
		return []AggTrade{trade}
	}

	return nil
}

func logWSControlMessage(msg []byte) bool {
	var response WSResponse

	if err := json.Unmarshal(msg, &response); err != nil {
		return false
	}

	// A subscription acknowledgement has an ID and result:null.
	if response.ID != 0 && (len(response.Result) > 0 || response.Code != 0 || response.Msg != "") {

		if response.Code != 0 {
			Log("[WS-ACK] Subscription request id=%d failed | code=%d | message=%s",
				response.ID, response.Code, response.Msg)
		} else {
			Log("[WS-ACK] Subscription request id=%d acknowledged", response.ID)
		}

		return true
	}

	return false
}

func streamMarketData() {
	bases := make([]string, 0, 5)
	seen := make(map[string]bool)

	addBase := func(raw string) {
		u := baseWSStreamURL(raw)

		if u != "" && !seen[u] {
			seen[u] = true
			bases = append(bases, u)
		}
	}

	addBase(cfg.WSURL)
	addBase(cfg.WSURLBackup)
	addBase("wss://stream.binance.com:9443/ws")
	addBase("wss://stream.binance.com:443/ws")
	addBase("wss://data-stream.binance.vision/ws")

	if len(bases) == 0 {
		log.Fatal("No Binance WebSocket URL configured")
	}

	baseIndex := 0

	ipv4Dialer := &net.Dialer{
		Timeout:   8 * time.Second,
		KeepAlive: 30 * time.Second,
	}

	for {
		wsBase := bases[baseIndex%len(bases)]
		baseIndex++

		dialer := *websocket.DefaultDialer
		dialer.HandshakeTimeout = 10 * time.Second

		dialer.NetDialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
			return ipv4Dialer.DialContext(ctx, "tcp4", addr)
		}

		conn, response, err := dialer.Dial(wsBase, nil)

		if err != nil {
			if response != nil {
				Log("[WS-DIAL] Failed %s | HTTP status: %s | error: %v",
					wsBase, response.Status, err)
			} else {
				Log("[WS-DIAL] Failed %s | error: %v", wsBase, err)
			}

			time.Sleep(time.Duration(cfg.WSReconnectMs) * time.Millisecond)
			continue
		}

		Log("[WS-CONNECT] Connected: %s", wsBase)

		_ = conn.SetReadDeadline(time.Now().Add(time.Duration(cfg.WSPingSec*2+15) * time.Second))

		conn.SetPongHandler(func(string) error {
			return conn.SetReadDeadline(time.Now().Add(time.Duration(cfg.WSPingSec*2+15) * time.Second))
		})

		streams := buildAllSpotAggStreams()

		if len(streams) == 0 {
			Log("[WS-SUB] No eligible symbols found; closing connection and retrying")
			_ = conn.Close()
			time.Sleep(5 * time.Second)
			continue
		}

		const batchSize = 200

		requestID := 1
		subscribeFailed := false

		for start := 0; start < len(streams); start += batchSize {
			end := start + batchSize

			if end > len(streams) {
				end = len(streams)
			}

			if err := sendJSONSubscribe(conn, streams[start:end], requestID); err != nil {
				Log("[WS-SUB] Send failed for request id=%d: %v", requestID, err)
				subscribeFailed = true
				break
			}

			Log("[WS-SUB] Sent request id=%d with %d streams", requestID, end-start)

			requestID++

			time.Sleep(150 * time.Millisecond)
		}

		if subscribeFailed {
			_ = conn.Close()
			time.Sleep(time.Duration(cfg.WSReconnectMs) * time.Millisecond)
			continue
		}

		Log("[WS-SUB] Requested %d Spot %s aggTrade streams",
			len(streams), cfg.QuoteCurrency)

		done := make(chan struct{})
		go refreshLiveSubscriptions(conn, done, streams)

		pingInterval := time.Duration(cfg.WSPingSec) * time.Second

		if pingInterval < 5*time.Second {
			pingInterval = 30 * time.Second
		}

		go func(c *websocket.Conn) {
			ticker := time.NewTicker(pingInterval)
			defer ticker.Stop()

			for {
				select {
				case <-done:
					return

				case <-ticker.C:
					if err := c.WriteControl(
						websocket.PingMessage,
						[]byte("ping"),
						time.Now().Add(5*time.Second),
					); err != nil {
						return
					}
				}
			}
		}(conn)

		// Reconnect if no actual trades arrive for 60 seconds.
		// Subscription ACK frames do not count as market-data activity.
		silentTimer := time.AfterFunc(60*time.Second, func() {
			Log("[WS-SILENT] No aggTrade events for 60 seconds on %s; reconnecting", wsBase)
			_ = conn.Close()
		})

		frameCount := 0
		tradeTickCount := 0
		ackCount := 0
		firstTradeLogged := false

		for {
			_, message, readErr := conn.ReadMessage()

			if readErr != nil {
				Log("[WS-READ] Connection ended: %v", readErr)
				break
			}

			frameCount++

			_ = conn.SetReadDeadline(time.Now().Add(time.Duration(cfg.WSPingSec*2+15) * time.Second))

			if logWSControlMessage(message) {
				ackCount++
				continue
			}

			trades := parseTradesFromPayload(message)

			if len(trades) == 0 {
				if frameCount <= 5 {
					preview := string(message)

					if len(preview) > 180 {
						preview = preview[:180] + "..."
					}

					Log("[WS-OTHER] Ignored non-trade frame: %s", preview)
				}

				continue
			}

			nowMs := time.Now().UnixMilli()
			validInFrame := 0

			for _, trade := range trades {
				symbol := strings.ToUpper(strings.TrimSpace(trade.Symbol))

				if symbol == "" || !tm.IsValidSymbol(symbol) {
					continue
				}

				price, priceErr := strconv.ParseFloat(trade.Price, 64)
				qty, qtyErr := strconv.ParseFloat(trade.Qty, 64)

				if priceErr != nil || qtyErr != nil || price <= 0 || qty <= 0 {
					continue
				}

				validInFrame++
				tradeTickCount++

				// Buyer is taker when m=false; m=true means buyer was maker.
				market.OnTradeTick(symbol, price, qty, !trade.IsBuyerMaker, nowMs)
			}

			if validInFrame > 0 {
				silentTimer.Reset(60 * time.Second)

				if !firstTradeLogged {
					firstTradeLogged = true

					market.mu.RLock()
					activeCoins := len(market.coins)
					market.mu.RUnlock()

					Log("[WS-PROOF] First real market trades received | FrameTrades=%d | ActiveCoins=%d",
						validInFrame, activeCoins)
				}

				if tradeTickCount%2500 < validInFrame {
					market.mu.RLock()
					activeCoins := len(market.coins)
					market.mu.RUnlock()

					Log("[WS-LIVE] Frames=%d | Ticks=%d | ACKs=%d | ActiveCoins=%d",
						frameCount, tradeTickCount, ackCount, activeCoins)
				}
			}
		}

		silentTimer.Stop()
		close(done)

		_ = conn.Close()

		if tradeTickCount == 0 {
			Log("[WS-RETRY] Socket received %d frames and %d subscription ACKs, but zero valid aggTrade ticks",
				frameCount, ackCount)
		} else {
			Log("[WS-RETRY] Socket closed after %d frames and %d trade ticks",
				frameCount, tradeTickCount)
		}

		time.Sleep(time.Duration(cfg.WSReconnectMs) * time.Millisecond)
	}
}

// package main

// import (
// 	"context"
// 	"encoding/json"
// 	"log"
// 	"net"
// 	"net/http"
// 	"os"
// 	"strconv"
// 	"strings"
// 	"time"

// 	"github.com/gorilla/websocket"
// )

// var (
// 	cfg    *Config
// 	tm     *TradeManager
// 	market *Market
// 	liquidityFilter *LiquidityFilter
// )

// type AggTrade struct {
// 	Symbol       string
// 	Price        string
// 	Qty          string
// 	EventTime    int64
// 	IsBuyerMaker bool
// }

// // Binance aggTrade payloads contain both "e"/"E" and "m"/"M".
// // Read exact JSON keys to avoid case-insensitive field collisions.
// func (t *AggTrade) UnmarshalJSON(data []byte) error {
// 	var fields map[string]json.RawMessage
// 	if err := json.Unmarshal(data, &fields); err != nil {
// 		return err
// 	}

// 	if raw, ok := fields["s"]; ok {
// 		if err := json.Unmarshal(raw, &t.Symbol); err != nil {
// 			return err
// 		}
// 	}
// 	if raw, ok := fields["p"]; ok {
// 		if err := json.Unmarshal(raw, &t.Price); err != nil {
// 			return err
// 		}
// 	}
// 	if raw, ok := fields["q"]; ok {
// 		if err := json.Unmarshal(raw, &t.Qty); err != nil {
// 			return err
// 		}
// 	}
// 	if raw, ok := fields["E"]; ok {
// 		_ = json.Unmarshal(raw, &t.EventTime)
// 	}
// 	if raw, ok := fields["m"]; ok {
// 		if err := json.Unmarshal(raw, &t.IsBuyerMaker); err != nil {
// 			return err
// 		}
// 	}
// 	return nil
// }

// type AggTradeEnvelope struct {
// 	Stream string          `json:"stream"`
// 	Data   json.RawMessage `json:"data"`
// }

// type WSReq struct {
// 	Method string   `json:"method"`
// 	Params []string `json:"params"`
// 	ID     int      `json:"id"`
// }

// type WSResponse struct {
// 	Result json.RawMessage `json:"result"`
// 	ID     int             `json:"id"`
// 	Code   int             `json:"code"`
// 	Msg    string          `json:"msg"`
// }

// type Ticker24HrItem struct {
// 	Symbol string `json:"symbol"`
// }

// func main() {
// 	cfg = loadConfig()

// 	if cfg.APIKey == "" || cfg.APISecret == "" {
// 		log.Fatal("Missing BINANCE_API_KEY or BINANCE_SECRET_KEY in .env")
// 	}

// 	if info, err := os.Stat("bot.log"); err == nil {
// 		if time.Since(info.ModTime()) > 24*time.Hour || info.Size() > 10*1024*1024 {
// 			_ = os.Remove("bot.log")
// 		}
// 	}

// 	InitLogger()

// 	defer CloseLogger()

// 	Log("Starting Binance Spot Bot [%s - %s] | Quote: %s | History: %dm | Amt: %.2f",
// 		cfg.ServerName, cfg.ServerRegion, cfg.QuoteCurrency, cfg.HistoryMinutes, cfg.AmountPerTrade)

// 	tm = NewTradeManager(cfg)
// 	defer tm.Close()
// 	market = NewMarket(cfg, tm)

// 	tm.SyncServerTime()
// 	tm.LoadExchangeFilters()

// 	liquidityFilter = NewLiquidityFilter(cfg)

// go startControlServer(cfg.ControlAddr, cfg.ControlToken, tm)
// 	if tm.IsHalted() {
// 		Log("[STARTUP] Trading manager is halted; market data will still be monitored")
// 	}

// 	go scannerLoop()
// 	streamMarketData()
// }

// func scannerLoop() {
// 	ticker := time.NewTicker(time.Second)
// 	defer ticker.Stop()

// 	sec10Counter := 0
// 	minCounter := 0
// 	syncCounter := 0

// 	for range ticker.C {
// 		tm.CheckDailyReset()

// 		sec10Counter++
// 		minCounter++
// 		syncCounter++

// 		if syncCounter >= 900 {
// 			go tm.SyncServerTime()
// 			syncCounter = 0
// 		}

// 		market.ManagePositionsFallback()

// 		warmupNeed := int64(600)
// 		if int64(cfg.HistoryMinutes*60) < warmupNeed {
// 			warmupNeed = int64(cfg.HistoryMinutes * 60)
// 		}

// 		market.mu.Lock()

// 		warmupSeconds := market.WarmupSeconds

// 		if warmupSeconds < warmupNeed {
// 			market.WarmupSeconds++
// 			warmupSeconds = market.WarmupSeconds
// 		}

// 		market.mu.Unlock()

// 		if warmupSeconds < warmupNeed {

// 			if minCounter >= 60 {
// 				market.mu.Lock()

// 				for _, cs := range market.coins {
// 					bucket := MinuteBucket{
// 						VolUSDT:    cs.CurMinVol,
// 						BuyVolUSDT: cs.CurMinBuyVol,
// 						Trades:     cs.CurMinTrades,
// 						ClosePrice: cs.LastPrice,
// 					}

// 					if len(cs.History) >= cfg.HistoryMinutes {
// 						cs.History = append(cs.History[1:], bucket)
// 					} else {
// 						cs.History = append(cs.History, bucket)
// 					}

// 					cs.CurMinVol = 0
// 					cs.CurMinBuyVol = 0
// 					cs.CurMinTrades = 0
// 					cs.CurMinStartP = cs.LastPrice
// 				}

// 				coinCount := len(market.coins)

// 				market.mu.Unlock()

// 				Log("[ALIVE] Warmup %d/%d sec | Coins: %d | Building history...",
// 					warmupSeconds, warmupNeed, coinCount)

// 				minCounter = 0
// 			}

// 			// Correct 10-second buyer sampling during warmup.
// 			if sec10Counter >= 10 {
// 				market.mu.Lock()

// 				for _, cs := range market.coins {

// 					// Only record a sample when real 10-second volume exists.
// 					if cs.Sec10Vol > 0 {
// 						inst := (cs.Sec10BuyVol / cs.Sec10Vol) * 100

// 						cs.BuyerHistory = append(cs.BuyerHistory, inst)

// 						maxBuyerSamples := (cfg.BuyerSmoothSec + 9) / 10
// 						if maxBuyerSamples < 1 {
// 							maxBuyerSamples = 1
// 						}

// 						if len(cs.BuyerHistory) > maxBuyerSamples {
// 							cs.BuyerHistory = cs.BuyerHistory[len(cs.BuyerHistory)-maxBuyerSamples:]
// 						}
// 					}

// 					// Reset only after calculating the actual buyer percentage.
// 					cs.Sec10Vol = 0
// 					cs.Sec10BuyVol = 0
// 					cs.Sec10Trades = 0
// 					cs.Sec10StartP = cs.LastPrice
// 				}

// 				market.mu.Unlock()

// 				sec10Counter = 0
// 			}

// 			continue
// 		}

// 		// Correct 10-second buyer sampling during live operation.
// 		if sec10Counter >= 10 {
// 			market.mu.Lock()

// 			for _, cs := range market.coins {

// 				// Calculate using the actual last 10 seconds,
// 				// not the cumulative current-minute volume.
// 				if cs.Sec10Vol > 0 {
// 					inst := (cs.Sec10BuyVol / cs.Sec10Vol) * 100

// 					cs.BuyerHistory = append(cs.BuyerHistory, inst)

// 					maxBuyerSamples := (cfg.BuyerSmoothSec + 9) / 10
// 					if maxBuyerSamples < 1 {
// 						maxBuyerSamples = 1
// 					}

// 					if len(cs.BuyerHistory) > maxBuyerSamples {
// 						cs.BuyerHistory = cs.BuyerHistory[len(cs.BuyerHistory)-maxBuyerSamples:]
// 					}
// 				}

// 				// Reset after sampling.
// 				cs.Sec10Vol = 0
// 				cs.Sec10BuyVol = 0
// 				cs.Sec10Trades = 0
// 				cs.Sec10StartP = cs.LastPrice
// 			}

// 			market.mu.Unlock()

// 			sec10Counter = 0
// 		}

// 		if minCounter >= 60 {
// 			market.mu.RLock()

// 			coinsCopy := make([]*CoinState, 0, len(market.coins))
// 			for _, cs := range market.coins {
// 				coinsCopy = append(coinsCopy, cs)
// 			}

// 			market.mu.RUnlock()

// 			Log("[ALIVE] Live | Coins: %d | Open Trades: %d | Halted: %v",
// 				len(coinsCopy), tm.OpenCount(), tm.IsHalted())

// 			for _, cs := range coinsCopy {

// 				if !tm.IsHalted() && tm.OpenCount() < cfg.MaxOpenTrades {
// 					market.CheckEntryLate(cs)
// 				}

// 				market.mu.Lock()

// 				bucket := MinuteBucket{
// 					VolUSDT:    cs.CurMinVol,
// 					BuyVolUSDT: cs.CurMinBuyVol,
// 					Trades:     cs.CurMinTrades,
// 					ClosePrice: cs.LastPrice,
// 				}

// 				if len(cs.History) >= cfg.HistoryMinutes {
// 					cs.History = append(cs.History[1:], bucket)
// 				} else {
// 					cs.History = append(cs.History, bucket)
// 				}

// 				cs.CurMinVol = 0
// 				cs.CurMinBuyVol = 0
// 				cs.CurMinTrades = 0
// 				cs.CurMinStartP = cs.LastPrice

// 				market.mu.Unlock()
// 			}

// 			minCounter = 0
// 		}
// 	}
// }

// func baseWSStreamURL(raw string) string {
// 	clean := strings.TrimRight(strings.TrimSpace(raw), "/")

// 	if clean == "" {
// 		return ""
// 	}

// 	if strings.HasSuffix(clean, "/stream") || strings.HasSuffix(clean, "/ws") {
// 		return clean
// 	}

// 	return clean + "/ws"
// }

// func fetchLiveQuoteSymbols(quote string) []string {
// 	q := strings.ToUpper(strings.TrimSpace(quote))

// 	if q == "" {
// 		q = "USDT"
// 	}

// 	base := strings.TrimRight(cfg.BaseURL, "/")

// 	if base == "" {
// 		base = "https://api.binance.com"
// 	}

// 	client := &http.Client{
// 		Timeout: 15 * time.Second,
// 		Transport: &http.Transport{
// 			ForceAttemptHTTP2: false,
// 		},
// 	}

// 	resp, err := client.Get(base + "/api/v3/ticker/24hr")
// 	if err != nil {
// 		Log("[WS-SYMBOLS] REST symbol fetch failed: %v", err)
// 		return nil
// 	}

// 	defer resp.Body.Close()

// 	if resp.StatusCode != http.StatusOK {
// 		Log("[WS-SYMBOLS] REST symbol fetch returned HTTP %d", resp.StatusCode)
// 		return nil
// 	}

// 	var items []Ticker24HrItem

// 	if err := json.NewDecoder(resp.Body).Decode(&items); err != nil {
// 		Log("[WS-SYMBOLS] REST symbol decode failed: %v", err)
// 		return nil
// 	}

// 	syms := make([]string, 0, len(items))
// 	seen := make(map[string]bool, len(items))

// 	for _, item := range items {
// 		s := strings.ToUpper(strings.TrimSpace(item.Symbol))

// 		if s != "" && strings.HasSuffix(s, q) && !seen[s] {
// 			seen[s] = true
// 			syms = append(syms, s)
// 		}
// 	}

// 	return syms
// }

// // func buildAllSpotAggStreams() []string {
// // 	tm.mu.Lock()

// // 	syms := make([]string, 0, len(tm.filters))

// // 	for symbol := range tm.filters {
// // 		syms = append(syms, symbol)
// // 	}

// // 	tm.mu.Unlock()

// // 	if len(syms) == 0 {
// // 		syms = fetchLiveQuoteSymbols(cfg.QuoteCurrency)
// // 	}

// // 	streams := make([]string, 0, len(syms))
// // 	seen := make(map[string]bool, len(syms))

// // 	for _, symbol := range syms {
// // 		s := strings.ToLower(strings.TrimSpace(symbol))

// // 		if s == "" {
// // 			continue
// // 		}

// // 		stream := s + "@aggTrade"

// // 		if !seen[stream] {
// // 			seen[stream] = true
// // 			streams = append(streams, stream)
// // 		}
// // 	}

// // 	return streams
// // }
// func buildAllSpotAggStreams() []string {
//     if liquidityFilter == nil {
//         Log("[LIQUIDITY] Filter not initialized; refusing unfiltered subscriptions")
//         return nil
//     }

//     syms, err := liquidityFilter.Symbols()
//     if err != nil {
//         Log("[LIQUIDITY] Symbol filtering failed: %v", err)
//         return nil
//     }

//     streams := make([]string, 0, len(syms))
//     seen := make(map[string]bool, len(syms))

//     for _, symbol := range syms {
//         s := strings.ToLower(strings.TrimSpace(symbol))

//         if s == "" {
//             continue
//         }

//         stream := s + "@aggTrade"

//         if !seen[stream] {
//             seen[stream] = true
//             streams = append(streams, stream)
//         }
//     }

//     Log("[LIQUIDITY] WebSocket subscriptions prepared: %d symbols", len(streams))

//     return streams
// }

// func sendJSONSubscribe(conn *websocket.Conn, params []string, id int) error {
// 	if len(params) == 0 {
// 		return nil
// 	}

// 	payload := WSReq{
// 		Method: "SUBSCRIBE",
// 		Params: params,
// 		ID:     id,
// 	}

// 	_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))

// 	return conn.WriteJSON(payload)
// }

// func parseTradesFromPayload(msg []byte) []AggTrade {
// 	trimmed := strings.TrimSpace(string(msg))

// 	if trimmed == "" {
// 		return nil
// 	}

// 	if strings.HasPrefix(trimmed, "[") {
// 		var trades []AggTrade

// 		if err := json.Unmarshal(msg, &trades); err == nil {
// 			return trades
// 		}

// 		return nil
// 	}

// 	var envelope AggTradeEnvelope

// 	if err := json.Unmarshal(msg, &envelope); err == nil && len(envelope.Data) > 0 {
// 		data := strings.TrimSpace(string(envelope.Data))

// 		if strings.HasPrefix(data, "[") {
// 			var trades []AggTrade

// 			if json.Unmarshal(envelope.Data, &trades) == nil {
// 				return trades
// 			}

// 		} else if strings.HasPrefix(data, "{") {
// 			var trade AggTrade

// 			if json.Unmarshal(envelope.Data, &trade) == nil && trade.Symbol != "" {
// 				return []AggTrade{trade}
// 			}
// 		}
// 	}

// 	var trade AggTrade

// 	if err := json.Unmarshal(msg, &trade); err == nil && trade.Symbol != "" {
// 		return []AggTrade{trade}
// 	}

// 	return nil
// }

// func logWSControlMessage(msg []byte) bool {
// 	var response WSResponse

// 	if err := json.Unmarshal(msg, &response); err != nil {
// 		return false
// 	}

// 	// A subscription acknowledgement has an ID and result:null.
// 	if response.ID != 0 && (len(response.Result) > 0 || response.Code != 0 || response.Msg != "") {

// 		if response.Code != 0 {
// 			Log("[WS-ACK] Subscription request id=%d failed | code=%d | message=%s",
// 				response.ID, response.Code, response.Msg)
// 		} else {
// 			Log("[WS-ACK] Subscription request id=%d acknowledged", response.ID)
// 		}

// 		return true
// 	}

// 	return false
// }

// func streamMarketData() {
// 	bases := make([]string, 0, 5)
// 	seen := make(map[string]bool)

// 	addBase := func(raw string) {
// 		u := baseWSStreamURL(raw)

// 		if u != "" && !seen[u] {
// 			seen[u] = true
// 			bases = append(bases, u)
// 		}
// 	}

// 	addBase(cfg.WSURL)
// 	addBase(cfg.WSURLBackup)
// 	addBase("wss://stream.binance.com:9443/ws")
// 	addBase("wss://stream.binance.com:443/ws")
// 	addBase("wss://data-stream.binance.vision/ws")

// 	if len(bases) == 0 {
// 		log.Fatal("No Binance WebSocket URL configured")
// 	}

// 	baseIndex := 0

// 	ipv4Dialer := &net.Dialer{
// 		Timeout:   8 * time.Second,
// 		KeepAlive: 30 * time.Second,
// 	}

// 	for {
// 		wsBase := bases[baseIndex%len(bases)]
// 		baseIndex++

// 		dialer := *websocket.DefaultDialer
// 		dialer.HandshakeTimeout = 10 * time.Second

// 		dialer.NetDialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
// 			return ipv4Dialer.DialContext(ctx, "tcp4", addr)
// 		}

// 		conn, response, err := dialer.Dial(wsBase, nil)

// 		if err != nil {
// 			if response != nil {
// 				Log("[WS-DIAL] Failed %s | HTTP status: %s | error: %v",
// 					wsBase, response.Status, err)
// 			} else {
// 				Log("[WS-DIAL] Failed %s | error: %v", wsBase, err)
// 			}

// 			time.Sleep(time.Duration(cfg.WSReconnectMs) * time.Millisecond)
// 			continue
// 		}

// 		Log("[WS-CONNECT] Connected: %s", wsBase)

// 		_ = conn.SetReadDeadline(time.Now().Add(time.Duration(cfg.WSPingSec*2+15) * time.Second))

// 		conn.SetPongHandler(func(string) error {
// 			return conn.SetReadDeadline(time.Now().Add(time.Duration(cfg.WSPingSec*2+15) * time.Second))
// 		})

// 		streams := buildAllSpotAggStreams()

// 		if len(streams) == 0 {
// 			Log("[WS-SUB] No eligible symbols found; closing connection and retrying")
// 			_ = conn.Close()
// 			time.Sleep(5 * time.Second)
// 			continue
// 		}

// 		const batchSize = 200

// 		requestID := 1
// 		subscribeFailed := false

// 		for start := 0; start < len(streams); start += batchSize {
// 			end := start + batchSize

// 			if end > len(streams) {
// 				end = len(streams)
// 			}

// 			if err := sendJSONSubscribe(conn, streams[start:end], requestID); err != nil {
// 				Log("[WS-SUB] Send failed for request id=%d: %v", requestID, err)
// 				subscribeFailed = true
// 				break
// 			}

// 			Log("[WS-SUB] Sent request id=%d with %d streams", requestID, end-start)

// 			requestID++

// 			time.Sleep(150 * time.Millisecond)
// 		}

// 		if subscribeFailed {
// 			_ = conn.Close()
// 			time.Sleep(time.Duration(cfg.WSReconnectMs) * time.Millisecond)
// 			continue
// 		}

// 		Log("[WS-SUB] Requested %d Spot %s aggTrade streams",
// 			len(streams), cfg.QuoteCurrency)

// 		done := make(chan struct{})

// 		pingInterval := time.Duration(cfg.WSPingSec) * time.Second

// 		if pingInterval < 5*time.Second {
// 			pingInterval = 30 * time.Second
// 		}

// 		go func(c *websocket.Conn) {
// 			ticker := time.NewTicker(pingInterval)
// 			defer ticker.Stop()

// 			for {
// 				select {
// 				case <-done:
// 					return

// 				case <-ticker.C:
// 					if err := c.WriteControl(
// 						websocket.PingMessage,
// 						[]byte("ping"),
// 						time.Now().Add(5*time.Second),
// 					); err != nil {
// 						return
// 					}
// 				}
// 			}
// 		}(conn)

// 		// Reconnect if no actual trades arrive for 60 seconds.
// 		// Subscription ACK frames do not count as market-data activity.
// 		silentTimer := time.AfterFunc(60*time.Second, func() {
// 			Log("[WS-SILENT] No aggTrade events for 60 seconds on %s; reconnecting", wsBase)
// 			_ = conn.Close()
// 		})

// 		frameCount := 0
// 		tradeTickCount := 0
// 		ackCount := 0
// 		firstTradeLogged := false

// 		for {
// 			_, message, readErr := conn.ReadMessage()

// 			if readErr != nil {
// 				Log("[WS-READ] Connection ended: %v", readErr)
// 				break
// 			}

// 			frameCount++

// 			_ = conn.SetReadDeadline(time.Now().Add(time.Duration(cfg.WSPingSec*2+15) * time.Second))

// 			if logWSControlMessage(message) {
// 				ackCount++
// 				continue
// 			}

// 			trades := parseTradesFromPayload(message)

// 			if len(trades) == 0 {
// 				if frameCount <= 5 {
// 					preview := string(message)

// 					if len(preview) > 180 {
// 						preview = preview[:180] + "..."
// 					}

// 					Log("[WS-OTHER] Ignored non-trade frame: %s", preview)
// 				}

// 				continue
// 			}

// 			nowMs := time.Now().UnixMilli()
// 			validInFrame := 0

// 			for _, trade := range trades {
// 				symbol := strings.ToUpper(strings.TrimSpace(trade.Symbol))

// 				if symbol == "" || !tm.IsValidSymbol(symbol) {
// 					continue
// 				}

// 				price, priceErr := strconv.ParseFloat(trade.Price, 64)
// 				qty, qtyErr := strconv.ParseFloat(trade.Qty, 64)

// 				if priceErr != nil || qtyErr != nil || price <= 0 || qty <= 0 {
// 					continue
// 				}

// 				validInFrame++
// 				tradeTickCount++

// 				// Buyer is taker when m=false; m=true means buyer was maker.
// 				market.OnTradeTick(symbol, price, qty, !trade.IsBuyerMaker, nowMs)
// 			}

// 			if validInFrame > 0 {
// 				silentTimer.Reset(60 * time.Second)

// 				if !firstTradeLogged {
// 					firstTradeLogged = true

// 					market.mu.RLock()
// 					activeCoins := len(market.coins)
// 					market.mu.RUnlock()

// 					Log("[WS-PROOF] First real market trades received | FrameTrades=%d | ActiveCoins=%d",
// 						validInFrame, activeCoins)
// 				}

// 				if tradeTickCount%2500 < validInFrame {
// 					market.mu.RLock()
// 					activeCoins := len(market.coins)
// 					market.mu.RUnlock()

// 					Log("[WS-LIVE] Frames=%d | Ticks=%d | ACKs=%d | ActiveCoins=%d",
// 						frameCount, tradeTickCount, ackCount, activeCoins)
// 				}
// 			}
// 		}

// 		silentTimer.Stop()
// 		close(done)

// 		_ = conn.Close()

// 		if tradeTickCount == 0 {
// 			Log("[WS-RETRY] Socket received %d frames and %d subscription ACKs, but zero valid aggTrade ticks",
// 				frameCount, ackCount)
// 		} else {
// 			Log("[WS-RETRY] Socket closed after %d frames and %d trade ticks",
// 				frameCount, tradeTickCount)
// 		}

// 		time.Sleep(time.Duration(cfg.WSReconnectMs) * time.Millisecond)
// 	}
// }
