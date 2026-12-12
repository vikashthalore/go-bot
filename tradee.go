package main

// import (
// 	"crypto/hmac"
// 	"crypto/sha256"
// 	"encoding/hex"
// 	"encoding/json"
// 	"fmt"
// 	"io"
// 	"math"
// 	"net/http"
// 	"net/url"
// 	"strconv"
// 	"strings"
// 	"sync"
// 	"sync/atomic"
// 	"time"
// )

// type Order struct {
// 	ID             string
// 	ClientOrderID  string
// 	ExchangeID     int64
// 	Symbol         string
// 	Side           string
// 	PendingSide    string // BUY or SELL while an exchange execution is unresolved
// 	WantPrice      float64
// 	RealPrice      float64
// 	Qty            float64
// 	AmountUSDT     float64
// 	BuyCostUSDT    float64
// 	SellValueUSDT  float64
// 	BuyFeeUSDT     float64
// 	SellFeeUSDT    float64
// 	Status         string
// 	Reason         string
// 	BuyTime        time.Time
// 	Time           time.Time
// 	HighPrice      float64
// 	TrailingPrice  float64
// 	StopPrice      float64
// 	BreakevenSet   bool
// 	StepSize       float64
// 	MarketStepSize float64
// 	MinQty         float64
// 	MinNotional    float64
// 	LastSellTry    time.Time
// }

// type TradeManager struct {
// 	cfg *Config

// 	mu sync.Mutex
//     buyEnabled bool
// 	orders         map[string]*Order
// 	pendingSymbols map[string]bool
// 	pendingBuys    int
// 	openTrades     int

// 	// Failed BUY protection. All fields below are guarded by mu.
// 	buyCooldownUntil     map[string]time.Time
// 	balanceCooldownUntil time.Time

// 	reservedBuyUSDT float64

// 	dailyLossUSDT   float64
// 	dailyProfitUSDT float64
// 	dailyTrades     int
// 	buyThisMin      int
// 	lastMin         int
// 	currentDay      string
// 	tradingHalted   bool
// 	emergencyHalt   bool // latched until an operator explicitly resumes trading

// 	reconcileStop chan struct{}
// 	closeOnce     sync.Once

// 	serverTimeOffsetMs int64

// 	httpClient *http.Client
// 	initClient *http.Client

// 	filters map[string]*CoinFilter
// }

// type CoinFilter struct {
// 	StepSize       float64
// 	MarketStepSize float64
// 	MinQty         float64
// 	MaxQty         float64
// 	MinNotional    float64
// 	MaxNotional    float64
// }

// type orderFill struct {
// 	Price           string `json:"price"`
// 	Qty             string `json:"qty"`
// 	Commission      string `json:"commission"`
// 	CommissionAsset string `json:"commissionAsset"`
// }

// type exchangeOrder struct {
// 	Symbol              string      `json:"symbol"`
// 	OrderID             int64       `json:"orderId"`
// 	ClientOrderID       string      `json:"clientOrderId"`
// 	Status              string      `json:"status"`
// 	Side                string      `json:"side"`
// 	ExecutedQty         string      `json:"executedQty"`
// 	CummulativeQuoteQty string      `json:"cummulativeQuoteQty"`
// 	Fills               []orderFill `json:"fills"`
// }

// type orderExecution struct {
// 	ExchangeID    int64
// 	ClientOrderID string
// 	Status        string
// 	AvgPrice      float64
// 	ExecutedQty   float64
// 	QuoteQty      float64
// 	BaseFee       float64
// 	QuoteFee      float64
// }

// var clientOrderCounter atomic.Uint64

// func NewTradeManager(cfg *Config) *TradeManager {
// 	if cfg == nil {
// 		panic("TradeManager requires a non-nil Config")
// 	}

// 	tr := &http.Transport{
// 		MaxIdleConns:        100,
// 		MaxIdleConnsPerHost: 30,
// 		IdleConnTimeout:     90 * time.Second,
// 		ForceAttemptHTTP2:   false,
// 	}

// 	initTr := &http.Transport{
// 		MaxIdleConns:        20,
// 		MaxIdleConnsPerHost: 10,
// 		IdleConnTimeout:     60 * time.Second,
// 		ForceAttemptHTTP2:   false,
// 	}

// 	timeout := time.Duration(cfg.OrderTimeoutMs) * time.Millisecond
// 	if timeout < 500*time.Millisecond {
// 		timeout = 2 * time.Second
// 	}

// 	tm := &TradeManager{
// 		buyEnabled: true,
// 		cfg:              cfg,
// 		orders:           make(map[string]*Order),
// 		pendingSymbols:   make(map[string]bool),
// 		buyCooldownUntil: make(map[string]time.Time),
// 		httpClient: &http.Client{
// 			Timeout:   timeout,
// 			Transport: tr,
// 		},
// 		initClient: &http.Client{
// 			Timeout:   20 * time.Second,
// 			Transport: initTr,
// 		},
// 		filters:       make(map[string]*CoinFilter),
// 		currentDay:    time.Now().UTC().Format("2006-01-02"),
// 		reconcileStop: make(chan struct{}),
// 	}

// 	// Unknown orders are reconciled in the background. The worker never
// 	// submits a replacement order; it only queries the original clientOrderID.
// 	go tm.reconciliationLoop()
// 	return tm
// }


// // ///////////////////////////////////////////////////////////
// func (t *TradeManager) SetBuyEnabled(enabled bool) {
//     t.mu.Lock()
//     t.buyEnabled = enabled
//     t.mu.Unlock()

//     if enabled {
//         Log("[BUY-CONTROL] New BUY entries ENABLED by operator")
//     } else {
//         Log("[BUY-CONTROL] New BUY entries STOPPED by operator")
//     }
// }

// func (t *TradeManager) IsBuyEnabled() bool {
//     t.mu.Lock()
//     defer t.mu.Unlock()
//     return t.buyEnabled
// }
// // ---------------------------------------------------------
// // TIME SYNCHRONIZATION
// // ---------------------------------------------------------

// func (t *TradeManager) SyncServerTime() {
// 	var lastErr error

// 	for attempt := 1; attempt <= 3; attempt++ {
// 		t0 := time.Now().UnixMilli()

// 		resp, err := t.initClient.Get(
// 			strings.TrimRight(t.cfg.BaseURL, "/") + "/api/v3/time",
// 		)
// 		if err != nil {
// 			lastErr = err
// 			time.Sleep(time.Duration(attempt*300) * time.Millisecond)
// 			continue
// 		}

// 		t1 := time.Now().UnixMilli()

// 		var result struct {
// 			ServerTime int64 `json:"serverTime"`
// 		}

// 		decErr := json.NewDecoder(resp.Body).Decode(&result)
// 		_ = resp.Body.Close()

// 		if decErr == nil && result.ServerTime > 0 {
// 			offset := result.ServerTime - ((t0 + t1) / 2)

// 			t.mu.Lock()
// 			t.serverTimeOffsetMs = offset
// 			t.mu.Unlock()

// 			Log("[TIME] Binance clock synchronized | Offset: %dms", offset)
// 			return
// 		}

// 		lastErr = decErr
// 		time.Sleep(time.Duration(attempt*300) * time.Millisecond)
// 	}

// 	Log("[TIME-ERROR] Synchronization failed: %v", lastErr)
// }

// func (t *TradeManager) nowBinanceMs() int64 {
// 	t.mu.Lock()
// 	offset := t.serverTimeOffsetMs
// 	t.mu.Unlock()

// 	return time.Now().UnixMilli() + offset
// }

// // ---------------------------------------------------------
// // GENERAL STATE
// // ---------------------------------------------------------

// func (t *TradeManager) OpenCount() int {
// 	t.mu.Lock()
// 	defer t.mu.Unlock()

// 	return t.openTrades + t.pendingBuys
// }

// func (t *TradeManager) HasOpenSymbol(symbol string) bool {
// 	t.mu.Lock()
// 	defer t.mu.Unlock()

// 	if t.pendingSymbols[symbol] {
// 		return true
// 	}

// 	for _, o := range t.orders {
// 		if o.Symbol == symbol &&
// 			(o.Status == "OPEN" || o.Status == "SELLING" || o.Status == "UNKNOWN") {
// 			return true
// 		}
// 	}

// 	return false
// }

// func (t *TradeManager) DailyLoss() float64 {
// 	t.mu.Lock()
// 	defer t.mu.Unlock()

// 	return t.dailyLossUSDT
// }

// func (t *TradeManager) IsHalted() bool {
// 	t.mu.Lock()
// 	defer t.mu.Unlock()

// 	return t.tradingHalted
// }

// func (t *TradeManager) CheckDailyReset() {
// 	today := time.Now().UTC().Format("2006-01-02")

// 	t.mu.Lock()

// 	if today == t.currentDay {
// 		t.mu.Unlock()
// 		return
// 	}

// 	t.currentDay = today
// 	t.dailyLossUSDT = 0
// 	t.dailyProfitUSDT = 0
// 	t.dailyTrades = 0
// 	t.buyThisMin = 0

// 	// Do not clear an emergency halt automatically if an
// 	// order is still unresolved.
// 	unresolved := false
// 	for _, o := range t.orders {
// 		if o.Status == "UNKNOWN" {
// 			unresolved = true
// 			break
// 		}
// 	}

// 	if !unresolved && !t.emergencyHalt {
// 		t.tradingHalted = false
// 	}

// 	retainedHalt := unresolved || t.emergencyHalt
// 	t.mu.Unlock()

// 	Log("[NEW DAY UTC] Daily P&L reset | Emergency halt retained: %v", retainedHalt)
// }

// // ---------------------------------------------------------
// // EXCHANGE FILTERS
// // ---------------------------------------------------------

// func (t *TradeManager) LoadExchangeFilters() {
// 	var data struct {
// 		Symbols []struct {
// 			Symbol  string `json:"symbol"`
// 			Status  string `json:"status"`
// 			Filters []struct {
// 				FilterType  string `json:"filterType"`
// 				StepSize    string `json:"stepSize"`
// 				MinQty      string `json:"minQty"`
// 				MaxQty      string `json:"maxQty"`
// 				MinNotional string `json:"minNotional"`
// 				MaxNotional string `json:"maxNotional"`
// 				Notional    string `json:"notional"`
// 			} `json:"filters"`
// 		} `json:"symbols"`
// 	}

// 	var lastErr error
// 	loaded := false

// 	for attempt := 1; attempt <= 3; attempt++ {
// 		resp, err := t.initClient.Get(
// 			strings.TrimRight(t.cfg.BaseURL, "/") + "/api/v3/exchangeInfo",
// 		)

// 		if err != nil {
// 			lastErr = err
// 			time.Sleep(time.Duration(attempt*500) * time.Millisecond)
// 			continue
// 		}

// 		if resp.StatusCode != http.StatusOK {
// 			body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
// 			_ = resp.Body.Close()
// 			lastErr = fmt.Errorf("exchangeInfo HTTP %d: %s", resp.StatusCode, body)
// 			time.Sleep(time.Duration(attempt*500) * time.Millisecond)
// 			continue
// 		}

// 		decErr := json.NewDecoder(resp.Body).Decode(&data)
// 		_ = resp.Body.Close()

// 		if decErr != nil {
// 			lastErr = decErr
// 			time.Sleep(time.Duration(attempt*500) * time.Millisecond)
// 			continue
// 		}

// 		loaded = true
// 		break
// 	}

// 	if !loaded {
// 		Log("[FILTER-ERROR] ExchangeInfo failed: %v", lastErr)
// 		return
// 	}

// 	newFilters := make(map[string]*CoinFilter)
// 	quote := strings.ToUpper(t.cfg.QuoteCurrency)

// 	for _, s := range data.Symbols {
// 		if s.Status != "TRADING" || !strings.HasSuffix(s.Symbol, quote) {
// 			continue
// 		}

// 		if strings.Contains(s.Symbol, "UP"+quote) ||
// 			strings.Contains(s.Symbol, "DOWN"+quote) ||
// 			strings.Contains(s.Symbol, "BULL"+quote) ||
// 			strings.Contains(s.Symbol, "BEAR"+quote) {
// 			continue
// 		}

// 		f := &CoinFilter{
// 			StepSize:       0.001,
// 			MarketStepSize: 0.001,
// 			MinQty:         0,
// 			MaxQty:         math.MaxFloat64,
// 			MinNotional:    5,
// 			MaxNotional:    math.MaxFloat64,
// 		}

// 		for _, fl := range s.Filters {
// 			switch fl.FilterType {
// 			case "LOT_SIZE":
// 				f.StepSize = parsePositive(fl.StepSize, f.StepSize)
// 				f.MinQty = parsePositive(fl.MinQty, f.MinQty)
// 				f.MaxQty = parsePositive(fl.MaxQty, f.MaxQty)

// 			case "MARKET_LOT_SIZE":
// 				f.MarketStepSize = parsePositive(fl.StepSize, f.StepSize)

// 				if v := parsePositive(fl.MinQty, 0); v > 0 {
// 					f.MinQty = v
// 				}
// 				if v := parsePositive(fl.MaxQty, 0); v > 0 {
// 					f.MaxQty = v
// 				}

// 			case "MIN_NOTIONAL", "NOTIONAL":
// 				minValue := parsePositive(fl.MinNotional, 0)
// 				if minValue == 0 {
// 					minValue = parsePositive(fl.Notional, 0)
// 				}
// 				if minValue > 0 {
// 					f.MinNotional = minValue
// 				}

// 				if maxValue := parsePositive(fl.MaxNotional, 0); maxValue > 0 {
// 					f.MaxNotional = maxValue
// 				}
// 			}
// 		}

// 		newFilters[s.Symbol] = f
// 	}

// 	t.mu.Lock()
// 	t.filters = newFilters
// 	t.mu.Unlock()

// 	Log("[FILTER] Loaded %d eligible %s Spot pairs", len(newFilters), quote)
// }

// func parsePositive(value string, fallback float64) float64 {
// 	v, err := strconv.ParseFloat(value, 64)
// 	if err != nil || v <= 0 || math.IsNaN(v) || math.IsInf(v, 0) {
// 		return fallback
// 	}
// 	return v
// }

// func (t *TradeManager) IsValidSymbol(symbol string) bool {
// 	t.mu.Lock()
// 	defer t.mu.Unlock()

// 	if len(t.filters) == 0 {
// 		return false
// 	}

// 	_, ok := t.filters[symbol]
// 	return ok
// }

// // ---------------------------------------------------------
// // QUANTITY HELPERS
// // ---------------------------------------------------------

// func formatStepQty(qty, step float64) string {
// 	if step <= 0 {
// 		return strconv.FormatFloat(qty, 'f', 8, 64)
// 	}

// 	precision := 0
// 	stepText := strconv.FormatFloat(step, 'f', -1, 64)

// 	if idx := strings.IndexByte(stepText, '.'); idx >= 0 {
// 		precision = len(stepText) - idx - 1
// 	}

// 	floored := math.Floor((qty+1e-12)/step) * step

// 	return strconv.FormatFloat(floored, 'f', precision, 64)
// }

// func roundStep(qty, step float64) float64 {
// 	if step <= 0 {
// 		return qty
// 	}

// 	return math.Floor((qty+1e-12)/step) * step
// }

// // ---------------------------------------------------------
// // SIGNED BINANCE REQUESTS
// // ---------------------------------------------------------

// func (t *TradeManager) signQuery(query string) string {
// 	mac := hmac.New(sha256.New, []byte(t.cfg.APISecret))
// 	mac.Write([]byte(query))

// 	return hex.EncodeToString(mac.Sum(nil))
// }

// func cloneValues(in url.Values) url.Values {
// 	out := make(url.Values, len(in))
// 	for key, values := range in {
// 		out[key] = append([]string(nil), values...)
// 	}
// 	return out
// }

// func (t *TradeManager) signedRequest(method, endpoint string, params url.Values) ([]byte, int, error) {
// 	if t.cfg.APIKey == "" || t.cfg.APISecret == "" {
// 		return nil, 0, fmt.Errorf("Binance API key/secret is not configured")
// 	}
// 	if strings.TrimSpace(t.cfg.BaseURL) == "" {
// 		return nil, 0, fmt.Errorf("Binance BaseURL is not configured")
// 	}
// 	if params == nil {
// 		params = url.Values{}
// 	} else {
// 		params = cloneValues(params)
// 	}

// 	params.Set("timestamp", strconv.FormatInt(t.nowBinanceMs(), 10))
// 	params.Set("recvWindow", "5000")

// 	query := params.Encode()
// 	signature := t.signQuery(query)

// 	fullURL := strings.TrimRight(t.cfg.BaseURL, "/") +
// 		endpoint + "?" + query + "&signature=" + signature

// 	req, err := http.NewRequest(method, fullURL, nil)
// 	if err != nil {
// 		return nil, 0, err
// 	}

// 	req.Header.Set("X-MBX-APIKEY", t.cfg.APIKey)

// 	resp, err := t.httpClient.Do(req)
// 	if err != nil {
// 		return nil, 0, err
// 	}
// 	defer resp.Body.Close()

// 	body, readErr := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
// 	if readErr != nil {
// 		return nil, resp.StatusCode, readErr
// 	}

// 	return body, resp.StatusCode, nil
// }

// func (t *TradeManager) getFreeUSDTBalance() (float64, error) {
// 	params := url.Values{}

// 	body, status, err := t.signedRequest(
// 		http.MethodGet,
// 		"/api/v3/account",
// 		params,
// 	)
// 	if err != nil {
// 		return 0, err
// 	}

// 	if status != http.StatusOK {
// 		return 0, fmt.Errorf("account API HTTP %d: %s", status, string(body))
// 	}

// 	var acc struct {
// 		Balances []struct {
// 			Asset string `json:"asset"`
// 			Free  string `json:"free"`
// 		} `json:"balances"`
// 	}

// 	if err := json.Unmarshal(body, &acc); err != nil {
// 		return 0, err
// 	}

// 	for _, b := range acc.Balances {
// 		if b.Asset == t.cfg.QuoteCurrency {
// 			return strconv.ParseFloat(b.Free, 64)
// 		}
// 	}

// 	return 0, nil
// }

// // ---------------------------------------------------------
// // CLIENT ORDER IDS
// // ---------------------------------------------------------

// func newClientOrderID(side, symbol string) string {
// 	// Binance client order IDs must be short and unique.
// 	// The counter protects multiple orders created in the same millisecond.
// 	n := clientOrderCounter.Add(1)

// 	first := "x"
// 	if side != "" {
// 		first = strings.ToLower(side[:1])
// 	}
// 	id := fmt.Sprintf(
// 		"bot%s%d%d",
// 		first,
// 		time.Now().UnixMilli(),
// 		n%100000,
// 	)

// 	if len(id) > 36 {
// 		id = id[len(id)-36:]
// 	}

// 	return id
// }

// // ---------------------------------------------------------
// // ORDER RESPONSE PARSING
// // ---------------------------------------------------------

// func parseExecution(raw exchangeOrder, quoteAsset, baseAsset string) (*orderExecution, error) {
// 	execQty, err := strconv.ParseFloat(raw.ExecutedQty, 64)
// 	if err != nil || math.IsNaN(execQty) || math.IsInf(execQty, 0) || execQty < 0 {
// 		return nil, fmt.Errorf("invalid executed quantity: %s", raw.ExecutedQty)
// 	}
// 	quoteQty, err := strconv.ParseFloat(raw.CummulativeQuoteQty, 64)
// 	if err != nil || math.IsNaN(quoteQty) || math.IsInf(quoteQty, 0) || quoteQty < 0 {
// 		return nil, fmt.Errorf("invalid cumulative quote quantity: %s", raw.CummulativeQuoteQty)
// 	}

// 	result := &orderExecution{
// 		ExchangeID: raw.OrderID, ClientOrderID: raw.ClientOrderID,
// 		Status: raw.Status, ExecutedQty: execQty, QuoteQty: quoteQty,
// 	}
// 	for _, fill := range raw.Fills {
// 		commission, parseErr := strconv.ParseFloat(fill.Commission, 64)
// 		if parseErr != nil || commission <= 0 || math.IsNaN(commission) || math.IsInf(commission, 0) {
// 			continue
// 		}
// 		switch fill.CommissionAsset {
// 		case quoteAsset:
// 			result.QuoteFee += commission
// 		case baseAsset:
// 			result.BaseFee += commission
// 		}
// 	}

// 	// Binance returns zero quantities for unfilled terminal orders. Keep the
// 	// status so callers can distinguish a confirmed no-fill from uncertainty.
// 	if execQty == 0 || quoteQty == 0 {
// 		if raw.Status == "NEW" || raw.Status == "CANCELED" || raw.Status == "REJECTED" || raw.Status == "EXPIRED" {
// 			return result, nil
// 		}
// 		return nil, fmt.Errorf("order %s has no executed quantity (status %s)", raw.ClientOrderID, raw.Status)
// 	}

// 	// Base-asset commission reduces inventory received on BUY only. It must
// 	// never be subtracted from a SELL's executed quantity.
// 	if strings.EqualFold(raw.Side, "BUY") {
// 		result.ExecutedQty = execQty - result.BaseFee
// 		if result.ExecutedQty <= 0 {
// 			return nil, fmt.Errorf("net BUY quantity is zero")
// 		}
// 	}
// 	result.AvgPrice = quoteQty / execQty
// 	return result, nil
// }

// // ---------------------------------------------------------
// // ORDER STATUS RECONCILIATION
// // ---------------------------------------------------------

// func (t *TradeManager) queryOrderByClientID(symbol, clientID string) (*orderExecution, error) {
// 	params := url.Values{}
// 	params.Set("symbol", symbol)
// 	params.Set("origClientOrderId", clientID)

// 	body, status, err := t.signedRequest(
// 		http.MethodGet,
// 		"/api/v3/order",
// 		params,
// 	)
// 	if err != nil {
// 		return nil, err
// 	}

// 	if status != http.StatusOK {
// 		return nil, fmt.Errorf("order query HTTP %d: %s", status, string(body))
// 	}

// 	var raw exchangeOrder
// 	if err := json.Unmarshal(body, &raw); err != nil {
// 		return nil, err
// 	}

// 	baseAsset := strings.TrimSuffix(symbol, t.cfg.QuoteCurrency)

// 	return parseExecution(raw, t.cfg.QuoteCurrency, baseAsset)
// }

// // ---------------------------------------------------------
// // MARKET ORDER EXECUTION
// // ---------------------------------------------------------

// func (t *TradeManager) placeMarketOrderWithID(
// 	symbol, side, qtyStr string,
// 	isQuote bool,
// 	clientID string,
// ) (*orderExecution, error, bool) {
// 	params := url.Values{}
// 	params.Set("symbol", symbol)
// 	params.Set("side", side)
// 	params.Set("type", "MARKET")
// 	params.Set("newOrderRespType", "FULL")
// 	params.Set("newClientOrderId", clientID)

// 	if isQuote {
// 		params.Set("quoteOrderQty", qtyStr)
// 	} else {
// 		params.Set("quantity", qtyStr)
// 	}

// 	body, status, err := t.signedRequest(
// 		http.MethodPost,
// 		"/api/v3/order",
// 		params,
// 	)

// 	// Network error: order acceptance is unknown.
// 	if err != nil {
// 		return nil, err, true
// 	}

// 	if status >= 500 {
// 		return nil, fmt.Errorf("Binance HTTP %d: %s", status, string(body)), true
// 	}

// 	if status != http.StatusOK {
// 		// Binance can explicitly return execution-status-unknown
// 		// error codes. Treat those as uncertain.
// 		if strings.Contains(string(body), "-1006") ||
// 			strings.Contains(string(body), "-1007") {
// 			return nil, fmt.Errorf("unknown execution status: %s", string(body)), true
// 		}

// 		return nil, fmt.Errorf("Binance HTTP %d: %s", status, string(body)), false
// 	}

// 	var raw exchangeOrder
// 	if err := json.Unmarshal(body, &raw); err != nil {
// 		// A successful HTTP response with unreadable body is uncertain.
// 		return nil, err, true
// 	}

// 	baseAsset := strings.TrimSuffix(symbol, t.cfg.QuoteCurrency)

// 	result, err := parseExecution(raw, t.cfg.QuoteCurrency, baseAsset)
// 	if err != nil {
// 		return nil, err, true
// 	}

// 	return result, nil, false
// }

// // /////////////////////////////////

// func (t *TradeManager) executeMarketOrder(
// 	symbol, side, qtyStr string,
// 	isQuote bool,
// 	clientID string,
// ) (*orderExecution, error, bool) {
// 	result, err, uncertain := t.placeMarketOrderWithID(
// 		symbol,
// 		side,
// 		qtyStr,
// 		isQuote,
// 		clientID,
// 	)

// 	if err == nil {
// 		return result, nil, false
// 	}

// 	if !uncertain {
// 		return nil, err, false
// 	}

// 	// Keep the original POST failure visible. This is important for
// 	// distinguishing timeout, DNS, TLS, connection reset and HTTP errors.
// 	Log("[ORDER-POST-UNCERTAIN] %s %s | ClientID=%s | Cause=%v",
// 		side, symbol, clientID, err)

// 	attempts := t.cfg.OrderReconcileAttempts
// 	if attempts < 1 {
// 		attempts = 6
// 	}

// 	delay := t.cfg.OrderReconcileDelayMs
// 	if delay < 100 {
// 		delay = 1000
// 	}

// 	for attempt := 1; attempt <= attempts; attempt++ {
// 		time.Sleep(time.Duration(delay) * time.Millisecond)

// 		checked, queryErr := t.queryOrderByClientID(symbol, clientID)
// 		if queryErr != nil {
// 			Log("[ORDER-QUERY] %s %s | attempt %d/%d | %v",
// 				symbol, clientID, attempt, attempts, queryErr)
// 			continue
// 		}

// 		switch checked.Status {
// 		case "FILLED", "PARTIALLY_FILLED":
// 			Log("[ORDER-RECOVERED] %s %s | Status=%s | ExecutedQty=%.8f | QuoteQty=%.8f",
// 				side, symbol, checked.Status,
// 				checked.ExecutedQty, checked.QuoteQty)
// 			return checked, nil, false

// 		case "CANCELED", "REJECTED", "EXPIRED":
// 			Log("[ORDER-CONFIRMED-NO-LIVE-ORDER] %s %s | Status=%s | ClientID=%s",
// 				side, symbol, checked.Status, clientID)
// 			return nil, fmt.Errorf(
// 				"original order ended with status %s",
// 				checked.Status,
// 			), false

// 		case "NEW":
// 			Log("[ORDER-STILL-OPEN] %s %s | ClientID=%s | attempt %d/%d",
// 				side, symbol, clientID, attempt, attempts)

// 		default:
// 			Log("[ORDER-STATUS-UNEXPECTED] %s %s | Status=%s | ClientID=%s",
// 				side, symbol, checked.Status, clientID)
// 		}
// 	}

// 	// Do not submit another order here. The exchange may have accepted
// 	// the original request even though its response/status is unavailable.
// 	return nil, fmt.Errorf(
// 		"order execution remains UNKNOWN after %d checks; clientOrderID=%s",
// 		attempts,
// 		clientID,
// 	), true
// }

// // If the POST response is uncertain, query the same client order ID.
// // Never create a second order just because the first response timed out.
// // func (t *TradeManager) executeMarketOrder(
// // 	symbol, side, qtyStr string,
// // 	isQuote bool,
// // 	clientID string,
// // ) (*orderExecution, error, bool) {
// // 	result, err, uncertain := t.placeMarketOrderWithID(
// // 		symbol,
// // 		side,
// // 		qtyStr,
// // 		isQuote,
// // 		clientID,
// // 	)

// // 	if err == nil {
// // 		return result, nil, false
// // 	}

// // 	if !uncertain {
// // 		return nil, err, false
// // 	}

// // 	Log("[ORDER-UNCERTAIN] %s %s | ClientID: %s | Checking original order",
// // 		side, symbol, clientID)

// // 	attempts := t.cfg.OrderReconcileAttempts
// // 	if attempts < 1 {
// // 		attempts = 3
// // 	}
// // 	delay := t.cfg.OrderReconcileDelayMs
// // 	if delay < 100 {
// // 		delay = 500
// // 	}
// // 	for attempt := 1; attempt <= attempts; attempt++ {
// // 		time.Sleep(time.Duration(delay) * time.Millisecond)

// // 		checked, queryErr := t.queryOrderByClientID(symbol, clientID)
// // 		if queryErr == nil {
// // 			if checked.Status == "FILLED" || checked.Status == "PARTIALLY_FILLED" {
// // 				Log("[ORDER-RECOVERED] %s %s | Status: %s | Qty: %.8f",
// // 					side, symbol, checked.Status, checked.ExecutedQty)

// // 				return checked, nil, false
// // 			}

// // 			if checked.Status == "CANCELED" ||
// // 				checked.Status == "REJECTED" ||
// // 				checked.Status == "EXPIRED" {
// // 				return nil, fmt.Errorf("original order ended with status %s", checked.Status), false
// // 			}

// // 			continue
// // 		}

// // 		Log("[ORDER-QUERY] %s %s attempt %d: %v",
// // 			symbol, clientID, attempt, queryErr)
// // 	}

// // 	// We cannot prove whether the order executed.
// // 	// Caller must halt and keep the symbol reserved.
// // 	return nil, fmt.Errorf(
// // 		"order execution remains UNKNOWN; clientOrderID=%s",
// // 		clientID,
// // 	), true
// // }

// // Compatibility wrapper for any existing internal caller.
// func (t *TradeManager) placeMarketOrder(
// 	symbol, side, qtyStr string,
// 	isQuote bool,
// ) (float64, float64, error) {
// 	clientID := newClientOrderID(side, symbol)

// 	result, err, uncertain := t.executeMarketOrder(
// 		symbol,
// 		side,
// 		qtyStr,
// 		isQuote,
// 		clientID,
// 	)

// 	if uncertain {
// 		t.mu.Lock()
// 		t.tradingHalted = true
// 		t.emergencyHalt = true
// 		t.mu.Unlock()
// 	}

// 	if err != nil {
// 		return 0, 0, err
// 	}

// 	return result.AvgPrice, result.ExecutedQty, nil
// }

// // ---------------------------------------------------------
// // CAPITAL AND DAILY RISK
// // ---------------------------------------------------------

// func (t *TradeManager) dailyLossLimitUSDT() float64 {
// 	pctLimit := t.cfg.TotalCapital * (t.cfg.DailyMaxLossPct / 100)

// 	if t.cfg.DailyMaxLossUSDT > 0 && pctLimit > 0 {
// 		return math.Min(t.cfg.DailyMaxLossUSDT, pctLimit)
// 	}

// 	if t.cfg.DailyMaxLossUSDT > 0 {
// 		return t.cfg.DailyMaxLossUSDT
// 	}

// 	return pctLimit
// }

// func (t *TradeManager) openExposureLocked() float64 {
// 	total := t.reservedBuyUSDT

// 	for _, o := range t.orders {
// 		if o.Status == "OPEN" || o.Status == "SELLING" || o.Status == "UNKNOWN" {
// 			total += o.AmountUSDT
// 		}
// 	}

// 	return total
// }

// func (t *TradeManager) reserveBuyLocked(symbol string, amount float64) (float64, error) {
// 	cfg := t.cfg

// 	if !t.buyEnabled {
//     return 0, fmt.Errorf("new BUY entries manually stopped")
//          }

// 	if t.tradingHalted {
// 		return 0, fmt.Errorf("trading halted")
// 	}

// 	now := time.Now()
// 	if now.Before(t.balanceCooldownUntil) {
// 		return 0, fmt.Errorf("account BUY cooldown active for %s",
// 			t.balanceCooldownUntil.Sub(now).Round(time.Second))
// 	}
// 	if until := t.buyCooldownUntil[symbol]; now.Before(until) {
// 		return 0, fmt.Errorf("symbol BUY cooldown active for %s",
// 			until.Sub(now).Round(time.Second))
// 	}

// 	if amount <= 0 || math.IsNaN(amount) || math.IsInf(amount, 0) {
// 		return 0, fmt.Errorf("invalid trade amount")
// 	}

// 	if amount < cfg.AmountMin || amount > cfg.AmountMax {
// 		return 0, fmt.Errorf("amount %.2f outside configured range %.2f-%.2f",
// 			amount, cfg.AmountMin, cfg.AmountMax)
// 	}

// 	nowMin := time.Now().UTC().Unix() / 60
// 	if int(nowMin) != t.lastMin {
// 		t.lastMin = int(nowMin)
// 		t.buyThisMin = 0
// 	}

// 	if t.buyThisMin >= cfg.MaxBuyPerMin {
// 		return 0, fmt.Errorf("max buys per minute reached")
// 	}

// 	if t.openTrades+t.pendingBuys >= cfg.MaxOpenTrades {
// 		return 0, fmt.Errorf("open trade limit reached")
// 	}
// 	if cfg.MaxDailyTrades > 0 && t.dailyTrades >= cfg.MaxDailyTrades {
// 		return 0, fmt.Errorf("daily trade limit reached (%d/%d)", t.dailyTrades, cfg.MaxDailyTrades)
// 	}

// 	if t.dailyLossLimitUSDT() > 0 &&
// 		t.dailyLossUSDT >= t.dailyLossLimitUSDT() {
// 		t.tradingHalted = true
// 		return 0, fmt.Errorf("daily loss limit reached")
// 	}

// 	if t.pendingSymbols[symbol] {
// 		return 0, fmt.Errorf("symbol already pending")
// 	}

// 	for _, o := range t.orders {
// 		if o.Symbol == symbol &&
// 			(o.Status == "OPEN" || o.Status == "SELLING" || o.Status == "UNKNOWN") {
// 			return 0, fmt.Errorf("symbol already has an active order")
// 		}
// 	}

// 	exposure := t.openExposureLocked()
// 	maxExposure := cfg.TotalCapital * cfg.MaxExposurePct / 100
// 	if maxExposure <= 0 || maxExposure > cfg.TotalCapital {
// 		maxExposure = cfg.TotalCapital
// 	}
// 	usableCapital := cfg.TotalCapital * (1 - cfg.CapitalReservePct/100)
// 	if usableCapital < maxExposure {
// 		maxExposure = usableCapital
// 	}
// 	maxPosition := cfg.TotalCapital * cfg.MaxPositionPct / 100
// 	if maxPosition > 0 && amount > maxPosition {
// 		return 0, fmt.Errorf("position cap exceeded: %.2f > %.2f", amount, maxPosition)
// 	}
// 	if exposure+amount > maxExposure {
// 		return 0, fmt.Errorf("capital exposure limit: %.2f + %.2f > %.2f",
// 			exposure, amount, maxExposure)
// 	}

// 	t.pendingSymbols[symbol] = true
// 	t.pendingBuys++
// 	t.reservedBuyUSDT += amount
// 	t.buyThisMin++

// 	return amount, nil
// }

// // markBuyFailureLocked applies bounded cooldowns after a definite BUY failure.
// // The caller must hold t.mu. A balance rejection blocks the whole account;
// // other definite failures block only the affected symbol.
// func (t *TradeManager) markBuyFailureLocked(symbol string, err error) {
// 	now := time.Now()
// 	message := ""
// 	if err != nil {
// 		message = strings.ToLower(err.Error())
// 	}

// 	if strings.Contains(message, "-2010") ||
// 		strings.Contains(message, "insufficient balance") {
// 		until := now.Add(60 * time.Second)
// 		if until.After(t.balanceCooldownUntil) {
// 			t.balanceCooldownUntil = until
// 		}
// 		Log("[BUY-COOLDOWN] Account BUY paused for 60s after insufficient balance")
// 		return
// 	}

// 	until := now.Add(15 * time.Second)
// 	if until.After(t.buyCooldownUntil[symbol]) {
// 		t.buyCooldownUntil[symbol] = until
// 	}
// 	Log("[BUY-COOLDOWN] %s BUY paused for 15s after a rejected order", symbol)
// }

// func (t *TradeManager) releaseBuyReservationLocked(symbol string, amount float64, refundQuota bool) {
// 	delete(t.pendingSymbols, symbol)

// 	if t.pendingBuys > 0 {
// 		t.pendingBuys--
// 	}

// 	t.reservedBuyUSDT -= amount
// 	if t.reservedBuyUSDT < 0 {
// 		t.reservedBuyUSDT = 0
// 	}

// 	if refundQuota && t.buyThisMin > 0 {
// 		t.buyThisMin--
// 	}
// }

// // ---------------------------------------------------------
// // BUY
// // ---------------------------------------------------------

// func (t *TradeManager) TryBuy(symbol string, wantPrice, score, amountUSDT float64) *Order {
// 	symbol = strings.ToUpper(strings.TrimSpace(symbol))
// 	if symbol == "" {
// 		Log("[BUY-REJECT] empty symbol")
// 		return nil
// 	}
// 	if wantPrice <= 0 || math.IsNaN(wantPrice) || math.IsInf(wantPrice, 0) {
// 		Log("[BUY-REJECT] %s invalid reference price", symbol)
// 		return nil
// 	}

// 	if math.IsNaN(score) || math.IsInf(score, 0) || score < float64(t.cfg.ScoreMinBuy) {
// 		return nil
// 	}
// 	if amountUSDT <= 0 || math.IsNaN(amountUSDT) || math.IsInf(amountUSDT, 0) {
// 		Log("[BUY-REJECT] %s invalid quote amount", symbol)
// 		return nil
// 	}

// 	t.mu.Lock()

// 	f := t.filters[symbol]
// 	if f == nil {
// 		t.mu.Unlock()
// 		Log("[BUY-REJECT] %s exchange filter unavailable", symbol)
// 		return nil
// 	}

// 	if amountUSDT < f.MinNotional {
// 		t.mu.Unlock()
// 		Log("[BUY-REJECT] %s amount %.2f below exchange minimum %.2f",
// 			symbol, amountUSDT, f.MinNotional)
// 		return nil
// 	}
// 	if f.MaxNotional > 0 && f.MaxNotional < math.MaxFloat64 && amountUSDT > f.MaxNotional {
// 		t.mu.Unlock()
// 		Log("[BUY-REJECT] %s amount %.2f above exchange maximum notional %.2f", symbol, amountUSDT, f.MaxNotional)
// 		return nil
// 	}

// 	reserved, reserveErr := t.reserveBuyLocked(symbol, amountUSDT)
// 	if reserveErr != nil {
// 		t.mu.Unlock()
// 		Log("[BUY-REJECT] %s | %v", symbol, reserveErr)
// 		return nil
// 	}

// 	filterCopy := *f
// 	t.mu.Unlock()

// 	// Optional exchange balance verification.
// 	if t.cfg.BalanceCheck {
// 		freeBalance, err := t.getFreeUSDTBalance()
// 		if err != nil {
// 			t.mu.Lock()
// 			t.releaseBuyReservationLocked(symbol, reserved, true)
// 			t.mu.Unlock()

// 			Log("[BUY-REJECT] %s balance API error: %v", symbol, err)
// 			return nil
// 		}

// 		t.mu.Lock()
// 		requiredBalance := t.reservedBuyUSDT
// 		if freeBalance+1e-9 < requiredBalance {
// 			t.releaseBuyReservationLocked(symbol, reserved, true)
// 			t.markBuyFailureLocked(symbol, fmt.Errorf("insufficient balance"))
// 			t.mu.Unlock()
// 			Log("[BUY-REJECT] %s insufficient free balance %.8f; reserved %.8f",
// 				symbol, freeBalance, requiredBalance)
// 			return nil
// 		}
// 		t.mu.Unlock()
// 	}

// 	t.mu.Lock()

// if !t.buyEnabled {
//     t.releaseBuyReservationLocked(symbol, reserved, true)
//     t.mu.Unlock()

//     Log("[BUY-REJECT] %s | BUY manually stopped before order submission", symbol)
//     return nil
// }

// t.mu.Unlock()
// 	clientID := newClientOrderID("BUY", symbol)
// 	quoteStr := strconv.FormatFloat(amountUSDT, 'f', 8, 64)

// 	execution, err, uncertain := t.executeMarketOrder(
// 		symbol,
// 		"BUY",
// 		quoteStr,
// 		true,
// 		clientID,
// 	)

// 	if uncertain {
// 		t.mu.Lock()
// 		t.tradingHalted = true
// 		t.emergencyHalt = true
// 		if t.pendingBuys > 0 {
// 			t.pendingBuys--
// 		}
// 		// Transfer the reservation to the UNKNOWN order record (do not
// 		// count the same amount twice in openExposureLocked).
// 		t.reservedBuyUSDT -= reserved
// 		if t.reservedBuyUSDT < 0 {
// 			t.reservedBuyUSDT = 0
// 		}
// 		// Keep the reservation and symbol locked. The placeholder makes the
// 		// unresolved order visible to slot/exposure accounting.
// 		unknown := &Order{ID: symbol + "-" + clientID, ClientOrderID: clientID,
// 			Symbol: symbol, Side: "BUY", PendingSide: "BUY", AmountUSDT: reserved, BuyCostUSDT: reserved,
// 			Status: "UNKNOWN", Reason: "BUY_STATUS_UNKNOWN", BuyTime: time.Now(), Time: time.Now(),
// 			StepSize: filterCopy.StepSize, MarketStepSize: filterCopy.MarketStepSize,
// 			MinQty: filterCopy.MinQty, MinNotional: filterCopy.MinNotional}
// 		t.orders[unknown.ID] = unknown
// 		t.openTrades++
// 		t.mu.Unlock()
// 		Log("[EMERGENCY-HALT] BUY status unknown | %s | %s", symbol, clientID)
// 		return nil
// 	}

// 	if err != nil || execution == nil || execution.ExecutedQty <= 0 {
// 		if err == nil {
// 			err = fmt.Errorf("BUY returned no executed quantity")
// 		}
// 		t.mu.Lock()
// 		t.releaseBuyReservationLocked(symbol, reserved, false)
// 		t.markBuyFailureLocked(symbol, err)
// 		t.mu.Unlock()

// 		Log("[BUY-FAILED] %s | %v", symbol, err)
// 		return nil
// 	}

// 	// The actual quote amount is used instead of the requested amount.
// 	actualCost := execution.QuoteQty + execution.QuoteFee
// 	slippage := 0.0
// 	if wantPrice > 0 {
// 		slippage = (execution.AvgPrice - wantPrice) / wantPrice * 100
// 	}

// 	slPct := t.cfg.StopLossPct

// 	if t.cfg.StopLossDynamic {
// 		if slippage > t.cfg.SlippageMaxPct {
// 			slPct = t.cfg.StopLossMin
// 		} else if score >= 85 {
// 			slPct = t.cfg.StopLossMax
// 		}

// 		slPct = math.Max(t.cfg.StopLossMin, math.Min(slPct, t.cfg.StopLossMax))
// 	}

// 	now := time.Now()

// 	order := &Order{
// 		ID:             symbol + "-" + clientID,
// 		ClientOrderID:  clientID,
// 		ExchangeID:     execution.ExchangeID,
// 		Symbol:         symbol,
// 		Side:           "BUY",
// 		WantPrice:      wantPrice,
// 		RealPrice:      execution.AvgPrice,
// 		Qty:            execution.ExecutedQty,
// 		AmountUSDT:     actualCost,
// 		BuyCostUSDT:    actualCost,
// 		BuyFeeUSDT:     execution.QuoteFee,
// 		Status:         "OPEN",
// 		BuyTime:        now,
// 		Time:           now,
// 		HighPrice:      execution.AvgPrice,
// 		StopPrice:      execution.AvgPrice * (1 - slPct/100),
// 		StepSize:       filterCopy.StepSize,
// 		MarketStepSize: filterCopy.MarketStepSize,
// 		MinQty:         filterCopy.MinQty,
// 		MinNotional:    filterCopy.MinNotional,
// 	}

// 	t.mu.Lock()

// 	t.releaseBuyReservationLocked(symbol, reserved, false)

// 	t.orders[order.ID] = order
// 	t.openTrades++
// 	t.dailyTrades++

// 	t.mu.Unlock()

// 	Log("[BUY] %s @ %.8f | Qty %.8f | Cost %.4f %s | Score %.0f | Slippage %.3f%% | SL %.8f",
// 		symbol,
// 		order.RealPrice,
// 		order.Qty,
// 		order.AmountUSDT,
// 		t.cfg.QuoteCurrency,
// 		score,
// 		slippage,
// 		order.StopPrice,
// 	)

// 	return order
// }

// // ---------------------------------------------------------
// // EXIT / TRAILING
// // ---------------------------------------------------------

// func (t *TradeManager) UpdateAndCheckExit(
// 	symbol string,
// 	cur, buyerAvg float64,
// 	sellerDanger bool,
// 	gapFn func(peakPct float64) float64,
// ) (string, *Order) {
// 	t.mu.Lock()
// 	defer t.mu.Unlock()

// 	var target *Order

// 	for _, o := range t.orders {
// 		if o.Symbol == symbol && o.Status == "OPEN" {
// 			target = o
// 			break
// 		}
// 	}

// 	if target == nil || cur <= 0 || target.RealPrice <= 0 || math.IsNaN(cur) || math.IsInf(cur, 0) {
// 		return "", nil
// 	}

// 	if cur > target.HighPrice {
// 		target.HighPrice = cur
// 	}

// 	heldSec := time.Since(target.BuyTime).Seconds()
// 	profitPct := (cur - target.RealPrice) / target.RealPrice * 100
// 	peakPct := (target.HighPrice - target.RealPrice) / target.RealPrice * 100

// 	if !target.BreakevenSet &&
// 		t.cfg.BreakevenTrigPct > 0 &&
// 		profitPct >= t.cfg.BreakevenTrigPct {

// 		beStop := target.RealPrice * (1 + t.cfg.BreakevenLockPct/100)

// 		if beStop > target.StopPrice {
// 			target.StopPrice = beStop
// 		}

// 		target.BreakevenSet = true

// 		Log("[BREAKEVEN] %s | Stop %.8f | Locked %.2f%%",
// 			symbol, target.StopPrice, t.cfg.BreakevenLockPct)
// 	}

// 	gap := 0.0
// 	if gapFn != nil {
// 		gap = gapFn(peakPct)
// 	}

// 	if gap > 0 {
// 		newStop := target.HighPrice * (1 - gap/100)

// 		if newStop > target.StopPrice {
// 			target.TrailingPrice = newStop
// 			target.StopPrice = newStop
// 		}
// 	}

// 	// Do not block an emergency stop-loss during minimum hold.
// 	if heldSec < t.cfg.MinHoldSec &&
// 		cur > target.StopPrice {
// 		return "", nil
// 	}

// 	reason := ""

// 	if cur <= target.StopPrice {
// 		switch {
// 		case target.TrailingPrice > 0:
// 			reason = "TRAILING_STOP"
// 		case target.BreakevenSet:
// 			reason = "BREAKEVEN"
// 		default:
// 			reason = "STOP_LOSS"
// 		}
// 	} else if t.cfg.MaxHoldHours > 0 &&
// 		heldSec >= t.cfg.MaxHoldHours*3600 &&
// 		profitPct < 5 {
// 		reason = "MAX_HOLD"
// 	}

// 	if reason == "" {
// 		return "", nil
// 	}

// 	if time.Since(target.LastSellTry) < 500*time.Millisecond {
// 		return "", nil
// 	}

// 	target.LastSellTry = time.Now()
// 	target.Status = "SELLING"

// 	snapshot := *target
// 	return reason, &snapshot
// }

// // ---------------------------------------------------------
// // SELL
// // ---------------------------------------------------------

// func (t *TradeManager) TrySell(o *Order, realPrice float64, reason string) {
// 	if o == nil {
// 		return
// 	}

// 	t.mu.Lock()

// 	liveOrder, ok := t.orders[o.ID]
// 	if !ok || (liveOrder.Status != "SELLING" && liveOrder.Status != "OPEN") {
// 		t.mu.Unlock()
// 		return
// 	}

// 	// Protect against two concurrent sell calls.
// 	if liveOrder.Status == "OPEN" {
// 		liveOrder.Status = "SELLING"
// 	}

// 	orderCopy := *liveOrder
// 	t.mu.Unlock()

// 	step := orderCopy.MarketStepSize
// 	if step <= 0 {
// 		step = orderCopy.StepSize
// 	}

// 	qtyStr := formatStepQty(orderCopy.Qty, step)
// 	sellQty, parseErr := strconv.ParseFloat(qtyStr, 64)

// 	if parseErr != nil || sellQty <= 0 {
// 		Log("[SELL-REJECT] %s invalid quantity: %s", orderCopy.Symbol, qtyStr)
// 		t.revertSelling(orderCopy.ID)
// 		return
// 	}

// 	if orderCopy.MinQty > 0 && sellQty < orderCopy.MinQty {
// 		Log("[SELL-REJECT] %s qty %.8f below minimum %.8f",
// 			orderCopy.Symbol, sellQty, orderCopy.MinQty)
// 		t.revertSelling(orderCopy.ID)
// 		return
// 	}
// 	t.mu.Lock()
// 	filter := t.filters[orderCopy.Symbol]
// 	maxQty := 0.0
// 	if filter != nil {
// 		maxQty = filter.MaxQty
// 	}
// 	t.mu.Unlock()
// 	if maxQty > 0 && maxQty < math.MaxFloat64 && sellQty > maxQty {
// 		Log("[SELL-REJECT] %s qty %.8f above exchange maximum %.8f", orderCopy.Symbol, sellQty, maxQty)
// 		t.revertSelling(orderCopy.ID)
// 		return
// 	}

// 	clientID := newClientOrderID("SELL", orderCopy.Symbol)

// 	execution, err, uncertain := t.executeMarketOrder(
// 		orderCopy.Symbol,
// 		"SELL",
// 		qtyStr,
// 		false,
// 		clientID,
// 	)

// 	if uncertain {
// 		t.mu.Lock()

// 		if current, exists := t.orders[orderCopy.ID]; exists {
// 			current.Status = "UNKNOWN"
// 			current.PendingSide = "SELL"
// 			current.Reason = "SELL_STATUS_UNKNOWN"
// 			current.ClientOrderID = clientID
// 		}

// 		t.tradingHalted = true
// 		t.emergencyHalt = true
// 		t.mu.Unlock()

// 		Log("[EMERGENCY-HALT] SELL status unknown | %s | ClientID %s",
// 			orderCopy.Symbol, clientID)
// 		return
// 	}

// 	if err != nil || execution == nil || execution.ExecutedQty <= 0 {
// 		Log("[SELL-ERROR] %s | %v", orderCopy.Symbol, err)
// 		t.revertSelling(orderCopy.ID)
// 		return
// 	}

// 	// Use the same accounting path for normal and recovered SELL fills.
// 	t.mu.Lock()
// 	defer t.mu.Unlock()
// 	current, exists := t.orders[orderCopy.ID]
// 	if !exists || current.Status == "CLOSED" {
// 		return
// 	}
// 	beforeCost := current.BuyCostUSDT
// 	beforeQty := current.Qty
// 	soldQty := math.Min(execution.ExecutedQty, beforeQty)
// 	costBasis := 0.0
// 	if beforeQty > 0 {
// 		costBasis = beforeCost * (soldQty / beforeQty)
// 	}
// 	sellValue := math.Max(0, execution.QuoteQty-execution.QuoteFee)
// 	profitUSDT := sellValue - costBasis
// 	profitPct := 0.0
// 	if costBasis > 0 {
// 		profitPct = profitUSDT / costBasis * 100
// 	}
// 	t.applySellFillLocked(current, execution, reason)
// 	if lossLimit := t.dailyLossLimitUSDT(); lossLimit > 0 && t.dailyLossUSDT >= lossLimit {
// 		Log("[DAILY-LOSS-HALT] %.4f >= %.4f", t.dailyLossUSDT, lossLimit)
// 	}
// 	maxProfit := t.cfg.TotalCapital * t.cfg.DailyMaxProfitPct / 100
// 	if maxProfit > 0 && t.dailyProfitUSDT >= maxProfit {
// 		Log("[DAILY-PROFIT-TARGET] %.4f >= %.4f", t.dailyProfitUSDT, maxProfit)
// 	}
// 	Log("[SELL] %s @ %.8f | Net P&L %.4f %s (%.2f%%) | Reason %s | DailyLoss %.4f | DailyProfit %.4f",
// 		current.Symbol, execution.AvgPrice, profitUSDT, t.cfg.QuoteCurrency,
// 		profitPct, reason, t.dailyLossUSDT, t.dailyProfitUSDT)
// }

// func (t *TradeManager) revertSelling(orderID string) {
// 	t.mu.Lock()
// 	defer t.mu.Unlock()

// 	if o, ok := t.orders[orderID]; ok && o.Status == "SELLING" {
// 		o.Status = "OPEN"
// 	}
// }

// // ---------------------------------------------------------
// // UNKNOWN ORDER RECONCILIATION
// // ---------------------------------------------------------

// // reconciliationLoop continuously checks orders whose POST result was
// // ambiguous. It never places, retries, or replaces an order.
// func (t *TradeManager) reconciliationLoop() {
// 	ticker := time.NewTicker(15 * time.Second)
// 	defer ticker.Stop()
// 	for {
// 		select {
// 		case <-t.reconcileStop:
// 			return
// 		case <-ticker.C:
// 			t.ReconcileUnknownOrders()
// 		}
// 	}
// }

// // Close stops the background reconciler and releases idle HTTP connections.
// // Call it during graceful shutdown.
// func (t *TradeManager) Close() {
// 	if t == nil {
// 		return
// 	}
// 	t.closeOnce.Do(func() {
// 		close(t.reconcileStop)
// 		if t.httpClient != nil {
// 			if tr, ok := t.httpClient.Transport.(*http.Transport); ok {
// 				tr.CloseIdleConnections()
// 			}
// 		}
// 		if t.initClient != nil {
// 			if tr, ok := t.initClient.Transport.(*http.Transport); ok {
// 				tr.CloseIdleConnections()
// 			}
// 		}
// 	})
// }

// // ReconcileUnknownOrders checks the original Binance client order IDs. A
// // -2013 response is treated as inconclusive: the order remains UNKNOWN and
// // trading remains halted. Only a terminal exchange status resolves it.
// func (t *TradeManager) ReconcileUnknownOrders() {
// 	t.mu.Lock()
// 	unknown := make([]Order, 0)
// 	for _, order := range t.orders {
// 		if order != nil && order.Status == "UNKNOWN" && order.ClientOrderID != "" {
// 			unknown = append(unknown, *order)
// 		}
// 	}
// 	t.mu.Unlock()

// 	for i := range unknown {
// 		order := unknown[i]
// 		execution, err := t.queryOrderByClientID(order.Symbol, order.ClientOrderID)
// 		if err != nil {
// 			Log("[UNKNOWN-RECONCILE] %s %s still unresolved: %v", order.Symbol, order.ClientOrderID, err)
// 			continue
// 		}
// 		if execution == nil {
// 			continue
// 		}
// 		reconcileSide := order.PendingSide
// 		if reconcileSide == "" {
// 			reconcileSide = order.Side
// 		}
// 		t.resolveUnknownOrder(order.ID, reconcileSide, execution)
// 	}
// }

// func (t *TradeManager) resolveUnknownOrder(orderID, side string, execution *orderExecution) {
// 	if execution == nil {
// 		return
// 	}
// 	switch execution.Status {
// 	case "NEW", "PARTIALLY_FILLED":
// 		// A live or partially-filled order is not safe to release. Wait for a
// 		// terminal status before returning the symbol to the strategy.
// 		return
// 	case "FILLED", "CANCELED", "REJECTED", "EXPIRED":
// 	default:
// 		return
// 	}

// 	t.mu.Lock()
// 	defer t.mu.Unlock()
// 	current, ok := t.orders[orderID]
// 	if !ok || current == nil || current.Status != "UNKNOWN" {
// 		return
// 	}

// 	if strings.EqualFold(side, "BUY") {
// 		if execution.ExecutedQty <= 0 || execution.QuoteQty <= 0 || execution.AvgPrice <= 0 {
// 			delete(t.orders, orderID)
// 			delete(t.pendingSymbols, current.Symbol)
// 			if t.openTrades > 0 {
// 				t.openTrades--
// 			}
// 			Log("[UNKNOWN-RESOLVED] BUY %s confirmed with zero fill; reservation released", current.Symbol)
// 			return
// 		}

// 		current.ExchangeID = execution.ExchangeID
// 		current.RealPrice = execution.AvgPrice
// 		current.Qty = execution.ExecutedQty
// 		current.BuyCostUSDT = execution.QuoteQty + execution.QuoteFee
// 		current.AmountUSDT = current.BuyCostUSDT
// 		current.BuyFeeUSDT = execution.QuoteFee
// 		current.HighPrice = execution.AvgPrice
// 		current.StopPrice = execution.AvgPrice * (1 - t.cfg.StopLossPct/100)
// 		current.Status = "OPEN"
// 		current.PendingSide = ""
// 		current.Reason = "RECOVERED_BUY"
// 		current.Time = time.Now()
// 		if current.BuyTime.IsZero() {
// 			current.BuyTime = current.Time
// 		}
// 		delete(t.pendingSymbols, current.Symbol)
// 		t.dailyTrades++
// 		Log("[UNKNOWN-RESOLVED] BUY %s recovered | Qty %.8f | Cost %.8f", current.Symbol, current.Qty, current.BuyCostUSDT)
// 		return
// 	}

// 	if strings.EqualFold(side, "SELL") {
// 		if execution.ExecutedQty <= 0 || execution.QuoteQty <= 0 {
// 			current.Status = "OPEN"
// 			current.PendingSide = ""
// 			current.Reason = ""
// 			current.LastSellTry = time.Now()
// 			Log("[UNKNOWN-RESOLVED] SELL %s confirmed with zero fill; position restored", current.Symbol)
// 			return
// 		}
// 		t.applySellFillLocked(current, execution, "RECOVERED_SELL")
// 		Log("[UNKNOWN-RESOLVED] SELL %s reconciled | Status=%s | ExecutedQty=%.8f", current.Symbol, execution.Status, execution.ExecutedQty)
// 	}
// }

// // applySellFillLocked accounts for a confirmed sell execution. Caller holds mu.
// func (t *TradeManager) applySellFillLocked(current *Order, execution *orderExecution, reason string) {
// 	if current == nil || execution == nil || current.Qty <= 0 {
// 		return
// 	}
// 	soldQty := math.Min(execution.ExecutedQty, current.Qty)
// 	if soldQty <= 0 {
// 		current.Status = "OPEN"
// 		current.Reason = ""
// 		return
// 	}
// 	sellValue := execution.QuoteQty - execution.QuoteFee
// 	if sellValue < 0 {
// 		sellValue = 0
// 	}
// 	costBasis := current.BuyCostUSDT
// 	if soldQty < current.Qty {
// 		costBasis *= soldQty / current.Qty
// 	}
// 	profit := sellValue - costBasis
// 	if profit < 0 {
// 		t.dailyLossUSDT += -profit
// 	} else {
// 		t.dailyProfitUSDT += profit
// 	}
// 	remaining := current.Qty - soldQty
// 	current.SellValueUSDT = sellValue
// 	current.SellFeeUSDT = execution.QuoteFee
// 	current.PendingSide = ""
// 	current.Time = time.Now()
// 	current.Reason = reason
// 	if remaining > 1e-12 {
// 		current.Qty = remaining
// 		current.BuyCostUSDT -= costBasis
// 		if current.BuyCostUSDT < 0 {
// 			current.BuyCostUSDT = 0
// 		}
// 		current.AmountUSDT = current.BuyCostUSDT
// 		current.SellValueUSDT = 0
// 		current.SellFeeUSDT = 0
// 		current.Status = "OPEN"
// 		current.Reason = ""
// 	} else {
// 		current.Qty = 0
// 		current.Status = "CLOSED"
// 		if t.openTrades > 0 {
// 			t.openTrades--
// 		}
// 	}
// 	lossLimit := t.dailyLossLimitUSDT()
// 	if lossLimit > 0 && t.dailyLossUSDT >= lossLimit {
// 		t.tradingHalted = true
// 	}
// 	maxProfit := t.cfg.TotalCapital * t.cfg.DailyMaxProfitPct / 100
// 	if maxProfit > 0 && t.dailyProfitUSDT >= maxProfit {
// 		t.tradingHalted = true
// 	}
// }

// // ResumeTrading is an explicit operator action. It refuses to resume while
// // any order remains UNKNOWN or a daily risk limit is still breached.
// func (t *TradeManager) ResumeTrading() error {
// 	t.mu.Lock()
// 	defer t.mu.Unlock()
// 	if t.pendingBuys > 0 {
// 		return fmt.Errorf("cannot resume: %d BUY request(s) still in progress", t.pendingBuys)
// 	}
// 	for _, order := range t.orders {
// 		if order == nil {
// 			continue
// 		}
// 		if order.Status == "UNKNOWN" || order.Status == "SELLING" {
// 			return fmt.Errorf("cannot resume: unresolved order %s %s (%s)", order.Symbol, order.ClientOrderID, order.Status)
// 		}
// 	}
// 	if limit := t.dailyLossLimitUSDT(); limit > 0 && t.dailyLossUSDT >= limit {
// 		return fmt.Errorf("cannot resume: daily loss limit reached")
// 	}
// 	maxProfit := t.cfg.TotalCapital * t.cfg.DailyMaxProfitPct / 100
// 	if maxProfit > 0 && t.dailyProfitUSDT >= maxProfit {
// 		return fmt.Errorf("cannot resume: daily profit target reached")
// 	}
// 	t.emergencyHalt = false
// 	t.tradingHalted = false
// 	Log("[TRADING-RESUMED] Emergency halt cleared by operator")
// 	return nil
// }

// // ---------------------------------------------------------
// // POSITION ACCESS
// // ---------------------------------------------------------

// func (t *TradeManager) AllOpen() []*Order {
// 	t.mu.Lock()
// 	defer t.mu.Unlock()

// 	out := make([]*Order, 0, t.openTrades)

// 	for _, o := range t.orders {
// 		if o.Status == "OPEN" {
// 			copyOrder := *o
// 			out = append(out, &copyOrder)
// 		}
// 	}

// 	return out
// }
