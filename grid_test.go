package main

import (
	"testing"

	"github.com/shopspring/decimal"
)

func TestCalculateGridPrices_Arithmetic(t *testing.T) {
	lower := decimal.NewFromFloat(60000)
	upper := decimal.NewFromFloat(70000)
	gridCount := 5
	precision := int32(2)

	prices := CalculateGridPrices(lower, upper, gridCount, GridTypeArithmetic, precision)

	if len(prices) != gridCount+1 {
		t.Fatalf("expected %d price points, got %d", gridCount+1, len(prices))
	}

	// First = lower, last = upper
	if !prices[0].Equal(lower) {
		t.Errorf("first price: want %s, got %s", lower, prices[0])
	}
	if !prices[len(prices)-1].Equal(upper) {
		t.Errorf("last price: want %s, got %s", upper, prices[len(prices)-1])
	}

	// Check equal spacing
	step := prices[1].Sub(prices[0])
	expectedStep := decimal.NewFromFloat(2000)
	if !step.Equal(expectedStep) {
		t.Errorf("step: want %s, got %s", expectedStep, step)
	}
	for i := 2; i < len(prices); i++ {
		diff := prices[i].Sub(prices[i-1])
		if !diff.Equal(step) {
			t.Errorf("non-uniform step at index %d: want %s, got %s", i, step, diff)
		}
	}
}

func TestCalculateGridPrices_Geometric(t *testing.T) {
	lower := decimal.NewFromFloat(10000)
	upper := decimal.NewFromFloat(40000)
	gridCount := 4
	precision := int32(2)

	prices := CalculateGridPrices(lower, upper, gridCount, GridTypeGeometric, precision)

	if len(prices) != gridCount+1 {
		t.Fatalf("expected %d price points, got %d", gridCount+1, len(prices))
	}

	// First ≈ lower, last ≈ upper
	if prices[0].Sub(lower).Abs().GreaterThan(decimal.NewFromFloat(0.01)) {
		t.Errorf("first price: want ~%s, got %s", lower, prices[0])
	}
	if prices[len(prices)-1].Sub(upper).Abs().GreaterThan(decimal.NewFromFloat(0.01)) {
		t.Errorf("last price: want ~%s, got %s", upper, prices[len(prices)-1])
	}

	// Geometric: each ratio should be approximately equal
	ratio1 := prices[1].Div(prices[0])
	for i := 2; i < len(prices); i++ {
		ratio := prices[i].Div(prices[i-1])
		diff := ratio.Sub(ratio1).Abs()
		if diff.GreaterThan(decimal.NewFromFloat(0.01)) {
			t.Errorf("non-uniform ratio at index %d: want ~%s, got %s", i, ratio1, ratio)
		}
	}
}

func TestCalculateGridPrices_MinGridCount(t *testing.T) {
	lower := decimal.NewFromFloat(100)
	upper := decimal.NewFromFloat(200)

	prices := CalculateGridPrices(lower, upper, 2, GridTypeArithmetic, 0)

	if len(prices) != 3 {
		t.Fatalf("expected 3 price points, got %d", len(prices))
	}
	if !prices[0].Equal(decimal.NewFromFloat(100)) {
		t.Errorf("prices[0]: want 100, got %s", prices[0])
	}
	if !prices[1].Equal(decimal.NewFromFloat(150)) {
		t.Errorf("prices[1]: want 150, got %s", prices[1])
	}
	if !prices[2].Equal(decimal.NewFromFloat(200)) {
		t.Errorf("prices[2]: want 200, got %s", prices[2])
	}
}

func TestFindCurrentPriceIndex(t *testing.T) {
	prices := []decimal.Decimal{
		decimal.NewFromFloat(60000),
		decimal.NewFromFloat(62000),
		decimal.NewFromFloat(64000),
		decimal.NewFromFloat(66000),
		decimal.NewFromFloat(68000),
		decimal.NewFromFloat(70000),
	}

	tests := []struct {
		name  string
		price float64
		want  int
	}{
		{"below all", 59000, -1},
		{"at lowest", 60000, 0},
		{"between 0 and 1", 61000, 0},
		{"at level 1", 62000, 1},
		{"mid grid", 65000, 2},
		{"at level 3", 66000, 3},
		{"between 4 and 5", 69000, 4},
		{"at highest", 70000, 5},
		{"above all", 75000, 5},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := FindCurrentPriceIndex(prices, decimal.NewFromFloat(tt.price))
			if got != tt.want {
				t.Errorf("FindCurrentPriceIndex(%v) = %d, want %d", tt.price, got, tt.want)
			}
		})
	}
}

func TestCalculateGridPrices_Precision(t *testing.T) {
	lower := decimal.NewFromFloat(1.001)
	upper := decimal.NewFromFloat(1.009)

	prices := CalculateGridPrices(lower, upper, 4, GridTypeArithmetic, 4)

	for i, p := range prices {
		str := p.String()
		// All prices should have at most 4 decimal places
		parts := splitDecimal(str)
		if len(parts) > 1 && len(parts[1]) > 4 {
			t.Errorf("price[%d] = %s has more than 4 decimal places", i, str)
		}
	}
}

func splitDecimal(s string) []string {
	for i, c := range s {
		if c == '.' {
			return []string{s[:i], s[i+1:]}
		}
	}
	return []string{s}
}
