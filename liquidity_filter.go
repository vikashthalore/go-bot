package main

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type LiquidityTicker struct {
	Symbol      string `json:"symbol"`
	QuoteVolume string `json:"quoteVolume"`
}

type LiquidityFilter struct {
	mu              sync.Mutex
	client          *http.Client
	baseURL         string
	quote           string
	minVolume       float64
	refreshInterval time.Duration
	symbols         map[string]float64
	lastRefresh     time.Time
}

func NewLiquidityFilter(c *Config) *LiquidityFilter {
	refresh := time.Duration(c.LiquidityRefreshSec) * time.Second
	if refresh < 10*time.Second {
		refresh = 30 * time.Second
	}
	return &LiquidityFilter{
		client:          &http.Client{Timeout: 12 * time.Second},
		baseURL:         strings.TrimRight(strings.TrimSpace(c.BaseURL), "/"),
		quote:           strings.ToUpper(strings.TrimSpace(c.QuoteCurrency)),
		minVolume:       c.LiquidityMinUSDT,
		refreshInterval: refresh,
		symbols:         make(map[string]float64),
	}
}

// Symbols returns the cached 24-hour quote-volume eligible symbols. A failed
// refresh keeps the last known-good list; the initial refresh fails closed.
func (f *LiquidityFilter) Symbols() ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if !f.lastRefresh.IsZero() && time.Since(f.lastRefresh) < f.refreshInterval {
		return f.sortedSymbolsLocked(), nil
	}
	if err := f.refreshLocked(); err != nil {
		if len(f.symbols) > 0 && !f.lastRefresh.IsZero() {
			Log("[LIQUIDITY] Refresh failed; retaining last good cache from %s: %v", f.lastRefresh.Format(time.RFC3339), err)
			return f.sortedSymbolsLocked(), nil
		}
		return nil, err
	}
	return f.sortedSymbolsLocked(), nil
}

func (f *LiquidityFilter) sortedSymbolsLocked() []string {
	out := make([]string, 0, len(f.symbols))
	for symbol := range f.symbols {
		out = append(out, symbol)
	}
	sort.Strings(out)
	return out
}

func (f *LiquidityFilter) refreshLocked() error {
	if f.baseURL == "" || f.quote == "" {
		return fmt.Errorf("liquidity filter base URL or quote currency is empty")
	}
	resp, err := f.client.Get(f.baseURL + "/api/v3/ticker/24hr")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return fmt.Errorf("ticker/24hr HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var items []LiquidityTicker
	if err := json.NewDecoder(io.LimitReader(resp.Body, 20<<20)).Decode(&items); err != nil {
		return fmt.Errorf("decode ticker/24hr: %w", err)
	}
	if len(items) == 0 {
		return fmt.Errorf("ticker/24hr returned no symbols")
	}

	next := make(map[string]float64)
	for _, item := range items {
		symbol := strings.ToUpper(strings.TrimSpace(item.Symbol))
		if symbol == "" || !strings.HasSuffix(symbol, f.quote) {
			continue
		}
		if tm == nil || !tm.IsValidSymbol(symbol) {
			continue
		}
		volume, parseErr := strconv.ParseFloat(item.QuoteVolume, 64)
		if parseErr != nil || volume < 0 || math.IsNaN(volume) || math.IsInf(volume, 0) {
			continue
		}
		if volume >= f.minVolume {
			next[symbol] = volume
		}
	}
	if len(next) == 0 {
		return fmt.Errorf("no eligible %s symbols at 24h quote volume >= %.2f", f.quote, f.minVolume)
	}

	oldCount := len(f.symbols)
	f.symbols = next
	f.lastRefresh = time.Now()
	Log("[LIQUIDITY] Cache refreshed | Eligible=%d | Previous=%d | Min24hQuoteVolume=%.2f %s",
		len(next), oldCount, f.minVolume, f.quote)
	return nil
}

// package main

// import (
// 	"encoding/json"
// 	"fmt"
// 	"math"
// 	"net/http"
// 	"sort"
// 	"strconv"
// 	"strings"
// 	"sync"
// 	"time"
// )

// type LiquidityTicker struct {
// 	Symbol      string `json:"symbol"`
// 	QuoteVolume string `json:"quoteVolume"`
// }

// type LiquidityFilter struct {
// 	mu sync.Mutex

// 	client *http.Client
// 	baseURL string
// 	quote string
// 	minVolume float64
// 	refreshInterval time.Duration

// 	symbols map[string]float64
// 	lastRefresh time.Time
// }

// func NewLiquidityFilter(c *Config) *LiquidityFilter {
// 	return &LiquidityFilter{
// 		client: &http.Client{
// 			Timeout: 12 * time.Second,
// 		},
// 		baseURL: strings.TrimRight(c.BaseURL, "/"),
// 		quote: strings.ToUpper(strings.TrimSpace(c.QuoteCurrency)),
// 		minVolume: c.LiquidityMinUSDT,
// 		refreshInterval: time.Duration(c.LiquidityRefreshSec) * time.Second,
// 		symbols: make(map[string]float64),
// 	}
// }

// // Symbols returns only symbols whose 24h quote volume
// // meets the configured minimum. Stale data fails closed.
// func (f *LiquidityFilter) Symbols() ([]string, error) {
// 	f.mu.Lock()
// 	defer f.mu.Unlock()

// 	if time.Since(f.lastRefresh) < f.refreshInterval &&
// 		!f.lastRefresh.IsZero() {
// 		return f.sortedSymbolsLocked(), nil
// 	}

// 	if err := f.refreshLocked(); err != nil {
// 		return nil, err
// 	}

// 	return f.sortedSymbolsLocked(), nil
// }

// func (f *LiquidityFilter) sortedSymbolsLocked() []string {
// 	out := make([]string, 0, len(f.symbols))

// 	for symbol := range f.symbols {
// 		out = append(out, symbol)
// 	}

// 	sort.Strings(out)
// 	return out
// }

// func (f *LiquidityFilter) refreshLocked() error {
// 	endpoint := f.baseURL + "/api/v3/ticker/24hr"

// 	resp, err := f.client.Get(endpoint)
// 	if err != nil {
// 		return fmt.Errorf("ticker request failed: %w", err)
// 	}
// 	defer resp.Body.Close()

// 	if resp.StatusCode != http.StatusOK {
// 		return fmt.Errorf("ticker API returned HTTP %d", resp.StatusCode)
// 	}

// 	var items []LiquidityTicker
// 	if err := json.NewDecoder(resp.Body).Decode(&items); err != nil {
// 		return fmt.Errorf("ticker JSON decode failed: %w", err)
// 	}

// 	if len(items) == 0 {
// 		return fmt.Errorf("ticker API returned no symbols")
// 	}

// 	next := make(map[string]float64, len(items))

// 	for _, item := range items {
// 		symbol := strings.ToUpper(strings.TrimSpace(item.Symbol))

// 		if symbol == "" || !strings.HasSuffix(symbol, f.quote) {
// 			continue
// 		}

// 		// Only symbols already accepted by Binance exchangeInfo.
// 		if tm == nil || !tm.IsValidSymbol(symbol) {
// 			continue
// 		}

// 		volume, err := strconv.ParseFloat(item.QuoteVolume, 64)
// 		if err != nil || volume < 0 ||
// 			math.IsNaN(volume) || math.IsInf(volume, 0) {
// 			continue
// 		}

// 		if volume >= f.minVolume {
// 			next[symbol] = volume
// 		}
// 	}

// 	if len(next) == 0 {
// 		return fmt.Errorf(
// 			"no symbols passed liquidity threshold %.2f %s",
// 			f.minVolume, f.quote,
// 		)
// 	}

// 	// Replace cache only after a complete successful response.
// 	f.symbols = next
// 	f.lastRefresh = time.Now()

// 	Log(
// 		"[LIQUIDITY] Filter updated | Minimum: %.0f %s | Eligible: %d | Rejected: %d",
// 		f.minVolume,
// 		f.quote,
// 		len(next),
// 		len(items)-len(next),
// 	)

// 	return nil
// }
