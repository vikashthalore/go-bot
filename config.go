package main

import (
	"math"
	"os"
	"strconv"
	"strings"

	"github.com/joho/godotenv"
)

type Config struct {
	APIKey        string
	APISecret     string
	BaseURL       string
	WSURL         string
	WSURLBackup   string
	QuoteCurrency string
	ServerName    string
	ServerRegion  string

	ControlAddr  string
	ControlToken string

	// MONEY
	MaxOpenTrades     int
	MinOpenTrades     int
	AmountPerTrade    float64
	AmountMin         float64
	AmountMax         float64
	AmountFlexible    bool
	TotalCapital      float64
	DailyMaxLossPct   float64
	DailyMaxLossUSDT  float64
	DailyMaxProfitPct float64
	MaxBuyPerMin      int

	// CAPITAL / EXPOSURE CONTROL
	CapitalReservePct float64
	MaxExposurePct    float64
	MaxPositionPct    float64
	MaxDailyTrades    int

	// DYNAMIC VOLUME
	DynVolMin          float64
	DynVolMax          float64
	DynVolBase         float64
	VolumeLookbackSec  int
	VolumeSmoothSec    int
	VolatilityHighMult float64
	VolatilityLowMult  float64

	// SMART BUYER / SELLER
	BuyerSmoothSec   int
	BuyerUseDirect   bool
	BuyerAvgMin      float64
	BuyerAvgMax      float64
	BuyerSpikeIgnore float64
	SellerDanger     float64
	SellerBelow50    bool

	// ENTRY
	LiquidityRefreshSec   int
	HistoryMinutes        int
	EarlyPriceUp          float64
	EarlyBuyerPct         float64
	EarlyVol10sMult       float64
	LateVol1mMult         float64
	LatePriceUp           float64
	LateBuyerPct          float64
	TradeCountMult        float64
	LiquidityMinUSDT      float64
	EntryLiquidityMinUSDT float64
	SlippageMaxPct        float64
	BlacklistMinutes      int
	ScoreMinBuy           int

	// EXIT
	StopLossPct          float64
	StopLossDynamic      bool
	StopLossMin          float64
	StopLossMax          float64
	TrailingStart        float64
	TrailingStartDynamic bool
	RiskTrailing         float64
	NormalTrailing       float64
	JackpotTrailing      float64
	Trailing100Danger    float64
	Trailing100Normal    float64
	Trailing100Jackpot   float64
	Trailing300Danger    float64
	Trailing300Normal    float64
	Trailing300Jackpot   float64
	MegaSellerPct        float64
	MaxHoldHours         float64
	MinHoldSec           float64

	// BREAKEVEN
	BreakevenTrigPct float64
	BreakevenLockPct float64

	// EXECUTION
	MaxRetry         int
	RetryDelayMs     int
	BalanceCheck     bool
	OrderTracking    bool
	OrderTimeoutMs   int
	WSReconnectMs    int
	WSPingSec        int
	ErrorAutoRestart bool

	// ORDER RECONCILIATION
	OrderReconcileAttempts int
	OrderReconcileDelayMs  int
	EmergencyHaltOnUnknown bool
}

func loadConfig() *Config {
	_ = godotenv.Load()

	getF := func(key string, def float64) float64 {
		value := strings.TrimSpace(os.Getenv(key))
		if value == "" {
			return def
		}

		parsed, err := strconv.ParseFloat(value, 64)
		if err != nil || math.IsNaN(parsed) || math.IsInf(parsed, 0) {
			return def
		}

		return parsed
	}

	getI := func(key string, def int) int {
		value := strings.TrimSpace(os.Getenv(key))
		if value == "" {
			return def
		}

		parsed, err := strconv.Atoi(value)
		if err != nil {
			return def
		}

		return parsed
	}

	getB := func(key string, def bool) bool {
		value := strings.TrimSpace(os.Getenv(key))
		if value == "" {
			return def
		}

		parsed, err := strconv.ParseBool(value)
		if err != nil {
			return def
		}

		return parsed
	}

	getS := func(key, def string) string {
		value := strings.TrimSpace(os.Getenv(key))
		if value == "" {
			return def
		}

		return value
	}

	c := &Config{
		APIKey:        getS("BINANCE_API_KEY", ""),
		APISecret:     getS("BINANCE_SECRET_KEY", ""),
		BaseURL:       getS("BINANCE_BASE_URL", "https://api.binance.com"),
		WSURL:         getS("BINANCE_WS_URL", "wss://data-stream.binance.vision/ws"),
		WSURLBackup:   getS("BINANCE_WS_URL_BACKUP", "wss://stream.binance.com:9443/ws"),
		QuoteCurrency: getS("QUOTE_CURRENCY", "USDT"),
		ServerName:    getS("SERVER_NAME", "AWS_Singapore"),
		ServerRegion:  getS("SERVER_REGION", "ap-southeast-1"),

		ControlAddr:  getS("BOT_CONTROL_ADDR", "127.0.0.1:8088"),
		ControlToken: getS("BOT_CONTROL_TOKEN", ""),

		// MONEY
		MaxOpenTrades:     getI("MAX_OPEN_TRADES", 15),
		MinOpenTrades:     getI("MIN_OPEN_TRADES", 0),
		AmountPerTrade:    getF("AMOUNT_PER_TRADE_USDT", 5),
		AmountMin:         getF("AMOUNT_MIN_USDT", 5),
		AmountMax:         getF("AMOUNT_MAX_USDT", 50),
		AmountFlexible:    getB("AMOUNT_FLEXIBLE", true),
		TotalCapital:      getF("TOTAL_CAPITAL_USDT", 500),
		DailyMaxLossPct:   getF("DAILY_MAX_LOSS_PCT", 15),
		DailyMaxLossUSDT:  getF("DAILY_MAX_LOSS_USDT", 75),
		DailyMaxProfitPct: getF("DAILY_MAX_PROFIT_PCT", 100),
		MaxBuyPerMin:      getI("MAX_BUY_PER_MIN", 3),

		// CAPITAL / EXPOSURE
		CapitalReservePct: getF("CAPITAL_RESERVE_PCT", 10),
		MaxExposurePct:    getF("MAX_EXPOSURE_PCT", 90),
		MaxPositionPct:    getF("MAX_POSITION_PCT", 20),
		MaxDailyTrades:    getI("MAX_DAILY_TRADES", 0),

		// DYNAMIC VOLUME
		DynVolMin:          getF("DYNAMIC_VOLUME_MIN", 2.0),
		DynVolMax:          getF("DYNAMIC_VOLUME_MAX", 4.5),
		DynVolBase:         getF("DYNAMIC_VOLUME_BASE", 2.8),
		VolumeLookbackSec:  getI("VOLUME_LOOKBACK_SEC", 10),
		VolumeSmoothSec:    getI("VOLUME_SMOOTH_SEC", 5),
		VolatilityHighMult: getF("VOLATILITY_HIGH_MULT", 1.2),
		VolatilityLowMult:  getF("VOLATILITY_LOW_MULT", 0.8),

		// SMART BUYER / SELLER
		BuyerSmoothSec:   getI("BUYER_SELLER_SMOOTH_SEC", 5),
		BuyerUseDirect:   getB("BUYER_SELLER_USE_DIRECT", false),
		BuyerAvgMin:      getF("BUYER_AVG_MIN", 48),
		BuyerAvgMax:      getF("BUYER_AVG_MAX", 88),
		BuyerSpikeIgnore: getF("BUYER_SPIKE_IGNORE_PCT", 80),
		SellerDanger:     getF("SELLER_AVG_DANGER", 70),
		SellerBelow50:    getB("SELLER_1MIN_BELOW_50", true),

		// ENTRY
		LiquidityRefreshSec:   getI("LIQUIDITY_REFRESH_SECONDS", 30),
		HistoryMinutes:        getI("HISTORY_MINUTES", 7),
		EarlyPriceUp:          getF("EARLY_PRICE_UP", 0.3),
		EarlyBuyerPct:         getF("EARLY_BUYER_PCT", 64),
		EarlyVol10sMult:       getF("EARLY_VOL_10S_MULT", 2.6),
		LateVol1mMult:         getF("LATE_VOLUME_1MIN", 8),
		LatePriceUp:           getF("LATE_PRICE_UP", 1.5),
		LateBuyerPct:          getF("LATE_BUYER_PCT", 60),
		TradeCountMult:        getF("TRADE_COUNT_MULTIPLIER", 2.5),
		LiquidityMinUSDT:      getF("LIQUIDITY_MIN_USDT", 200000),
		EntryLiquidityMinUSDT: getF("ENTRY_LIQUIDITY_MIN_USDT", 1000),
		SlippageMaxPct:        getF("SLIPPAGE_MAX_PCT", 0.5),
		BlacklistMinutes:      getI("FAKE_BLACKLIST_MINUTES", 40),
		ScoreMinBuy:           getI("SCORE_MIN_BUY", 66),

		// EXIT
		StopLossPct:          getF("STOP_LOSS_PCT", 7),
		StopLossDynamic:      getB("STOP_LOSS_DYNAMIC", true),
		StopLossMin:          getF("STOP_LOSS_MIN", 5),
		StopLossMax:          getF("STOP_LOSS_MAX", 10),
		TrailingStart:        getF("TRAILING_START_PCT", 15),
		TrailingStartDynamic: getB("TRAILING_START_DYNAMIC", true),
		RiskTrailing:         getF("RISK_TRAILING_SELLER_HIGH", 5),
		NormalTrailing:       getF("NORMAL_TRAILING", 8),
		JackpotTrailing:      getF("JACKPOT_TRAILING_BUYER_HIGH", 15),
		Trailing100Danger:    getF("TRAILING_100_300_DANGER", 10),
		Trailing100Normal:    getF("TRAILING_100_300_NORMAL", 15),
		Trailing100Jackpot:   getF("TRAILING_100_300_JACKPOT", 25),
		Trailing300Danger:    getF("TRAILING_300_PLUS_DANGER", 15),
		Trailing300Normal:    getF("TRAILING_300_PLUS_NORMAL", 25),
		Trailing300Jackpot:   getF("TRAILING_300_PLUS_JACKPOT", 35),
		MegaSellerPct:        getF("MEGA_SELLER_PCT", 80),
		MaxHoldHours:         getF("MAX_HOLD_HOURS", 24),
		MinHoldSec:           getF("MIN_HOLD_SEC", 30),

		// BREAKEVEN
		BreakevenTrigPct: getF("BREAKEVEN_TRIG_PCT", 2.8),
		BreakevenLockPct: getF("BREAKEVEN_LOCK_PCT", 0.4),

		// EXECUTION
		MaxRetry:      getI("MAX_RETRY", 3),
		RetryDelayMs:  getI("RETRY_DELAY_MS", 150),
		BalanceCheck:  getB("BALANCE_CHECK", false),
		OrderTracking: getB("ORDER_TRACKING", true),
		// OrderTimeoutMs:   getI("ORDER_TIMEOUT_MS", 2000),
		OrderTimeoutMs:   getI("ORDER_TIMEOUT_MS", 8000),
		WSReconnectMs:    getI("WS_RECONNECT_MS", 500),
		WSPingSec:        getI("WS_PING_SEC", 30),
		ErrorAutoRestart: getB("ERROR_AUTO_RESTART", true),

		// ORDER RECONCILIATION
		// OrderReconcileAttempts: getI("ORDER_RECONCILE_ATTEMPTS", 3),
		OrderReconcileAttempts: getI("ORDER_RECONCILE_ATTEMPTS", 6),
		// OrderReconcileDelayMs:  getI("ORDER_RECONCILE_DELAY_MS", 500),
		OrderReconcileDelayMs:  getI("ORDER_RECONCILE_DELAY_MS", 1000),
		EmergencyHaltOnUnknown: getB("EMERGENCY_HALT_ON_UNKNOWN_ORDER", false),
	}

	normalizeConfig(c)
	return c
}

// normalizeConfig prevents invalid environment values from
// creating unsafe amounts, invalid thresholds or timer problems.
func normalizeConfig(c *Config) {
	if c == nil {
		return
	}

	// MONEY
	c.MaxOpenTrades = clampInt(c.MaxOpenTrades, 1, 100)
	c.MinOpenTrades = clampInt(c.MinOpenTrades, 0, c.MaxOpenTrades)

	c.AmountMin = clampFloat(c.AmountMin, 0.01, 1000000)
	c.AmountMax = clampFloat(c.AmountMax, c.AmountMin, 1000000)
	c.AmountPerTrade = clampFloat(c.AmountPerTrade, c.AmountMin, c.AmountMax)

	c.TotalCapital = clampFloat(c.TotalCapital, 0.01, 1000000000)
	c.DailyMaxLossPct = clampFloat(c.DailyMaxLossPct, 0, 100)
	c.DailyMaxLossUSDT = clampFloat(c.DailyMaxLossUSDT, 0, 1000000000)
	c.DailyMaxProfitPct = clampFloat(c.DailyMaxProfitPct, 0, 10000)
	c.MaxBuyPerMin = clampInt(c.MaxBuyPerMin, 1, 60)

	// CAPITAL / EXPOSURE
	c.CapitalReservePct = clampFloat(c.CapitalReservePct, 0, 90)
	c.MaxExposurePct = clampFloat(c.MaxExposurePct, 1, 100-c.CapitalReservePct)
	c.MaxPositionPct = clampFloat(c.MaxPositionPct, 0.1, 100-c.CapitalReservePct)
	c.MaxDailyTrades = clampInt(c.MaxDailyTrades, 0, 100000)

	// DYNAMIC VOLUME
	c.DynVolMin = clampFloat(c.DynVolMin, 0.01, 1000)
	c.DynVolMax = clampFloat(c.DynVolMax, c.DynVolMin, 1000)
	c.DynVolBase = clampFloat(c.DynVolBase, c.DynVolMin, c.DynVolMax)

	c.VolumeLookbackSec = clampInt(c.VolumeLookbackSec, 2, 300)
	c.VolumeSmoothSec = clampInt(c.VolumeSmoothSec, 1, 120)
	c.VolatilityHighMult = clampFloat(c.VolatilityHighMult, 0.01, 100)
	c.VolatilityLowMult = clampFloat(c.VolatilityLowMult, 0.01, 100)

	// BUYER / SELLER
	c.BuyerSmoothSec = clampInt(c.BuyerSmoothSec, 1, 300)
	c.BuyerAvgMin = clampFloat(c.BuyerAvgMin, 0, 100)
	c.BuyerAvgMax = clampFloat(c.BuyerAvgMax, c.BuyerAvgMin, 100)
	c.BuyerSpikeIgnore = clampFloat(c.BuyerSpikeIgnore, 0, 100)
	c.SellerDanger = clampFloat(c.SellerDanger, 0, 100)

	// ENTRY
	c.LiquidityRefreshSec = clampInt(c.LiquidityRefreshSec, 10, 3600)
	c.HistoryMinutes = clampInt(c.HistoryMinutes, 1, 60)
	c.EarlyPriceUp = clampFloat(c.EarlyPriceUp, 0, 1000)
	c.EarlyBuyerPct = clampFloat(c.EarlyBuyerPct, 0, 100)
	c.EarlyVol10sMult = clampFloat(c.EarlyVol10sMult, 0.01, 1000)
	c.LateVol1mMult = clampFloat(c.LateVol1mMult, 0.01, 1000)
	c.LatePriceUp = clampFloat(c.LatePriceUp, 0, 1000)
	c.LateBuyerPct = clampFloat(c.LateBuyerPct, 0, 100)
	c.TradeCountMult = clampFloat(c.TradeCountMult, 0.01, 1000)
	c.LiquidityMinUSDT = clampFloat(c.LiquidityMinUSDT, 0, 1000000000)
	c.EntryLiquidityMinUSDT = clampFloat(c.EntryLiquidityMinUSDT, 0, 1000000000)
	c.SlippageMaxPct = clampFloat(c.SlippageMaxPct, 0, 10)
	c.BlacklistMinutes = clampInt(c.BlacklistMinutes, 0, 1440)
	c.ScoreMinBuy = clampInt(c.ScoreMinBuy, 0, 100)

	// EXIT
	c.StopLossPct = clampFloat(c.StopLossPct, 0.1, 50)
	c.StopLossMin = clampFloat(c.StopLossMin, 0.1, 50)
	c.StopLossMax = clampFloat(c.StopLossMax, c.StopLossMin, 50)
	c.StopLossPct = clampFloat(c.StopLossPct, c.StopLossMin, c.StopLossMax)

	c.TrailingStart = clampFloat(c.TrailingStart, 0, 1000)
	c.RiskTrailing = clampFloat(c.RiskTrailing, 0.1, 100)
	c.NormalTrailing = clampFloat(c.NormalTrailing, 0.1, 100)
	c.JackpotTrailing = clampFloat(c.JackpotTrailing, 0.1, 100)

	c.Trailing100Danger = clampFloat(c.Trailing100Danger, 0.1, 100)
	c.Trailing100Normal = clampFloat(c.Trailing100Normal, 0.1, 100)
	c.Trailing100Jackpot = clampFloat(c.Trailing100Jackpot, 0.1, 100)

	c.Trailing300Danger = clampFloat(c.Trailing300Danger, 0.1, 100)
	c.Trailing300Normal = clampFloat(c.Trailing300Normal, 0.1, 100)
	c.Trailing300Jackpot = clampFloat(c.Trailing300Jackpot, 0.1, 100)

	c.MegaSellerPct = clampFloat(c.MegaSellerPct, 0, 100)
	c.MaxHoldHours = clampFloat(c.MaxHoldHours, 0, 8760)
	c.MinHoldSec = clampFloat(c.MinHoldSec, 0, 3600)

	// BREAKEVEN
	c.BreakevenTrigPct = clampFloat(c.BreakevenTrigPct, 0, 1000)
	c.BreakevenLockPct = clampFloat(c.BreakevenLockPct, 0, 100)

	// EXECUTION
	c.MaxRetry = clampInt(c.MaxRetry, 1, 10)
	c.RetryDelayMs = clampInt(c.RetryDelayMs, 0, 10000)
	c.OrderTimeoutMs = clampInt(c.OrderTimeoutMs, 500, 60000)
	c.WSReconnectMs = clampInt(c.WSReconnectMs, 200, 60000)
	c.WSPingSec = clampInt(c.WSPingSec, 5, 180)

	// ORDER RECONCILIATION
	c.OrderReconcileAttempts = clampInt(c.OrderReconcileAttempts, 1, 10)
	c.OrderReconcileDelayMs = clampInt(c.OrderReconcileDelayMs, 100, 10000)

	// BASIC STRING NORMALIZATION
	c.BaseURL = strings.TrimRight(strings.TrimSpace(c.BaseURL), "/")
	c.WSURL = strings.TrimSpace(c.WSURL)
	c.WSURLBackup = strings.TrimSpace(c.WSURLBackup)
	c.QuoteCurrency = strings.ToUpper(strings.TrimSpace(c.QuoteCurrency))
}

func clampFloat(value, min, max float64) float64 {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return min
	}
	if value < min {
		return min
	}
	if value > max {
		return max
	}
	return value
}

func clampInt(value, min, max int) int {
	if value < min {
		return min
	}
	if value > max {
		return max
	}
	return value
}

// package main

// import (
// 	"math"
// 	"os"
// 	"strconv"
// 	"strings"

// 	"github.com/joho/godotenv"
// )

// type Config struct {
// 	APIKey        string
// 	APISecret     string
// 	BaseURL       string
// 	WSURL         string
// 	WSURLBackup   string
// 	QuoteCurrency string
// 	ServerName    string
// 	ServerRegion  string

// 	ControlAddr  string
//     ControlToken string

// 	// MONEY
// 	MaxOpenTrades     int
// 	MinOpenTrades     int
// 	AmountPerTrade    float64
// 	AmountMin         float64
// 	AmountMax         float64
// 	AmountFlexible    bool
// 	TotalCapital      float64
// 	DailyMaxLossPct   float64
// 	DailyMaxLossUSDT  float64
// 	DailyMaxProfitPct float64
// 	MaxBuyPerMin      int

// 	// CAPITAL / EXPOSURE CONTROL
// 	CapitalReservePct float64
// 	MaxExposurePct    float64
// 	MaxPositionPct    float64
// 	MaxDailyTrades    int

// 	// DYNAMIC VOLUME
// 	DynVolMin          float64
// 	DynVolMax          float64
// 	DynVolBase         float64
// 	VolumeLookbackSec  int
// 	VolumeSmoothSec    int
// 	VolatilityHighMult float64
// 	VolatilityLowMult  float64

// 	// SMART BUYER / SELLER
// 	BuyerSmoothSec   int
// 	BuyerUseDirect   bool
// 	BuyerAvgMin      float64
// 	BuyerAvgMax      float64
// 	BuyerSpikeIgnore float64
// 	SellerDanger     float64
// 	SellerBelow50    bool

// 	// ENTRY
// 	LiquidityRefreshSec int
// 	HistoryMinutes   int
// 	EarlyPriceUp     float64
// 	EarlyBuyerPct    float64
// 	EarlyVol10sMult  float64
// 	LateVol1mMult    float64
// 	LatePriceUp      float64
// 	LateBuyerPct     float64
// 	TradeCountMult   float64
// 	LiquidityMinUSDT float64
// 	SlippageMaxPct   float64
// 	BlacklistMinutes int
// 	ScoreMinBuy      int

// 	// EXIT
// 	StopLossPct          float64
// 	StopLossDynamic      bool
// 	StopLossMin          float64
// 	StopLossMax          float64
// 	TrailingStart        float64
// 	TrailingStartDynamic bool
// 	RiskTrailing         float64
// 	NormalTrailing       float64
// 	JackpotTrailing      float64
// 	Trailing100Danger    float64
// 	Trailing100Normal    float64
// 	Trailing100Jackpot   float64
// 	Trailing300Danger    float64
// 	Trailing300Normal    float64
// 	Trailing300Jackpot   float64
// 	MegaSellerPct        float64
// 	MaxHoldHours         float64
// 	MinHoldSec           float64

// 	// BREAKEVEN
// 	BreakevenTrigPct float64
// 	BreakevenLockPct float64

// 	// EXECUTION
// 	MaxRetry         int
// 	RetryDelayMs     int
// 	BalanceCheck     bool
// 	OrderTracking    bool
// 	OrderTimeoutMs   int
// 	WSReconnectMs    int
// 	WSPingSec        int
// 	ErrorAutoRestart bool

// 	// ORDER RECONCILIATION
// 	OrderReconcileAttempts int
// 	OrderReconcileDelayMs  int
// 	EmergencyHaltOnUnknown bool
// }

// func loadConfig() *Config {
// 	_ = godotenv.Load()

// 	getF := func(key string, def float64) float64 {
// 		value := strings.TrimSpace(os.Getenv(key))
// 		if value == "" {
// 			return def
// 		}

// 		parsed, err := strconv.ParseFloat(value, 64)
// 		if err != nil || math.IsNaN(parsed) || math.IsInf(parsed, 0) {
// 			return def
// 		}

// 		return parsed
// 	}

// 	getI := func(key string, def int) int {
// 		value := strings.TrimSpace(os.Getenv(key))
// 		if value == "" {
// 			return def
// 		}

// 		parsed, err := strconv.Atoi(value)
// 		if err != nil {
// 			return def
// 		}

// 		return parsed
// 	}

// 	getB := func(key string, def bool) bool {
// 		value := strings.TrimSpace(os.Getenv(key))
// 		if value == "" {
// 			return def
// 		}

// 		parsed, err := strconv.ParseBool(value)
// 		if err != nil {
// 			return def
// 		}

// 		return parsed
// 	}

// 	getS := func(key, def string) string {
// 		value := strings.TrimSpace(os.Getenv(key))
// 		if value == "" {
// 			return def
// 		}

// 		return value
// 	}

// 	c := &Config{
// 		APIKey:        getS("BINANCE_API_KEY", ""),
// 		APISecret:     getS("BINANCE_SECRET_KEY", ""),
// 		BaseURL:       getS("BINANCE_BASE_URL", "https://api.binance.com"),
// 		WSURL:         getS("BINANCE_WS_URL", "wss://data-stream.binance.vision/ws"),
// 		WSURLBackup:   getS("BINANCE_WS_URL_BACKUP", "wss://stream.binance.com:9443/ws"),
// 		QuoteCurrency: getS("QUOTE_CURRENCY", "USDT"),
// 		ServerName:    getS("SERVER_NAME", "AWS_Singapore"),
// 		ServerRegion:  getS("SERVER_REGION", "ap-southeast-1"),

// 		ControlAddr:  getS("BOT_CONTROL_ADDR", "127.0.0.1:8088"),
//         ControlToken: getS("BOT_CONTROL_TOKEN", ""),

// 		// MONEY
// 		MaxOpenTrades:     getI("MAX_OPEN_TRADES", 15),
// 		MinOpenTrades:     getI("MIN_OPEN_TRADES", 0),
// 		AmountPerTrade:    getF("AMOUNT_PER_TRADE_USDT", 5),
// 		AmountMin:         getF("AMOUNT_MIN_USDT", 5),
// 		AmountMax:         getF("AMOUNT_MAX_USDT", 50),
// 		AmountFlexible:    getB("AMOUNT_FLEXIBLE", true),
// 		TotalCapital:      getF("TOTAL_CAPITAL_USDT", 500),
// 		DailyMaxLossPct:   getF("DAILY_MAX_LOSS_PCT", 15),
// 		DailyMaxLossUSDT:  getF("DAILY_MAX_LOSS_USDT", 75),
// 		DailyMaxProfitPct: getF("DAILY_MAX_PROFIT_PCT", 100),
// 		MaxBuyPerMin:      getI("MAX_BUY_PER_MIN", 3),

// 		// CAPITAL / EXPOSURE
// 		CapitalReservePct: getF("CAPITAL_RESERVE_PCT", 10),
// 		MaxExposurePct:    getF("MAX_EXPOSURE_PCT", 90),
// 		MaxPositionPct:    getF("MAX_POSITION_PCT", 20),
// 		MaxDailyTrades:    getI("MAX_DAILY_TRADES", 0),

// 		// DYNAMIC VOLUME
// 		DynVolMin:          getF("DYNAMIC_VOLUME_MIN", 2.0),
// 		DynVolMax:          getF("DYNAMIC_VOLUME_MAX", 4.5),
// 		DynVolBase:         getF("DYNAMIC_VOLUME_BASE", 2.8),
// 		VolumeLookbackSec:  getI("VOLUME_LOOKBACK_SEC", 10),
// 		VolumeSmoothSec:    getI("VOLUME_SMOOTH_SEC", 5),
// 		VolatilityHighMult: getF("VOLATILITY_HIGH_MULT", 1.2),
// 		VolatilityLowMult:  getF("VOLATILITY_LOW_MULT", 0.8),

// 		// SMART BUYER / SELLER
// 		BuyerSmoothSec:   getI("BUYER_SELLER_SMOOTH_SEC", 5),
// 		BuyerUseDirect:   getB("BUYER_SELLER_USE_DIRECT", false),
// 		BuyerAvgMin:      getF("BUYER_AVG_MIN", 48),
// 		BuyerAvgMax:      getF("BUYER_AVG_MAX", 88),
// 		BuyerSpikeIgnore: getF("BUYER_SPIKE_IGNORE_PCT", 80),
// 		SellerDanger:     getF("SELLER_AVG_DANGER", 70),
// 		SellerBelow50:    getB("SELLER_1MIN_BELOW_50", true),

// 		// ENTRY
// 		LiquidityRefreshSec: getI("LIQUIDITY_REFRESH_SECONDS", 30),
// 		HistoryMinutes:   getI("HISTORY_MINUTES", 7),
// 		EarlyPriceUp:     getF("EARLY_PRICE_UP", 0.3),
// 		EarlyBuyerPct:    getF("EARLY_BUYER_PCT", 64),
// 		EarlyVol10sMult:  getF("EARLY_VOL_10S_MULT", 2.6),
// 		LateVol1mMult:    getF("LATE_VOLUME_1MIN", 8),
// 		LatePriceUp:      getF("LATE_PRICE_UP", 1.5),
// 		LateBuyerPct:     getF("LATE_BUYER_PCT", 60),
// 		TradeCountMult:   getF("TRADE_COUNT_MULTIPLIER", 2.5),
// 		LiquidityMinUSDT: getF("LIQUIDITY_MIN_USDT", 200000),
// 		SlippageMaxPct:   getF("SLIPPAGE_MAX_PCT", 0.5),
// 		BlacklistMinutes: getI("FAKE_BLACKLIST_MINUTES", 40),
// 		ScoreMinBuy:      getI("SCORE_MIN_BUY", 66),

// 		// EXIT
// 		StopLossPct:          getF("STOP_LOSS_PCT", 7),
// 		StopLossDynamic:      getB("STOP_LOSS_DYNAMIC", true),
// 		StopLossMin:          getF("STOP_LOSS_MIN", 5),
// 		StopLossMax:          getF("STOP_LOSS_MAX", 10),
// 		TrailingStart:        getF("TRAILING_START_PCT", 15),
// 		TrailingStartDynamic: getB("TRAILING_START_DYNAMIC", true),
// 		RiskTrailing:         getF("RISK_TRAILING_SELLER_HIGH", 5),
// 		NormalTrailing:       getF("NORMAL_TRAILING", 8),
// 		JackpotTrailing:      getF("JACKPOT_TRAILING_BUYER_HIGH", 15),
// 		Trailing100Danger:    getF("TRAILING_100_300_DANGER", 10),
// 		Trailing100Normal:    getF("TRAILING_100_300_NORMAL", 15),
// 		Trailing100Jackpot:   getF("TRAILING_100_300_JACKPOT", 25),
// 		Trailing300Danger:    getF("TRAILING_300_PLUS_DANGER", 15),
// 		Trailing300Normal:    getF("TRAILING_300_PLUS_NORMAL", 25),
// 		Trailing300Jackpot:   getF("TRAILING_300_PLUS_JACKPOT", 35),
// 		MegaSellerPct:        getF("MEGA_SELLER_PCT", 80),
// 		MaxHoldHours:         getF("MAX_HOLD_HOURS", 24),
// 		MinHoldSec:           getF("MIN_HOLD_SEC", 30),

// 		// BREAKEVEN
// 		BreakevenTrigPct: getF("BREAKEVEN_TRIG_PCT", 2.8),
// 		BreakevenLockPct: getF("BREAKEVEN_LOCK_PCT", 0.4),

// 		// EXECUTION
// 		MaxRetry:      getI("MAX_RETRY", 3),
// 		RetryDelayMs:  getI("RETRY_DELAY_MS", 150),
// 		BalanceCheck:  getB("BALANCE_CHECK", false),
// 		OrderTracking: getB("ORDER_TRACKING", true),
// 		// OrderTimeoutMs:   getI("ORDER_TIMEOUT_MS", 2000),
// 		OrderTimeoutMs:   getI("ORDER_TIMEOUT_MS", 8000),
// 		WSReconnectMs:    getI("WS_RECONNECT_MS", 500),
// 		WSPingSec:        getI("WS_PING_SEC", 30),
// 		ErrorAutoRestart: getB("ERROR_AUTO_RESTART", true),

// 		// ORDER RECONCILIATION
// 		// OrderReconcileAttempts: getI("ORDER_RECONCILE_ATTEMPTS", 3),
// 		OrderReconcileAttempts: getI("ORDER_RECONCILE_ATTEMPTS", 6),
// 		// OrderReconcileDelayMs:  getI("ORDER_RECONCILE_DELAY_MS", 500),
// 		OrderReconcileDelayMs:  getI("ORDER_RECONCILE_DELAY_MS", 1000),
// 		EmergencyHaltOnUnknown: getB("EMERGENCY_HALT_ON_UNKNOWN_ORDER", false),
// 	}

// 	normalizeConfig(c)
// 	return c
// }

// // normalizeConfig prevents invalid environment values from
// // creating unsafe amounts, invalid thresholds or timer problems.
// func normalizeConfig(c *Config) {
// 	if c == nil {
// 		return
// 	}

// 	// MONEY
// 	c.MaxOpenTrades = clampInt(c.MaxOpenTrades, 1, 100)
// 	c.MinOpenTrades = clampInt(c.MinOpenTrades, 0, c.MaxOpenTrades)

// 	c.AmountMin = clampFloat(c.AmountMin, 0.01, 1000000)
// 	c.AmountMax = clampFloat(c.AmountMax, c.AmountMin, 1000000)
// 	c.AmountPerTrade = clampFloat(c.AmountPerTrade, c.AmountMin, c.AmountMax)

// 	c.TotalCapital = clampFloat(c.TotalCapital, 0.01, 1000000000)
// 	c.DailyMaxLossPct = clampFloat(c.DailyMaxLossPct, 0, 100)
// 	c.DailyMaxLossUSDT = clampFloat(c.DailyMaxLossUSDT, 0, 1000000000)
// 	c.DailyMaxProfitPct = clampFloat(c.DailyMaxProfitPct, 0, 10000)
// 	c.MaxBuyPerMin = clampInt(c.MaxBuyPerMin, 1, 60)

// 	// CAPITAL / EXPOSURE
// 	c.CapitalReservePct = clampFloat(c.CapitalReservePct, 0, 90)
// 	c.MaxExposurePct = clampFloat(c.MaxExposurePct, 1, 100-c.CapitalReservePct)
// 	c.MaxPositionPct = clampFloat(c.MaxPositionPct, 0.1, 100-c.CapitalReservePct)
// 	c.MaxDailyTrades = clampInt(c.MaxDailyTrades, 0, 100000)

// 	// DYNAMIC VOLUME
// 	c.DynVolMin = clampFloat(c.DynVolMin, 0.01, 1000)
// 	c.DynVolMax = clampFloat(c.DynVolMax, c.DynVolMin, 1000)
// 	c.DynVolBase = clampFloat(c.DynVolBase, c.DynVolMin, c.DynVolMax)

// 	c.VolumeLookbackSec = clampInt(c.VolumeLookbackSec, 2, 300)
// 	c.VolumeSmoothSec = clampInt(c.VolumeSmoothSec, 1, 120)
// 	c.VolatilityHighMult = clampFloat(c.VolatilityHighMult, 0.01, 100)
// 	c.VolatilityLowMult = clampFloat(c.VolatilityLowMult, 0.01, 100)

// 	// BUYER / SELLER
// 	c.BuyerSmoothSec = clampInt(c.BuyerSmoothSec, 1, 300)
// 	c.BuyerAvgMin = clampFloat(c.BuyerAvgMin, 0, 100)
// 	c.BuyerAvgMax = clampFloat(c.BuyerAvgMax, c.BuyerAvgMin, 100)
// 	c.BuyerSpikeIgnore = clampFloat(c.BuyerSpikeIgnore, 0, 100)
// 	c.SellerDanger = clampFloat(c.SellerDanger, 0, 100)

// 	// ENTRY
// 	c.LiquidityRefreshSec = clampInt(c.LiquidityRefreshSec, 10, 3600)
// 	c.HistoryMinutes = clampInt(c.HistoryMinutes, 1, 60)
// 	c.EarlyPriceUp = clampFloat(c.EarlyPriceUp, 0, 1000)
// 	c.EarlyBuyerPct = clampFloat(c.EarlyBuyerPct, 0, 100)
// 	c.EarlyVol10sMult = clampFloat(c.EarlyVol10sMult, 0.01, 1000)
// 	c.LateVol1mMult = clampFloat(c.LateVol1mMult, 0.01, 1000)
// 	c.LatePriceUp = clampFloat(c.LatePriceUp, 0, 1000)
// 	c.LateBuyerPct = clampFloat(c.LateBuyerPct, 0, 100)
// 	c.TradeCountMult = clampFloat(c.TradeCountMult, 0.01, 1000)
// 	c.LiquidityMinUSDT = clampFloat(c.LiquidityMinUSDT, 0, 1000000000)
// 	c.SlippageMaxPct = clampFloat(c.SlippageMaxPct, 0, 10)
// 	c.BlacklistMinutes = clampInt(c.BlacklistMinutes, 0, 1440)
// 	c.ScoreMinBuy = clampInt(c.ScoreMinBuy, 0, 100)

// 	// EXIT
// 	c.StopLossPct = clampFloat(c.StopLossPct, 0.1, 50)
// 	c.StopLossMin = clampFloat(c.StopLossMin, 0.1, 50)
// 	c.StopLossMax = clampFloat(c.StopLossMax, c.StopLossMin, 50)
// 	c.StopLossPct = clampFloat(c.StopLossPct, c.StopLossMin, c.StopLossMax)

// 	c.TrailingStart = clampFloat(c.TrailingStart, 0, 1000)
// 	c.RiskTrailing = clampFloat(c.RiskTrailing, 0.1, 100)
// 	c.NormalTrailing = clampFloat(c.NormalTrailing, 0.1, 100)
// 	c.JackpotTrailing = clampFloat(c.JackpotTrailing, 0.1, 100)

// 	c.Trailing100Danger = clampFloat(c.Trailing100Danger, 0.1, 100)
// 	c.Trailing100Normal = clampFloat(c.Trailing100Normal, 0.1, 100)
// 	c.Trailing100Jackpot = clampFloat(c.Trailing100Jackpot, 0.1, 100)

// 	c.Trailing300Danger = clampFloat(c.Trailing300Danger, 0.1, 100)
// 	c.Trailing300Normal = clampFloat(c.Trailing300Normal, 0.1, 100)
// 	c.Trailing300Jackpot = clampFloat(c.Trailing300Jackpot, 0.1, 100)

// 	c.MegaSellerPct = clampFloat(c.MegaSellerPct, 0, 100)
// 	c.MaxHoldHours = clampFloat(c.MaxHoldHours, 0, 8760)
// 	c.MinHoldSec = clampFloat(c.MinHoldSec, 0, 3600)

// 	// BREAKEVEN
// 	c.BreakevenTrigPct = clampFloat(c.BreakevenTrigPct, 0, 1000)
// 	c.BreakevenLockPct = clampFloat(c.BreakevenLockPct, 0, 100)

// 	// EXECUTION
// 	c.MaxRetry = clampInt(c.MaxRetry, 1, 10)
// 	c.RetryDelayMs = clampInt(c.RetryDelayMs, 0, 10000)
// 	c.OrderTimeoutMs = clampInt(c.OrderTimeoutMs, 500, 60000)
// 	c.WSReconnectMs = clampInt(c.WSReconnectMs, 200, 60000)
// 	c.WSPingSec = clampInt(c.WSPingSec, 5, 180)

// 	// ORDER RECONCILIATION
// 	c.OrderReconcileAttempts = clampInt(c.OrderReconcileAttempts, 1, 10)
// 	c.OrderReconcileDelayMs = clampInt(c.OrderReconcileDelayMs, 100, 10000)

// 	// BASIC STRING NORMALIZATION
// 	c.BaseURL = strings.TrimRight(strings.TrimSpace(c.BaseURL), "/")
// 	c.WSURL = strings.TrimSpace(c.WSURL)
// 	c.WSURLBackup = strings.TrimSpace(c.WSURLBackup)
// 	c.QuoteCurrency = strings.ToUpper(strings.TrimSpace(c.QuoteCurrency))
// }

// func clampFloat(value, min, max float64) float64 {
// 	if math.IsNaN(value) || math.IsInf(value, 0) {
// 		return min
// 	}
// 	if value < min {
// 		return min
// 	}
// 	if value > max {
// 		return max
// 	}
// 	return value
// }

// func clampInt(value, min, max int) int {
// 	if value < min {
// 		return min
// 	}
// 	if value > max {
// 		return max
// 	}
// 	return value
// }
