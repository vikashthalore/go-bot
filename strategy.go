package main

import (
	"math"
	"sync"
	"time"
)

type MinuteBucket struct {
	VolUSDT    float64
	BuyVolUSDT float64
	Trades     int
	ClosePrice float64
}

type TickSample struct {
	TsMs   int64
	Price  float64
	Vol    float64
	BuyVol float64
}

type CoinState struct {
	Symbol          string
	LastPrice       float64
	QuoteVol24h     float64
	History         []MinuteBucket
	CurMinVol       float64
	CurMinBuyVol    float64
	CurMinTrades    int
	CurMinStartP    float64
	Sec10Vol        float64
	Sec10BuyVol     float64
	Sec10Trades     int
	Sec10StartP     float64
	RecentTicks     []TickSample
	BuyerHistory    []float64
	SellerDanger    bool
	BlacklistUntil  time.Time
	SoftRejectUntil time.Time
	SoftRejectUsed  bool
	LastEarlyCheck  int64
	EntryPending    bool
}

type Market struct {
	mu            sync.RWMutex
	coins         map[string]*CoinState
	cfg           *Config
	tm            *TradeManager
	WarmupSeconds int64
}

// SetWarmupSeconds updates scanner warmup progress under the market lock.
func (m *Market) SetWarmupSeconds(seconds int64) {
	if m == nil {
		return
	}
	if seconds < 0 {
		seconds = 0
	}
	m.mu.Lock()
	m.WarmupSeconds = seconds
	m.mu.Unlock()
}

// warmupSecondsLocked must be called while m.mu is held.
func (m *Market) warmupSecondsLocked() int64 {
	return m.WarmupSeconds
}

func NewMarket(cfg *Config, tm *TradeManager) *Market {
	if cfg == nil {
		panic("Market requires a non-nil Config")
	}
	if tm == nil {
		panic("Market requires a non-nil TradeManager")
	}
	return &Market{
		coins: make(map[string]*CoinState),
		cfg:   cfg,
		tm:    tm,
	}
}

// Caller must hold m.mu.
func (m *Market) GetOrCreateLocked(symbol string) *CoinState {
	if cs, ok := m.coins[symbol]; ok {
		return cs
	}

	cs := &CoinState{
		Symbol:       symbol,
		History:      make([]MinuteBucket, 0, m.cfg.HistoryMinutes+2),
		RecentTicks:  make([]TickSample, 0, 128),
		BuyerHistory: make([]float64, 0, 32),
	}

	m.coins[symbol] = cs
	return cs
}

// BuyerHistory is sampled by main.go every 10 seconds.
// Convert configured seconds into the closest available sample count.
func (m *Market) smoothBuyerPctLocked(cs *CoinState, instantBuyPct float64) float64 {
	if instantBuyPct < 0 || instantBuyPct > 100 {
		instantBuyPct = 50
	}

	if m.cfg.BuyerUseDirect || len(cs.BuyerHistory) == 0 {
		return instantBuyPct
	}

	sampleCount := (m.cfg.BuyerSmoothSec + 9) / 10
	if sampleCount < 1 {
		sampleCount = 1
	}
	if sampleCount > len(cs.BuyerHistory) {
		sampleCount = len(cs.BuyerHistory)
	}

	start := len(cs.BuyerHistory) - sampleCount
	var sum float64
	var count int

	for _, value := range cs.BuyerHistory[start:] {
		if value < 0 || value > 100 {
			continue
		}
		if value >= m.cfg.BuyerSpikeIgnore {
			continue
		}
		sum += value
		count++
	}

	if count == 0 {
		return instantBuyPct
	}

	historyAvg := sum / float64(count)

	// Historical samples stabilize the signal; live pressure keeps it responsive.
	return historyAvg*0.5 + instantBuyPct*0.5
}

func (m *Market) dynamicVolThreshold(priceChangePct float64) float64 {
	cfg := m.cfg

	if priceChangePct >= cfg.LatePriceUp {
		return cfg.DynVolMin
	}
	if priceChangePct <= cfg.EarlyPriceUp {
		return cfg.DynVolMax
	}

	return cfg.DynVolBase
}

func (m *Market) dynamicAmount(score float64, priceChangePct float64) float64 {
	cfg := m.cfg

	if !cfg.AmountFlexible {
		return cfg.AmountPerTrade
	}

	if score >= 90 && priceChangePct >= cfg.LatePriceUp {
		return cfg.AmountMax
	}
	if score >= 80 {
		return cfg.AmountPerTrade
	}

	return cfg.AmountMin
}

// Score uses configurable entry thresholds instead of fixed market assumptions.
func (m *Market) calcScore(
	volMult float64,
	priceUp float64,
	buyerPct float64,
	tradeMult float64,
	needVol float64,
) float64 {
	cfg := m.cfg

	if needVol <= 0 {
		needVol = 1
	}

	priceTarget := cfg.EarlyPriceUp
	if priceTarget <= 0 {
		priceTarget = 1
	}

	buyerTarget := cfg.EarlyBuyerPct
	if buyerTarget <= 0 {
		buyerTarget = 60
	}

	tradeTarget := cfg.TradeCountMult
	if tradeTarget <= 0 {
		tradeTarget = 1
	}

	volumeScore := clampFloat(volMult/needVol, 0, 1) * 40
	priceScore := clampFloat(priceUp/priceTarget, 0, 1) * 25
	buyerScore := clampFloat(buyerPct/buyerTarget, 0, 1) * 20
	tradeScore := clampFloat(tradeMult/tradeTarget, 0, 1) * 15

	return clampFloat(
		volumeScore+priceScore+buyerScore+tradeScore,
		0,
		100,
	)
}

func (m *Market) trailingGapPct(
	peakPct float64,
	buyerAvg float64,
	sellerDanger bool,
) float64 {
	cfg := m.cfg

	isDanger := sellerDanger || buyerAvg < cfg.BuyerAvgMin
	isJackpot := buyerAvg >= cfg.BuyerAvgMax && !isDanger

	if peakPct >= 300 {
		if isJackpot {
			return cfg.Trailing300Jackpot
		}
		if isDanger {
			return cfg.Trailing300Danger
		}
		return cfg.Trailing300Normal
	}

	if peakPct >= 100 {
		if isJackpot {
			return cfg.Trailing100Jackpot
		}
		if isDanger {
			return cfg.Trailing100Danger
		}
		return cfg.Trailing100Normal
	}

	if peakPct >= cfg.TrailingStart {
		if isJackpot {
			return cfg.JackpotTrailing
		}
		if isDanger {
			return cfg.RiskTrailing
		}
		return cfg.NormalTrailing
	}

	return 0
}

// launchBuy prevents fast-entry and late-entry paths from launching
// duplicate goroutines for the same symbol while an attempt is in progress.
// TradeManager remains the final authority for order reservations/cooldowns.
func (m *Market) launchBuy(symbol string, price, score, amount float64) {
	if m == nil || m.tm == nil {
		return
	}

	m.mu.Lock()
	cs := m.coins[symbol]
	if cs == nil || cs.EntryPending {
		m.mu.Unlock()
		return
	}
	cs.EntryPending = true
	m.mu.Unlock()

	go func() {
		defer func() {
			m.mu.Lock()
			if current := m.coins[symbol]; current != nil {
				current.EntryPending = false
			}
			m.mu.Unlock()
		}()
		m.tm.TryBuy(symbol, price, score, amount)
	}()
}

func (m *Market) OnTradeTick(
	symbol string,
	price float64,
	qty float64,
	isBuy bool,
	nowMs int64,
) {
	if price <= 0 || qty <= 0 || nowMs <= 0 ||
		math.IsNaN(price) || math.IsInf(price, 0) ||
		math.IsNaN(qty) || math.IsInf(qty, 0) {
		return
	}

	quoteVolume := price * qty
	if quoteVolume <= 0 || math.IsInf(quoteVolume, 0) || math.IsNaN(quoteVolume) {
		return
	}

	cfg := m.cfg
	lookbackMs := int64(cfg.VolumeLookbackSec) * 1000
	if lookbackMs < 1000 {
		lookbackMs = 10000
	}
	cutoffMs := nowMs - lookbackMs

	var shouldBuy bool
	var entryPrice float64
	var entryScore float64
	var entryAmount float64
	var buyerAvg float64

	m.mu.Lock()

	cs := m.GetOrCreateLocked(symbol)

	if cs.LastPrice <= 0 {
		cs.LastPrice = price
		cs.Sec10StartP = price
		cs.CurMinStartP = price
	}

	cs.CurMinVol += quoteVolume
	cs.Sec10Vol += quoteVolume
	cs.CurMinTrades++
	cs.Sec10Trades++

	buyVolume := 0.0
	if isBuy {
		buyVolume = quoteVolume
		cs.CurMinBuyVol += quoteVolume
		cs.Sec10BuyVol += quoteVolume
	}

	cs.LastPrice = price

	cs.RecentTicks = append(cs.RecentTicks, TickSample{
		TsMs:   nowMs,
		Price:  price,
		Vol:    quoteVolume,
		BuyVol: buyVolume,
	})

	// Remove expired ticks. Binance event timestamps are normally ordered,
	// but keep the window correct if a delayed/out-of-order event arrives.
	valid := cs.RecentTicks[:0]
	for _, tick := range cs.RecentTicks {
		if tick.TsMs >= cutoffMs && tick.TsMs <= nowMs {
			valid = append(valid, tick)
		}
	}
	cs.RecentTicks = valid

	// Protect memory if an exchange sends unusually dense bursts.
	if len(cs.RecentTicks) > 5000 {
		cs.RecentTicks = append(
			[]TickSample(nil),
			cs.RecentTicks[len(cs.RecentTicks)-3000:]...,
		)
	}

	instantBuyerPct := 50.0
	if cs.CurMinVol > 0 {
		instantBuyerPct = cs.CurMinBuyVol / cs.CurMinVol * 100
	}

	// Calculate live buyer pressure from the rolling window.
	var rollingVol float64
	var rollingBuyVol float64
	var rollingTrades int
	startPrice := price
	oldestTickMs := int64(0)

	for _, tick := range cs.RecentTicks {
		rollingVol += tick.Vol
		rollingBuyVol += tick.BuyVol
		rollingTrades++

		if oldestTickMs == 0 || tick.TsMs < oldestTickMs {
			oldestTickMs = tick.TsMs
			startPrice = tick.Price
		}
	}

	rollingBuyerPct := instantBuyerPct
	if rollingVol > 0 {
		rollingBuyerPct = rollingBuyVol / rollingVol * 100
	}

	buyerAvg = m.smoothBuyerPctLocked(cs, rollingBuyerPct)

	warmupNeed := int64(300)
	historyNeed := int64(cfg.HistoryMinutes * 60)
	if historyNeed < warmupNeed {
		warmupNeed = historyNeed
	}

	warmedUp := m.warmupSecondsLocked() >= warmupNeed &&
		len(cs.History) >= 5

	now := time.Now()

	canEvaluate := warmedUp &&
		nowMs-cs.LastEarlyCheck >= 250 &&
		!now.Before(cs.BlacklistUntil) &&
		!now.Before(cs.SoftRejectUntil)

	if canEvaluate {
		cs.LastEarlyCheck = nowMs

		if !m.tm.IsHalted() &&
			m.tm.OpenCount() < cfg.MaxOpenTrades &&
			!m.tm.HasOpenSymbol(symbol) {

			var historyVolume float64
			var historyTrades float64
			var historyCount int

			for _, bucket := range cs.History {
				if bucket.VolUSDT <= 0 {
					continue
				}
				historyVolume += bucket.VolUSDT
				historyTrades += float64(bucket.Trades)
				historyCount++
			}

			if historyCount > 0 && startPrice > 0 {
				avgMinuteVolume := historyVolume / float64(historyCount)
				avgMinuteTrades := historyTrades / float64(historyCount)

				windowSeconds := float64(cfg.VolumeLookbackSec)
				if windowSeconds <= 0 {
					windowSeconds = 10
				}

				avgWindowVolume := avgMinuteVolume * windowSeconds / 60
				avgWindowTrades := avgMinuteTrades * windowSeconds / 60

				if avgWindowVolume > 0 {
					volumeMult := rollingVol / avgWindowVolume
					tradeMult := float64(rollingTrades) /
						math.Max(avgWindowTrades, 1)

					priceUp := (price - startPrice) / startPrice * 100
					needVol := m.dynamicVolThreshold(priceUp)

					// Reject high-volume bursts without matching trade activity
					// or buyer pressure. Do not blacklist every weak signal.
					// SMART FAKE FILTER
					// Avoid long blacklisting on a single weak signal.

					// Keep the absolute short-term liquidity floor separate from the
					// 24-hour market eligibility filter. A zero value disables only
					// this additional floor; it never changes the volume multiplier.
					entryLiquidityOK := cfg.EntryLiquidityMinUSDT <= 0 ||
						rollingVol >= cfg.EntryLiquidityMinUSDT

					if entryLiquidityOK && volumeMult >= needVol {

						weakBuyer := rollingBuyerPct < cfg.EarlyBuyerPct
						weakTrades := tradeMult < cfg.TradeCountMult
						priceConfirmed := priceUp >= cfg.EarlyPriceUp

						// Strong fake evidence:
						// Price confirmed, but both buyer pressure and trade activity are weak.
						if priceConfirmed && weakBuyer && weakTrades {

							cs.BlacklistUntil = time.Now().Add(
								time.Duration(cfg.BlacklistMinutes) * time.Minute,
							)

							cs.SoftRejectUntil = time.Time{}
							cs.SoftRejectUsed = false

							Log(
								"[FAKE-INSTANT] %s Vol %.2fx Price +%.2f%% Buyer %.1f%% Trades %.2fx | BLACKLIST %dm",
								symbol,
								volumeMult,
								priceUp,
								rollingBuyerPct,
								tradeMult,
								cfg.BlacklistMinutes,
							)

						} else if priceConfirmed && (weakBuyer || weakTrades) {

							// Apply only one 15-second soft rejection per signal episode.
							if !cs.SoftRejectUsed {

								cs.SoftRejectUntil = time.Now().Add(15 * time.Second)
								cs.SoftRejectUsed = true

								Log(
									"[FAKE-WATCH] %s Vol %.2fx Price +%.2f%% Buyer %.1f%% Trades %.2fx | RETRY 15s",
									symbol,
									volumeMult,
									priceUp,
									rollingBuyerPct,
									tradeMult,
								)
							}

						} else if priceConfirmed && !weakBuyer && !weakTrades {

							// Signal recovered.
							cs.SoftRejectUntil = time.Time{}
							cs.SoftRejectUsed = false

							score := m.calcScore(
								volumeMult,
								priceUp,
								rollingBuyerPct,
								tradeMult,
								needVol,
							)

							if score >= float64(cfg.ScoreMinBuy) {

								shouldBuy = true
								entryPrice = price
								entryScore = score
								entryAmount = m.dynamicAmount(score, priceUp)

								Log(
									"[FAST_CATCH] %s Vol %.2fx Price +%.2f%% Buyer %.1f%% Trades %.2fx Score %.0f Amount %.2f",
									symbol,
									volumeMult,
									priceUp,
									rollingBuyerPct,
									tradeMult,
									score,
									entryAmount,
								)
							}

						} else {

							// Price confirmation disappeared.
							cs.SoftRejectUntil = time.Time{}
							cs.SoftRejectUsed = false
						}

					} else {

						// Volume spike condition disappeared.
						cs.SoftRejectUntil = time.Time{}
						cs.SoftRejectUsed = false

					}
				}
			}
		}
	}

	m.mu.Unlock()

	// Exit evaluation is independent of entry warmup.
	m.EvaluatePositionTick(symbol, price, buyerAvg)

	// Never block the WebSocket reader with an HTTP order request.
	if shouldBuy {
		m.launchBuy(symbol, entryPrice, entryScore, entryAmount)
	}
}

func (m *Market) EvaluatePositionTick(
	symbol string,
	currentPrice float64,
	buyerAvg float64,
) {
	if currentPrice <= 0 || math.IsNaN(currentPrice) || math.IsInf(currentPrice, 0) {
		return
	}

	sellerDanger := false

	if m.cfg.SellerBelow50 && buyerAvg < 50 {
		sellerDanger = true
	}

	if buyerAvg <= (100-m.cfg.SellerDanger) ||
		(100-buyerAvg) >= m.cfg.MegaSellerPct {
		sellerDanger = true
	}

	m.mu.Lock()
	if cs := m.coins[symbol]; cs != nil {
		cs.SellerDanger = sellerDanger
	}
	m.mu.Unlock()

	action, orderSnapshot := m.tm.UpdateAndCheckExit(
		symbol,
		currentPrice,
		buyerAvg,
		sellerDanger,
		func(peakPct float64) float64 {
			return m.trailingGapPct(peakPct, buyerAvg, sellerDanger)
		},
	)

	if action != "" && orderSnapshot != nil {
		go m.tm.TrySell(orderSnapshot, currentPrice, action)
	}
}

func (m *Market) ManagePositionsFallback() {
	orders := m.tm.AllOpen()

	for _, order := range orders {
		m.mu.RLock()

		cs := m.coins[order.Symbol]
		var currentPrice float64
		buyerAvg := 50.0

		if cs != nil && cs.LastPrice > 0 {
			currentPrice = cs.LastPrice

			instantBuyerPct := 50.0
			if cs.CurMinVol > 0 {
				instantBuyerPct = cs.CurMinBuyVol / cs.CurMinVol * 100
			}

			buyerAvg = m.smoothBuyerPctLocked(cs, instantBuyerPct)
		}

		m.mu.RUnlock()

		if currentPrice > 0 {
			m.EvaluatePositionTick(
				order.Symbol,
				currentPrice,
				buyerAvg,
			)
		}
	}
}

// Called by the minute scanner in main.go.
func (m *Market) CheckEntryLate(cs *CoinState) {
	if cs == nil || m == nil || m.cfg == nil || m.tm == nil {
		return
	}

	cfg := m.cfg
	nowMs := time.Now().UnixMilli()

	m.mu.Lock()

	current := m.coins[cs.Symbol]
	if current == nil {
		m.mu.Unlock()
		return
	}

	now := time.Now()

	if len(current.History) < 5 ||
		now.Before(current.BlacklistUntil) ||
		now.Before(current.SoftRejectUntil) ||
		current.LastPrice <= 0 ||
		current.CurMinStartP <= 0 {
		m.mu.Unlock()
		return
	}

	// Prevent late-entry and fast-entry paths from firing together.
	if nowMs-current.LastEarlyCheck < 250 {
		m.mu.Unlock()
		return
	}
	current.LastEarlyCheck = nowMs

	var totalVolume float64
	var totalTrades float64
	var count int

	for _, bucket := range current.History {
		if bucket.VolUSDT <= 0 {
			continue
		}
		totalVolume += bucket.VolUSDT
		totalTrades += float64(bucket.Trades)
		count++
	}

	if count == 0 {
		m.mu.Unlock()
		return
	}

	avgMinuteVolume := totalVolume / float64(count)
	avgMinuteTrades := totalTrades / float64(count)

	if avgMinuteVolume <= 0 {
		m.mu.Unlock()
		return
	}

	volumeMult := current.CurMinVol / avgMinuteVolume
	tradeMult := float64(current.CurMinTrades) /
		math.Max(avgMinuteTrades, 1)

	priceUp := (current.LastPrice - current.CurMinStartP) /
		current.CurMinStartP * 100

	instantBuyerPct := 50.0
	if current.CurMinVol > 0 {
		instantBuyerPct = current.CurMinBuyVol /
			current.CurMinVol * 100
	}

	buyerPct := m.smoothBuyerPctLocked(current, instantBuyerPct)

	symbol := current.Symbol
	lastPrice := current.LastPrice

	m.mu.Unlock()

	if volumeMult < cfg.LateVol1mMult ||
		priceUp < cfg.LatePriceUp ||
		buyerPct < cfg.LateBuyerPct ||
		tradeMult < cfg.TradeCountMult {
		return
	}

	score := m.calcScore(
		volumeMult,
		priceUp,
		buyerPct,
		tradeMult,
		cfg.LateVol1mMult,
	)

	if score < float64(cfg.ScoreMinBuy) {
		return
	}

	if m.tm.IsHalted() ||
		m.tm.OpenCount() >= cfg.MaxOpenTrades ||
		m.tm.HasOpenSymbol(symbol) {
		return
	}

	amount := m.dynamicAmount(score, priceUp)

	Log(
		"[LATE_1M] %s Vol %.2fx Price +%.2f%% Buyer %.1f%% Trades %.2fx Score %.0f Amount %.2f",
		symbol,
		volumeMult,
		priceUp,
		buyerPct,
		tradeMult,
		score,
		amount,
	)

	m.launchBuy(symbol, lastPrice, score, amount)
}

// package main

// import (
// 	"math"
// 	"sync"
// 	"time"
// )

// type MinuteBucket struct {
// 	VolUSDT    float64
// 	BuyVolUSDT float64
// 	Trades     int
// 	ClosePrice float64
// }

// type TickSample struct {
// 	TsMs   int64
// 	Price  float64
// 	Vol    float64
// 	BuyVol float64
// }

// type CoinState struct {
// 	Symbol          string
// 	LastPrice       float64
// 	QuoteVol24h     float64
// 	History         []MinuteBucket
// 	CurMinVol       float64
// 	CurMinBuyVol    float64
// 	CurMinTrades    int
// 	CurMinStartP    float64
// 	Sec10Vol        float64
// 	Sec10BuyVol     float64
// 	Sec10Trades     int
// 	Sec10StartP     float64
// 	RecentTicks     []TickSample
// 	BuyerHistory    []float64
// 	SellerDanger    bool
// 	BlacklistUntil  time.Time
// 	SoftRejectUntil time.Time
// 	SoftRejectUsed  bool
// 	LastEarlyCheck  int64
// 	EntryPending    bool
// }

// type Market struct {
// 	mu            sync.RWMutex
// 	coins         map[string]*CoinState
// 	cfg           *Config
// 	tm            *TradeManager
// 	WarmupSeconds int64
// }

// // SetWarmupSeconds updates scanner warmup progress under the market lock.
// func (m *Market) SetWarmupSeconds(seconds int64) {
// 	if m == nil {
// 		return
// 	}
// 	if seconds < 0 {
// 		seconds = 0
// 	}
// 	m.mu.Lock()
// 	m.WarmupSeconds = seconds
// 	m.mu.Unlock()
// }

// // warmupSecondsLocked must be called while m.mu is held.
// func (m *Market) warmupSecondsLocked() int64 {
// 	return m.WarmupSeconds
// }

// func NewMarket(cfg *Config, tm *TradeManager) *Market {
// 	if cfg == nil {
// 		panic("Market requires a non-nil Config")
// 	}
// 	if tm == nil {
// 		panic("Market requires a non-nil TradeManager")
// 	}
// 	return &Market{
// 		coins: make(map[string]*CoinState),
// 		cfg:   cfg,
// 		tm:    tm,
// 	}
// }

// // Caller must hold m.mu.
// func (m *Market) GetOrCreateLocked(symbol string) *CoinState {
// 	if cs, ok := m.coins[symbol]; ok {
// 		return cs
// 	}

// 	cs := &CoinState{
// 		Symbol:       symbol,
// 		History:      make([]MinuteBucket, 0, m.cfg.HistoryMinutes+2),
// 		RecentTicks:  make([]TickSample, 0, 128),
// 		BuyerHistory: make([]float64, 0, 32),
// 	}

// 	m.coins[symbol] = cs
// 	return cs
// }

// // BuyerHistory is sampled by main.go every 10 seconds.
// // Convert configured seconds into the closest available sample count.
// func (m *Market) smoothBuyerPctLocked(cs *CoinState, instantBuyPct float64) float64 {
// 	if instantBuyPct < 0 || instantBuyPct > 100 {
// 		instantBuyPct = 50
// 	}

// 	if m.cfg.BuyerUseDirect || len(cs.BuyerHistory) == 0 {
// 		return instantBuyPct
// 	}

// 	sampleCount := (m.cfg.BuyerSmoothSec + 9) / 10
// 	if sampleCount < 1 {
// 		sampleCount = 1
// 	}
// 	if sampleCount > len(cs.BuyerHistory) {
// 		sampleCount = len(cs.BuyerHistory)
// 	}

// 	start := len(cs.BuyerHistory) - sampleCount
// 	var sum float64
// 	var count int

// 	for _, value := range cs.BuyerHistory[start:] {
// 		if value < 0 || value > 100 {
// 			continue
// 		}
// 		if value >= m.cfg.BuyerSpikeIgnore {
// 			continue
// 		}
// 		sum += value
// 		count++
// 	}

// 	if count == 0 {
// 		return instantBuyPct
// 	}

// 	historyAvg := sum / float64(count)

// 	// Historical samples stabilize the signal; live pressure keeps it responsive.
// 	return historyAvg*0.5 + instantBuyPct*0.5
// }

// func (m *Market) dynamicVolThreshold(priceChangePct float64) float64 {
// 	cfg := m.cfg

// 	if priceChangePct >= cfg.LatePriceUp {
// 		return cfg.DynVolMin
// 	}
// 	if priceChangePct <= cfg.EarlyPriceUp {
// 		return cfg.DynVolMax
// 	}

// 	return cfg.DynVolBase
// }

// func (m *Market) dynamicAmount(score float64, priceChangePct float64) float64 {
// 	cfg := m.cfg

// 	if !cfg.AmountFlexible {
// 		return cfg.AmountPerTrade
// 	}

// 	if score >= 90 && priceChangePct >= cfg.LatePriceUp {
// 		return cfg.AmountMax
// 	}
// 	if score >= 80 {
// 		return cfg.AmountPerTrade
// 	}

// 	return cfg.AmountMin
// }

// // Score uses configurable entry thresholds instead of fixed market assumptions.
// func (m *Market) calcScore(
// 	volMult float64,
// 	priceUp float64,
// 	buyerPct float64,
// 	tradeMult float64,
// 	needVol float64,
// ) float64 {
// 	cfg := m.cfg

// 	if needVol <= 0 {
// 		needVol = 1
// 	}

// 	priceTarget := cfg.EarlyPriceUp
// 	if priceTarget <= 0 {
// 		priceTarget = 1
// 	}

// 	buyerTarget := cfg.EarlyBuyerPct
// 	if buyerTarget <= 0 {
// 		buyerTarget = 60
// 	}

// 	tradeTarget := cfg.TradeCountMult
// 	if tradeTarget <= 0 {
// 		tradeTarget = 1
// 	}

// 	volumeScore := clampFloat(volMult/needVol, 0, 1) * 40
// 	priceScore := clampFloat(priceUp/priceTarget, 0, 1) * 25
// 	buyerScore := clampFloat(buyerPct/buyerTarget, 0, 1) * 20
// 	tradeScore := clampFloat(tradeMult/tradeTarget, 0, 1) * 15

// 	return clampFloat(
// 		volumeScore+priceScore+buyerScore+tradeScore,
// 		0,
// 		100,
// 	)
// }

// func (m *Market) trailingGapPct(
// 	peakPct float64,
// 	buyerAvg float64,
// 	sellerDanger bool,
// ) float64 {
// 	cfg := m.cfg

// 	isDanger := sellerDanger || buyerAvg < cfg.BuyerAvgMin
// 	isJackpot := buyerAvg >= cfg.BuyerAvgMax && !isDanger

// 	if peakPct >= 300 {
// 		if isJackpot {
// 			return cfg.Trailing300Jackpot
// 		}
// 		if isDanger {
// 			return cfg.Trailing300Danger
// 		}
// 		return cfg.Trailing300Normal
// 	}

// 	if peakPct >= 100 {
// 		if isJackpot {
// 			return cfg.Trailing100Jackpot
// 		}
// 		if isDanger {
// 			return cfg.Trailing100Danger
// 		}
// 		return cfg.Trailing100Normal
// 	}

// 	if peakPct >= cfg.TrailingStart {
// 		if isJackpot {
// 			return cfg.JackpotTrailing
// 		}
// 		if isDanger {
// 			return cfg.RiskTrailing
// 		}
// 		return cfg.NormalTrailing
// 	}

// 	return 0
// }

// // launchBuy prevents fast-entry and late-entry paths from launching
// // duplicate goroutines for the same symbol while an attempt is in progress.
// // TradeManager remains the final authority for order reservations/cooldowns.
// func (m *Market) launchBuy(symbol string, price, score, amount float64) {
// 	if m == nil || m.tm == nil {
// 		return
// 	}

// 	m.mu.Lock()
// 	cs := m.coins[symbol]
// 	if cs == nil || cs.EntryPending {
// 		m.mu.Unlock()
// 		return
// 	}
// 	cs.EntryPending = true
// 	m.mu.Unlock()

// 	go func() {
// 		defer func() {
// 			m.mu.Lock()
// 			if current := m.coins[symbol]; current != nil {
// 				current.EntryPending = false
// 			}
// 			m.mu.Unlock()
// 		}()
// 		m.tm.TryBuy(symbol, price, score, amount)
// 	}()
// }

// func (m *Market) OnTradeTick(
// 	symbol string,
// 	price float64,
// 	qty float64,
// 	isBuy bool,
// 	nowMs int64,
// ) {
// 	if price <= 0 || qty <= 0 || nowMs <= 0 ||
// 		math.IsNaN(price) || math.IsInf(price, 0) ||
// 		math.IsNaN(qty) || math.IsInf(qty, 0) {
// 		return
// 	}

// 	quoteVolume := price * qty
// 	if quoteVolume <= 0 || math.IsInf(quoteVolume, 0) || math.IsNaN(quoteVolume) {
// 		return
// 	}

// 	cfg := m.cfg
// 	lookbackMs := int64(cfg.VolumeLookbackSec) * 1000
// 	if lookbackMs < 1000 {
// 		lookbackMs = 10000
// 	}
// 	cutoffMs := nowMs - lookbackMs

// 	var shouldBuy bool
// 	var entryPrice float64
// 	var entryScore float64
// 	var entryAmount float64
// 	var buyerAvg float64

// 	m.mu.Lock()

// 	cs := m.GetOrCreateLocked(symbol)

// 	if cs.LastPrice <= 0 {
// 		cs.LastPrice = price
// 		cs.Sec10StartP = price
// 		cs.CurMinStartP = price
// 	}

// 	cs.CurMinVol += quoteVolume
// 	cs.Sec10Vol += quoteVolume
// 	cs.CurMinTrades++
// 	cs.Sec10Trades++

// 	buyVolume := 0.0
// 	if isBuy {
// 		buyVolume = quoteVolume
// 		cs.CurMinBuyVol += quoteVolume
// 		cs.Sec10BuyVol += quoteVolume
// 	}

// 	cs.LastPrice = price

// 	cs.RecentTicks = append(cs.RecentTicks, TickSample{
// 		TsMs:   nowMs,
// 		Price:  price,
// 		Vol:    quoteVolume,
// 		BuyVol: buyVolume,
// 	})

// 	// Remove expired ticks.
// 	firstValid := 0
// 	for firstValid < len(cs.RecentTicks) &&
// 		cs.RecentTicks[firstValid].TsMs < cutoffMs {
// 		firstValid++
// 	}
// 	if firstValid > 0 {
// 		cs.RecentTicks = append(
// 			cs.RecentTicks[:0],
// 			cs.RecentTicks[firstValid:]...,
// 		)
// 	}

// 	// Protect memory if an exchange sends unusually dense bursts.
// 	if len(cs.RecentTicks) > 5000 {
// 		cs.RecentTicks = append(
// 			[]TickSample(nil),
// 			cs.RecentTicks[len(cs.RecentTicks)-3000:]...,
// 		)
// 	}

// 	instantBuyerPct := 50.0
// 	if cs.CurMinVol > 0 {
// 		instantBuyerPct = cs.CurMinBuyVol / cs.CurMinVol * 100
// 	}

// 	// Calculate live buyer pressure from the rolling window.
// 	var rollingVol float64
// 	var rollingBuyVol float64
// 	var rollingTrades int
// 	startPrice := price

// 	for i, tick := range cs.RecentTicks {
// 		rollingVol += tick.Vol
// 		rollingBuyVol += tick.BuyVol
// 		rollingTrades++

// 		if i == 0 {
// 			startPrice = tick.Price
// 		}
// 	}

// 	rollingBuyerPct := instantBuyerPct
// 	if rollingVol > 0 {
// 		rollingBuyerPct = rollingBuyVol / rollingVol * 100
// 	}

// 	buyerAvg = m.smoothBuyerPctLocked(cs, rollingBuyerPct)

// 	warmupNeed := int64(300)
// 	historyNeed := int64(cfg.HistoryMinutes * 60)
// 	if historyNeed < warmupNeed {
// 		warmupNeed = historyNeed
// 	}

// 	warmedUp := m.warmupSecondsLocked() >= warmupNeed &&
// 		len(cs.History) >= 5

// 	now := time.Now()

// 	canEvaluate := warmedUp &&
// 		nowMs-cs.LastEarlyCheck >= 250 &&
// 		!now.Before(cs.BlacklistUntil) &&
// 		!now.Before(cs.SoftRejectUntil)

// 	if canEvaluate {
// 		cs.LastEarlyCheck = nowMs

// 		if !m.tm.IsHalted() &&
// 			m.tm.OpenCount() < cfg.MaxOpenTrades &&
// 			!m.tm.HasOpenSymbol(symbol) {

// 			var historyVolume float64
// 			var historyTrades float64
// 			var historyCount int

// 			for _, bucket := range cs.History {
// 				if bucket.VolUSDT <= 0 {
// 					continue
// 				}
// 				historyVolume += bucket.VolUSDT
// 				historyTrades += float64(bucket.Trades)
// 				historyCount++
// 			}

// 			if historyCount > 0 && startPrice > 0 {
// 				avgMinuteVolume := historyVolume / float64(historyCount)
// 				avgMinuteTrades := historyTrades / float64(historyCount)

// 				windowSeconds := float64(cfg.VolumeLookbackSec)
// 				if windowSeconds <= 0 {
// 					windowSeconds = 10
// 				}

// 				avgWindowVolume := avgMinuteVolume * windowSeconds / 60
// 				avgWindowTrades := avgMinuteTrades * windowSeconds / 60

// 				if avgWindowVolume > 0 {
// 					volumeMult := rollingVol / avgWindowVolume
// 					tradeMult := float64(rollingTrades) /
// 						math.Max(avgWindowTrades, 1)

// 					priceUp := (price - startPrice) / startPrice * 100
// 					needVol := m.dynamicVolThreshold(priceUp)

// 					liquidityOK := rollingVol >= cfg.LiquidityMinUSDT*
// 						windowSeconds/60

// 					// Reject high-volume bursts without matching trade activity
// 					// or buyer pressure. Do not blacklist every weak signal.
// 					// SMART FAKE FILTER
// 					// Avoid long blacklisting on a single weak signal.

// 					if liquidityOK && volumeMult >= needVol {

// 						weakBuyer := rollingBuyerPct < cfg.EarlyBuyerPct
// 						weakTrades := tradeMult < cfg.TradeCountMult
// 						priceConfirmed := priceUp >= cfg.EarlyPriceUp

// 						// Strong fake evidence:
// 						// Price confirmed, but both buyer pressure and trade activity are weak.
// 						if priceConfirmed && weakBuyer && weakTrades {

// 							cs.BlacklistUntil = time.Now().Add(
// 								time.Duration(cfg.BlacklistMinutes) * time.Minute,
// 							)

// 							cs.SoftRejectUntil = time.Time{}
// 							cs.SoftRejectUsed = false

// 							Log(
// 								"[FAKE-INSTANT] %s Vol %.2fx Price +%.2f%% Buyer %.1f%% Trades %.2fx | BLACKLIST %dm",
// 								symbol,
// 								volumeMult,
// 								priceUp,
// 								rollingBuyerPct,
// 								tradeMult,
// 								cfg.BlacklistMinutes,
// 							)

// 						} else if priceConfirmed && (weakBuyer || weakTrades) {

// 							// Apply only one 15-second soft rejection per signal episode.
// 							if !cs.SoftRejectUsed {

// 								cs.SoftRejectUntil = time.Now().Add(15 * time.Second)
// 								cs.SoftRejectUsed = true

// 								Log(
// 									"[FAKE-WATCH] %s Vol %.2fx Price +%.2f%% Buyer %.1f%% Trades %.2fx | RETRY 15s",
// 									symbol,
// 									volumeMult,
// 									priceUp,
// 									rollingBuyerPct,
// 									tradeMult,
// 								)
// 							}

// 						} else if priceConfirmed && !weakBuyer && !weakTrades {

// 							// Signal recovered.
// 							cs.SoftRejectUntil = time.Time{}
// 							cs.SoftRejectUsed = false

// 							score := m.calcScore(
// 								volumeMult,
// 								priceUp,
// 								rollingBuyerPct,
// 								tradeMult,
// 								needVol,
// 							)

// 							if score >= float64(cfg.ScoreMinBuy) {

// 								shouldBuy = true
// 								entryPrice = price
// 								entryScore = score
// 								entryAmount = m.dynamicAmount(score, priceUp)

// 								Log(
// 									"[FAST_CATCH] %s Vol %.2fx Price +%.2f%% Buyer %.1f%% Trades %.2fx Score %.0f Amount %.2f",
// 									symbol,
// 									volumeMult,
// 									priceUp,
// 									rollingBuyerPct,
// 									tradeMult,
// 									score,
// 									entryAmount,
// 								)
// 							}

// 						} else {

// 							// Price confirmation disappeared.
// 							cs.SoftRejectUntil = time.Time{}
// 							cs.SoftRejectUsed = false
// 						}

// 					} else {

// 						// Volume spike condition disappeared.
// 						cs.SoftRejectUntil = time.Time{}
// 						cs.SoftRejectUsed = false

// 					}
// 				}
// 			}
// 		}
// 	}

// 	m.mu.Unlock()

// 	// Exit evaluation is independent of entry warmup.
// 	m.EvaluatePositionTick(symbol, price, buyerAvg)

// 	// Never block the WebSocket reader with an HTTP order request.
// 	if shouldBuy {
// 		m.launchBuy(symbol, entryPrice, entryScore, entryAmount)
// 	}
// }

// func (m *Market) EvaluatePositionTick(
// 	symbol string,
// 	currentPrice float64,
// 	buyerAvg float64,
// ) {
// 	if currentPrice <= 0 || math.IsNaN(currentPrice) || math.IsInf(currentPrice, 0) {
// 		return
// 	}

// 	sellerDanger := false

// 	if m.cfg.SellerBelow50 && buyerAvg < 50 {
// 		sellerDanger = true
// 	}

// 	if buyerAvg <= (100-m.cfg.SellerDanger) ||
// 		(100-buyerAvg) >= m.cfg.MegaSellerPct {
// 		sellerDanger = true
// 	}

// 	m.mu.Lock()
// 	if cs := m.coins[symbol]; cs != nil {
// 		cs.SellerDanger = sellerDanger
// 	}
// 	m.mu.Unlock()

// 	action, orderSnapshot := m.tm.UpdateAndCheckExit(
// 		symbol,
// 		currentPrice,
// 		buyerAvg,
// 		sellerDanger,
// 		func(peakPct float64) float64 {
// 			return m.trailingGapPct(peakPct, buyerAvg, sellerDanger)
// 		},
// 	)

// 	if action != "" && orderSnapshot != nil {
// 		go m.tm.TrySell(orderSnapshot, currentPrice, action)
// 	}
// }

// func (m *Market) ManagePositionsFallback() {
// 	orders := m.tm.AllOpen()

// 	for _, order := range orders {
// 		m.mu.RLock()

// 		cs := m.coins[order.Symbol]
// 		var currentPrice float64
// 		buyerAvg := 50.0

// 		if cs != nil && cs.LastPrice > 0 {
// 			currentPrice = cs.LastPrice

// 			instantBuyerPct := 50.0
// 			if cs.CurMinVol > 0 {
// 				instantBuyerPct = cs.CurMinBuyVol / cs.CurMinVol * 100
// 			}

// 			buyerAvg = m.smoothBuyerPctLocked(cs, instantBuyerPct)
// 		}

// 		m.mu.RUnlock()

// 		if currentPrice > 0 {
// 			m.EvaluatePositionTick(
// 				order.Symbol,
// 				currentPrice,
// 				buyerAvg,
// 			)
// 		}
// 	}
// }

// // Called by the minute scanner in main.go.
// func (m *Market) CheckEntryLate(cs *CoinState) {
// 	if cs == nil || m == nil || m.cfg == nil || m.tm == nil {
// 		return
// 	}

// 	cfg := m.cfg
// 	nowMs := time.Now().UnixMilli()

// 	m.mu.Lock()

// 	current := m.coins[cs.Symbol]
// 	if current == nil {
// 		m.mu.Unlock()
// 		return
// 	}

// 	now := time.Now()

// 	if len(current.History) < 5 ||
// 		now.Before(current.BlacklistUntil) ||
// 		now.Before(current.SoftRejectUntil) ||
// 		current.LastPrice <= 0 ||
// 		current.CurMinStartP <= 0 {
// 		m.mu.Unlock()
// 		return
// 	}

// 	// Prevent late-entry and fast-entry paths from firing together.
// 	if nowMs-current.LastEarlyCheck < 250 {
// 		m.mu.Unlock()
// 		return
// 	}
// 	current.LastEarlyCheck = nowMs

// 	var totalVolume float64
// 	var totalTrades float64
// 	var count int

// 	for _, bucket := range current.History {
// 		if bucket.VolUSDT <= 0 {
// 			continue
// 		}
// 		totalVolume += bucket.VolUSDT
// 		totalTrades += float64(bucket.Trades)
// 		count++
// 	}

// 	if count == 0 {
// 		m.mu.Unlock()
// 		return
// 	}

// 	avgMinuteVolume := totalVolume / float64(count)
// 	avgMinuteTrades := totalTrades / float64(count)

// 	if avgMinuteVolume <= 0 {
// 		m.mu.Unlock()
// 		return
// 	}

// 	volumeMult := current.CurMinVol / avgMinuteVolume
// 	tradeMult := float64(current.CurMinTrades) /
// 		math.Max(avgMinuteTrades, 1)

// 	priceUp := (current.LastPrice - current.CurMinStartP) /
// 		current.CurMinStartP * 100

// 	instantBuyerPct := 50.0
// 	if current.CurMinVol > 0 {
// 		instantBuyerPct = current.CurMinBuyVol /
// 			current.CurMinVol * 100
// 	}

// 	buyerPct := m.smoothBuyerPctLocked(current, instantBuyerPct)

// 	symbol := current.Symbol
// 	lastPrice := current.LastPrice

// 	m.mu.Unlock()

// 	if volumeMult < cfg.LateVol1mMult ||
// 		priceUp < cfg.LatePriceUp ||
// 		buyerPct < cfg.LateBuyerPct ||
// 		tradeMult < cfg.TradeCountMult {
// 		return
// 	}

// 	score := m.calcScore(
// 		volumeMult,
// 		priceUp,
// 		buyerPct,
// 		tradeMult,
// 		cfg.LateVol1mMult,
// 	)

// 	if score < float64(cfg.ScoreMinBuy) {
// 		return
// 	}

// 	if m.tm.IsHalted() ||
// 		m.tm.OpenCount() >= cfg.MaxOpenTrades ||
// 		m.tm.HasOpenSymbol(symbol) {
// 		return
// 	}

// 	amount := m.dynamicAmount(score, priceUp)

// 	Log(
// 		"[LATE_1M] %s Vol %.2fx Price +%.2f%% Buyer %.1f%% Trades %.2fx Score %.0f Amount %.2f",
// 		symbol,
// 		volumeMult,
// 		priceUp,
// 		buyerPct,
// 		tradeMult,
// 		score,
// 		amount,
// 	)

// 	m.launchBuy(symbol, lastPrice, score, amount)
// }
