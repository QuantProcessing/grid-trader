package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"

	exchanges "github.com/QuantProcessing/exchanges"
	"github.com/QuantProcessing/exchanges/aster"
	"github.com/QuantProcessing/exchanges/binance"
	"github.com/QuantProcessing/exchanges/hyperliquid"
	"github.com/QuantProcessing/exchanges/lighter"
	"github.com/QuantProcessing/exchanges/nado"
	"github.com/QuantProcessing/exchanges/okx"
	"github.com/QuantProcessing/exchanges/standx"
	"github.com/joho/godotenv"
	"go.uber.org/zap"
)

var Version string // injected at build time via -ldflags

func main() {
	// Load .env file (optional, ignore if not found)
	_ = godotenv.Load()

	// Parse CLI config
	cfg, err := LoadConfig()
	if err != nil {
		fmt.Fprintf(os.Stderr, "config error: %v\n", err)
		os.Exit(1)
	}

	// Initialize logger
	var zapLogger *zap.Logger
	logLevel := os.Getenv("LOG_LEVEL")
	if logLevel == "debug" {
		zapLogger, _ = zap.NewDevelopment()
	} else {
		zapLogger, _ = zap.NewProduction()
	}
	defer zapLogger.Sync()
	logger := zapLogger.Sugar()

	if Version != "" {
		logger.Infow("[init] grid-trader starting", "version", Version)
	} else {
		logger.Infow("[init] grid-trader starting")
	}

	// Create lifecycle context with signal handling
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	// Create exchange adapter
	adapter, err := createAdapter(ctx, cfg.Exchange, logger)
	if err != nil {
		logger.Fatalw("[init] failed to create adapter", "exchange", cfg.Exchange, "error", err)
	}

	perpAdapter, ok := adapter.(exchanges.PerpExchange)
	if !ok {
		logger.Fatalw("[init] adapter does not support perp trading", "exchange", cfg.Exchange)
	}

	logger.Infow("[init] adapter ready", "exchange", cfg.Exchange)

	// Create and start engine
	engine := NewGridEngine(ctx, cfg, perpAdapter, logger)
	if err := engine.Start(); err != nil {
		logger.Fatalw("[init] engine start failed", "error", err)
	}

	// Wait for shutdown signal
	<-ctx.Done()
	logger.Infow("[shutdown] signal received, stopping engine")

	// Graceful shutdown
	engine.Stop()

	// Close adapter
	if err := adapter.Close(); err != nil {
		logger.Warnw("[shutdown] adapter close error", "error", err)
	}

	logger.Infow("[shutdown] grid-trader stopped")
}

// createAdapter creates an exchange adapter based on the exchange name.
// Credentials are read from environment variables.
func createAdapter(ctx context.Context, name string, logger *zap.SugaredLogger) (exchanges.Exchange, error) {
	name = strings.ToUpper(strings.TrimSpace(name))
	prefix := "EXCHANGES_" + name + "_"
	env := func(key string) string { return os.Getenv(prefix + key) }
	quote := exchanges.QuoteCurrency(env("QUOTE_CURRENCY"))

	switch name {
	case "BINANCE":
		return binance.NewAdapter(ctx, binance.Options{
			APIKey:        env("API_KEY"),
			SecretKey:     env("SECRET_KEY"),
			QuoteCurrency: quote,
			Logger:        logger,
		})
	case "OKX":
		return okx.NewAdapter(ctx, okx.Options{
			APIKey:        env("API_KEY"),
			SecretKey:     env("SECRET_KEY"),
			Passphrase:    env("PASSPHRASE"),
			QuoteCurrency: quote,
			Logger:        logger,
		})
	case "ASTER":
		return aster.NewAdapter(ctx, aster.Options{
			APIKey:        env("API_KEY"),
			SecretKey:     env("SECRET_KEY"),
			QuoteCurrency: quote,
			Logger:        logger,
		})
	case "NADO":
		return nado.NewAdapter(ctx, nado.Options{
			PrivateKey:     env("PRIVATE_KEY"),
			SubAccountName: env("SUB_ACCOUNT_NAME"),
			QuoteCurrency:  quote,
			Logger:         logger,
		})
	case "LIGHTER":
		return lighter.NewAdapter(ctx, lighter.Options{
			PrivateKey:    env("PRIVATE_KEY"),
			AccountIndex:  env("ACCOUNT_INDEX"),
			KeyIndex:      env("KEY_INDEX"),
			RoToken:       env("RO_TOKEN"),
			QuoteCurrency: quote,
			Logger:        logger,
		})
	case "HYPERLIQUID":
		return hyperliquid.NewAdapter(ctx, hyperliquid.Options{
			PrivateKey:    env("PRIVATE_KEY"),
			AccountAddr:   env("ACCOUNT_ADDR"),
			QuoteCurrency: quote,
			Logger:        logger,
		})
	case "STANDX":
		return standx.NewAdapter(ctx, standx.Options{
			PrivateKey:    env("PRIVATE_KEY"),
			QuoteCurrency: quote,
			Logger:        logger,
		})
	default:
		return nil, fmt.Errorf("unsupported exchange: %s (supported: BINANCE, OKX, ASTER, NADO, LIGHTER, HYPERLIQUID, STANDX)", name)
	}
}
