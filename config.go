package main

import (
	"flag"
	"fmt"
	"strings"
)

// NormalizeSymbol extracts the base currency from a trading pair.
// The exchanges package expects base currency only (e.g. "BTC"),
// while users typically specify pairs like "BTC-USDT" or "BTCUSDT".
func NormalizeSymbol(symbol string) string {
	s := strings.ToUpper(symbol)
	// Strip common quote currencies
	for _, quote := range []string{"-USDT", "-USDC", "-USD", "USDT", "USDC"} {
		if strings.HasSuffix(s, quote) {
			return strings.TrimSuffix(s, quote)
		}
	}
	return s
}

// GridType represents the grid calculation method.
type GridType string

const (
	GridTypeArithmetic GridType = "arithmetic"
	GridTypeGeometric  GridType = "geometric"
)

// Config holds all grid trading parameters.
type Config struct {
	Exchange string // Exchange name (BINANCE, OKX, etc.)
	Symbol   string // Trading pair (BTC-USDT, ETH-USDT, etc.)

	// Grid parameters
	UpperPrice      float64 // Grid upper price bound
	LowerPrice      float64 // Grid lower price bound
	GridCount       int     // Number of grid levels
	QuantityPerGrid float64 // Quantity per grid level (base currency)
	GridType        string  // Grid type: arithmetic / geometric

	// Risk management
	StopLossPrice   float64 // Stop loss price (-1 = disabled)
	TakeProfitPrice float64 // Take profit price (-1 = disabled)

	// Advanced
	UsePostOnly bool // Use POST-ONLY orders for maker rebate
}

// LoadConfig parses CLI flags and validates configuration.
func LoadConfig() (*Config, error) {
	var cfg Config

	flag.StringVar(&cfg.Exchange, "exchange", "BINANCE", "Exchange name (BINANCE, OKX, LIGHTER, HYPERLIQUID, etc.)")
	flag.StringVar(&cfg.Symbol, "symbol", "BTC-USDT", "Trading symbol")
	flag.Float64Var(&cfg.UpperPrice, "upper-price", 0, "Grid upper price bound (required)")
	flag.Float64Var(&cfg.LowerPrice, "lower-price", 0, "Grid lower price bound (required)")
	flag.IntVar(&cfg.GridCount, "grid-count", 10, "Number of grid levels")
	flag.Float64Var(&cfg.QuantityPerGrid, "quantity", 0.001, "Quantity per grid level in base currency")
	flag.StringVar(&cfg.GridType, "grid-type", "geometric", "Grid type: arithmetic or geometric")
	flag.Float64Var(&cfg.StopLossPrice, "stop-loss", -1, "Stop loss price (-1 = disabled)")
	flag.Float64Var(&cfg.TakeProfitPrice, "take-profit", -1, "Take profit price (-1 = disabled)")
	flag.BoolVar(&cfg.UsePostOnly, "use-post-only", false, "Use POST-ONLY orders for maker rebate")

	flag.Parse()

	// Validate
	if cfg.UpperPrice <= 0 {
		return nil, fmt.Errorf("--upper-price is required and must be positive")
	}
	if cfg.LowerPrice <= 0 {
		return nil, fmt.Errorf("--lower-price is required and must be positive")
	}
	if cfg.UpperPrice <= cfg.LowerPrice {
		return nil, fmt.Errorf("--upper-price must be greater than --lower-price")
	}
	if cfg.GridCount < 2 {
		return nil, fmt.Errorf("--grid-count must be at least 2, got: %d", cfg.GridCount)
	}
	if cfg.QuantityPerGrid <= 0 {
		return nil, fmt.Errorf("--quantity must be positive, got: %f", cfg.QuantityPerGrid)
	}

	gridType := strings.ToLower(cfg.GridType)
	if gridType != string(GridTypeArithmetic) && gridType != string(GridTypeGeometric) {
		return nil, fmt.Errorf("--grid-type must be 'arithmetic' or 'geometric', got: %s", cfg.GridType)
	}
	cfg.GridType = gridType

	return &cfg, nil
}
