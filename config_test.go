package main

import (
	"flag"
	"os"
	"testing"
)

// resetFlags resets the flag package state for testing.
func resetFlags() {
	flag.CommandLine = flag.NewFlagSet(os.Args[0], flag.ContinueOnError)
}

func TestLoadConfig_Valid(t *testing.T) {
	resetFlags()
	os.Args = []string{
		"grid-trader",
		"--exchange", "BINANCE",
		"--symbol", "ETH-USDT",
		"--upper-price", "4000",
		"--lower-price", "3000",
		"--grid-count", "10",
		"--quantity", "0.1",
		"--grid-type", "arithmetic",
		"--stop-loss", "2800",
		"--take-profit", "4500",
		"--use-post-only",
	}

	cfg, err := LoadConfig()
	if err != nil {
		t.Fatalf("LoadConfig() error: %v", err)
	}

	if cfg.Exchange != "BINANCE" {
		t.Errorf("Exchange: want BINANCE, got %s", cfg.Exchange)
	}
	if cfg.Symbol != "ETH-USDT" {
		t.Errorf("Symbol: want ETH-USDT, got %s", cfg.Symbol)
	}
	if cfg.UpperPrice != 4000 {
		t.Errorf("UpperPrice: want 4000, got %f", cfg.UpperPrice)
	}
	if cfg.LowerPrice != 3000 {
		t.Errorf("LowerPrice: want 3000, got %f", cfg.LowerPrice)
	}
	if cfg.GridCount != 10 {
		t.Errorf("GridCount: want 10, got %d", cfg.GridCount)
	}
	if cfg.QuantityPerGrid != 0.1 {
		t.Errorf("QuantityPerGrid: want 0.1, got %f", cfg.QuantityPerGrid)
	}
	if cfg.GridType != "arithmetic" {
		t.Errorf("GridType: want arithmetic, got %s", cfg.GridType)
	}
	if cfg.StopLossPrice != 2800 {
		t.Errorf("StopLossPrice: want 2800, got %f", cfg.StopLossPrice)
	}
	if cfg.TakeProfitPrice != 4500 {
		t.Errorf("TakeProfitPrice: want 4500, got %f", cfg.TakeProfitPrice)
	}
	if !cfg.UsePostOnly {
		t.Error("UsePostOnly: want true, got false")
	}
}

func TestLoadConfig_Defaults(t *testing.T) {
	resetFlags()
	os.Args = []string{
		"grid-trader",
		"--upper-price", "70000",
		"--lower-price", "60000",
	}

	cfg, err := LoadConfig()
	if err != nil {
		t.Fatalf("LoadConfig() error: %v", err)
	}

	if cfg.Exchange != "BINANCE" {
		t.Errorf("default Exchange: want BINANCE, got %s", cfg.Exchange)
	}
	if cfg.Symbol != "BTC-USDT" {
		t.Errorf("default Symbol: want BTC-USDT, got %s", cfg.Symbol)
	}
	if cfg.GridCount != 10 {
		t.Errorf("default GridCount: want 10, got %d", cfg.GridCount)
	}
	if cfg.QuantityPerGrid != 0.001 {
		t.Errorf("default QuantityPerGrid: want 0.001, got %f", cfg.QuantityPerGrid)
	}
	if cfg.GridType != "geometric" {
		t.Errorf("default GridType: want geometric, got %s", cfg.GridType)
	}
	if cfg.StopLossPrice != -1 {
		t.Errorf("default StopLossPrice: want -1, got %f", cfg.StopLossPrice)
	}
	if cfg.UsePostOnly {
		t.Error("default UsePostOnly: want false, got true")
	}
}

func TestLoadConfig_MissingUpperPrice(t *testing.T) {
	resetFlags()
	os.Args = []string{"grid-trader", "--lower-price", "60000"}

	_, err := LoadConfig()
	if err == nil {
		t.Fatal("expected error for missing upper-price")
	}
}

func TestLoadConfig_MissingLowerPrice(t *testing.T) {
	resetFlags()
	os.Args = []string{"grid-trader", "--upper-price", "70000"}

	_, err := LoadConfig()
	if err == nil {
		t.Fatal("expected error for missing lower-price")
	}
}

func TestLoadConfig_UpperLessThanLower(t *testing.T) {
	resetFlags()
	os.Args = []string{
		"grid-trader",
		"--upper-price", "50000",
		"--lower-price", "60000",
	}

	_, err := LoadConfig()
	if err == nil {
		t.Fatal("expected error when upper < lower")
	}
}

func TestLoadConfig_GridCountTooLow(t *testing.T) {
	resetFlags()
	os.Args = []string{
		"grid-trader",
		"--upper-price", "70000",
		"--lower-price", "60000",
		"--grid-count", "1",
	}

	_, err := LoadConfig()
	if err == nil {
		t.Fatal("expected error for grid-count < 2")
	}
}

func TestLoadConfig_InvalidGridType(t *testing.T) {
	resetFlags()
	os.Args = []string{
		"grid-trader",
		"--upper-price", "70000",
		"--lower-price", "60000",
		"--grid-type", "linear",
	}

	_, err := LoadConfig()
	if err == nil {
		t.Fatal("expected error for invalid grid-type")
	}
}

func TestLoadConfig_NegativeQuantity(t *testing.T) {
	resetFlags()
	os.Args = []string{
		"grid-trader",
		"--upper-price", "70000",
		"--lower-price", "60000",
		"--quantity", "-0.01",
	}

	_, err := LoadConfig()
	if err == nil {
		t.Fatal("expected error for negative quantity")
	}
}

func TestLoadConfig_GridTypeNormalization(t *testing.T) {
	resetFlags()
	os.Args = []string{
		"grid-trader",
		"--upper-price", "70000",
		"--lower-price", "60000",
		"--grid-type", "GEOMETRIC",
	}

	cfg, err := LoadConfig()
	if err != nil {
		t.Fatalf("LoadConfig() error: %v", err)
	}
	if cfg.GridType != "geometric" {
		t.Errorf("GridType should be lowercase: want geometric, got %s", cfg.GridType)
	}
}

func TestNormalizeSymbol(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{"BTC-USDT", "BTC"},
		{"ETH-USDT", "ETH"},
		{"btc-usdt", "BTC"},
		{"BTCUSDT", "BTC"},
		{"BTC-USDC", "BTC"},
		{"BTC-USD", "BTC"},
		{"BTC", "BTC"},
		{"SOL", "SOL"},
	}
	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got := NormalizeSymbol(tt.input)
			if got != tt.want {
				t.Errorf("NormalizeSymbol(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}
