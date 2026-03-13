package main

import (
	"context"
	"fmt"
	"sync"
	"time"

	exchanges "github.com/QuantProcessing/exchanges"

	"github.com/shopspring/decimal"
	"go.uber.org/zap"
)

const (
	PositionCheckInterval  = 60 * time.Second
	ShutdownCancelTimeout = 5 * time.Second
)

// GridEngine is the core grid trading engine.
type GridEngine struct {
	ctx    context.Context
	cancel context.CancelFunc
	cfg    *Config
	logger *zap.SugaredLogger

	adapter exchanges.PerpExchange
	symbol  string

	// Precision
	pricePrecision int32
	qtyPrecision   int32

	// Grid levels (index-aligned, 0 = lowest price, N = highest price)
	mu     sync.Mutex
	levels []*GridLevel

	// Quantity per grid
	quantity decimal.Decimal

	// Order → grid level mapping
	orderToLevel sync.Map // ClientOrderID -> *GridLevel

	// Realized profit
	realizedProfit decimal.Decimal

	// BBO
	bboMu   sync.RWMutex
	bestBid decimal.Decimal
	bestAsk decimal.Decimal
}

// NewGridEngine creates a new grid engine.
func NewGridEngine(ctx context.Context, cfg *Config, adp exchanges.PerpExchange, logger *zap.SugaredLogger) *GridEngine {
	engineCtx, cancel := context.WithCancel(ctx)
	return &GridEngine{
		ctx:            engineCtx,
		cancel:         cancel,
		cfg:            cfg,
		logger:         logger,
		adapter:        adp,
		symbol:         NormalizeSymbol(cfg.Symbol),
		quantity:       decimal.NewFromFloat(cfg.QuantityPerGrid),
		realizedProfit: decimal.Zero,
		bestBid:        decimal.Zero,
		bestAsk:        decimal.Zero,
	}
}

// ============================================================================
// Lifecycle
// ============================================================================

func (e *GridEngine) Start() error {
	e.logger.Infow("[init] starting grid engine")

	// 1. Fetch precision
	details, err := e.adapter.FetchSymbolDetails(e.ctx, e.symbol)
	if err != nil {
		return fmt.Errorf("fetch symbol details: %w", err)
	}
	e.pricePrecision = details.PricePrecision
	e.qtyPrecision = details.QuantityPrecision
	e.quantity = exchanges.FloorToPrecision(e.quantity, e.qtyPrecision)

	e.logger.Infow("[init] symbol details loaded",
		"pricePrecision", e.pricePrecision,
		"qtyPrecision", e.qtyPrecision,
		"quantity", e.quantity,
	)

	// 2. Check initial state
	if err := e.checkInitialState(); err != nil {
		return fmt.Errorf("initial state check: %w", err)
	}

	// 3. Subscribe to market data
	if err := e.setupMarketData(); err != nil {
		return fmt.Errorf("setup market data: %w", err)
	}

	// 4. Wait for first price
	if err := e.waitForPrice(); err != nil {
		return fmt.Errorf("wait for price: %w", err)
	}

	// 5. Subscribe to order updates
	if err := e.setupOrderWatcher(); err != nil {
		return fmt.Errorf("setup order watcher: %w", err)
	}

	// 6. Calculate grid and place initial orders
	if err := e.initializeGrid(); err != nil {
		return fmt.Errorf("initialize grid: %w", err)
	}

	// 7. Start monitor
	go e.monitorLoop()

	e.logger.Infow("[init] grid engine started")
	return nil
}

func (e *GridEngine) Stop() {
	e.logger.Infow("[shutdown] stopping grid engine")
	e.cancel()

	ctx, cancel := context.WithTimeout(context.Background(), ShutdownCancelTimeout)
	defer cancel()

	if err := e.adapter.CancelAllOrders(ctx, e.symbol); err != nil {
		e.logger.Errorw("[shutdown] cancel orders failed", "error", err)
	} else {
		e.logger.Infow("[shutdown] all orders cancelled")
	}

	e.printGridStatus()
}

// ============================================================================
// Initialization
// ============================================================================

func (e *GridEngine) checkInitialState() error {
	ctx, cancel := context.WithTimeout(e.ctx, 10*time.Second)
	defer cancel()

	positions, err := e.adapter.FetchPositions(ctx)
	if err != nil {
		return fmt.Errorf("get positions: %w", err)
	}
	for _, pos := range positions {
		if pos.Symbol == e.symbol && pos.Quantity.Abs().GreaterThan(decimal.Zero) {
			return fmt.Errorf("existing position detected: %s qty=%v, please close it first", e.symbol, pos.Quantity)
		}
	}

	orders, err := e.adapter.FetchOpenOrders(ctx, e.symbol)
	if err != nil {
		return fmt.Errorf("get orders: %w", err)
	}
	for _, order := range orders {
		if order.Status == exchanges.OrderStatusNew ||
			order.Status == exchanges.OrderStatusPending ||
			order.Status == exchanges.OrderStatusPartiallyFilled {
			return fmt.Errorf("found active orders for %s, please cancel them first", e.symbol)
		}
	}

	e.logger.Infow("[init] initial state check passed")
	return nil
}

func (e *GridEngine) setupMarketData() error {
	return e.adapter.WatchOrderBook(e.ctx, e.symbol, func(ob *exchanges.OrderBook) {
		if len(ob.Bids) > 0 && len(ob.Asks) > 0 {
			e.bboMu.Lock()
			e.bestBid = ob.Bids[0].Price
			e.bestAsk = ob.Asks[0].Price
			e.bboMu.Unlock()
		}
	})
}

func (e *GridEngine) waitForPrice() error {
	e.logger.Infow("[init] waiting for market data")
	timeout := time.After(15 * time.Second)
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-timeout:
			return fmt.Errorf("timeout waiting for market data")
		case <-e.ctx.Done():
			return e.ctx.Err()
		case <-ticker.C:
			e.bboMu.RLock()
			ready := !e.bestBid.IsZero() && !e.bestAsk.IsZero()
			e.bboMu.RUnlock()
			if ready {
				e.logger.Infow("[init] market data ready")
				return nil
			}
		}
	}
}

func (e *GridEngine) setupOrderWatcher() error {
	return e.adapter.WatchOrders(e.ctx, func(order *exchanges.Order) {
		if order.Symbol != e.symbol {
			return
		}

		if order.Status == exchanges.OrderStatusFilled {
			e.handleOrderFill(order)
		} else if order.Status == exchanges.OrderStatusCancelled || order.Status == exchanges.OrderStatusRejected {
			e.handleOrderCancel(order)
		}
	})
}

// initializeGrid calculates grid prices and places initial orders.
func (e *GridEngine) initializeGrid() error {
	lowerPrice := decimal.NewFromFloat(e.cfg.LowerPrice)
	upperPrice := decimal.NewFromFloat(e.cfg.UpperPrice)

	prices := CalculateGridPrices(lowerPrice, upperPrice, e.cfg.GridCount, GridType(e.cfg.GridType), e.pricePrecision)

	// Get current price
	e.bboMu.RLock()
	midPrice := e.bestBid.Add(e.bestAsk).Div(decimal.NewFromInt(2))
	e.bboMu.RUnlock()

	currentIdx := FindCurrentPriceIndex(prices, midPrice)

	e.logger.Infow("[init] grid calculated",
		"gridType", e.cfg.GridType,
		"levels", len(prices),
		"lower", prices[0],
		"upper", prices[len(prices)-1],
		"currentPrice", midPrice,
		"currentIndex", currentIdx,
	)

	// Build grid levels
	e.mu.Lock()
	e.levels = make([]*GridLevel, len(prices))
	for i, price := range prices {
		level := &GridLevel{
			Index:  i,
			Price:  price,
			Status: LevelEmpty,
		}

		if i <= currentIdx {
			level.Side = exchanges.OrderSideBuy
		} else {
			level.Side = exchanges.OrderSideSell
		}

		e.levels[i] = level
	}
	e.mu.Unlock()

	// Place orders (skip the level at current price)
	for _, level := range e.levels {
		if level.Index == currentIdx {
			e.logger.Infow("[init] skipping current price level",
				"index", level.Index,
				"price", level.Price,
			)
			continue
		}

		if err := e.placeGridOrder(level); err != nil {
			e.logger.Errorw("[init] place order failed",
				"index", level.Index,
				"price", level.Price,
				"side", level.Side,
				"error", err,
			)
			// Continue placing remaining orders
		}
	}

	e.printGridStatus()
	return nil
}

// ============================================================================
// Order Management
// ============================================================================

// placeGridOrder places an order for the specified grid level.
func (e *GridEngine) placeGridOrder(level *GridLevel) error {
	tif := exchanges.TimeInForceGTC
	if e.cfg.UsePostOnly {
		tif = exchanges.TimeInForcePO
	}

	cid := exchanges.GenerateID()
	order, err := e.adapter.PlaceOrder(e.ctx, &exchanges.OrderParams{
		Symbol:      e.symbol,
		Side:        level.Side,
		Type:        exchanges.OrderTypeLimit,
		Price:       level.Price,
		Quantity:    e.quantity,
		TimeInForce: tif,
		ClientID:    cid,
	})
	if err != nil {
		return err
	}

	e.mu.Lock()
	level.Status = LevelOrderPending
	level.OrderID = order.OrderID
	e.mu.Unlock()

	// Use ClientID as primary key (per project rules)
	e.orderToLevel.Store(cid, level)

	e.logger.Infow("[grid] order placed",
		"index", level.Index,
		"side", level.Side,
		"price", level.Price,
		"oid", order.OrderID,
		"cid", cid,
	)

	return nil
}

// findLevelByOrder looks up the grid level by OrderID or ClientOrderID.
func (e *GridEngine) findLevelByOrder(order *exchanges.Order) (*GridLevel, string) {
	for _, key := range []string{order.ClientOrderID, order.OrderID} {
		if key == "" {
			continue
		}
		if val, ok := e.orderToLevel.Load(key); ok {
			return val.(*GridLevel), key
		}
	}
	return nil, ""
}

// handleOrderFill handles a filled order → flip to opposite side.
func (e *GridEngine) handleOrderFill(order *exchanges.Order) {
	level, mapKey := e.findLevelByOrder(order)
	if level == nil {
		e.logger.Debugw("[grid] filled order not in grid, ignoring",
			"oid", order.OrderID,
			"cid", order.ClientOrderID,
		)
		return
	}

	e.logger.Infow("[grid] order filled",
		"index", level.Index,
		"side", level.Side,
		"price", level.Price,
		"filled", order.FilledQuantity,
	)

	e.orderToLevel.Delete(mapKey)

	e.mu.Lock()
	level.Status = LevelEmpty
	level.OrderID = ""
	e.mu.Unlock()

	// Calculate profit (SELL fill = profit from spread).
	// NOTE: This is an approximation — we assume the corresponding BUY was at
	// the adjacent grid level below (levels[Index-1].Price). Actual fill price
	// may differ slightly due to slippage; fees are not deducted here.
	if level.Side == exchanges.OrderSideSell {
		e.mu.Lock()
		if level.Index > 0 {
			buyPrice := e.levels[level.Index-1].Price
			profit := level.Price.Sub(buyPrice).Mul(order.FilledQuantity)
			e.realizedProfit = e.realizedProfit.Add(profit)
			e.logger.Infow("[grid] profit realized",
				"profit", profit,
				"total", e.realizedProfit,
			)
		}
		e.mu.Unlock()
	}

	// Flip: place order on opposite side (goroutine to avoid blocking WS readLoop)
	go e.flipOrder(level)
}

// flipOrder flips to the adjacent level on the opposite side.
// BUY filled → place SELL one level above
// SELL filled → place BUY one level below
func (e *GridEngine) flipOrder(filledLevel *GridLevel) {
	e.mu.Lock()
	var targetLevel *GridLevel

	if filledLevel.Side == exchanges.OrderSideBuy {
		targetIdx := filledLevel.Index + 1
		if targetIdx < len(e.levels) {
			targetLevel = e.levels[targetIdx]
		}
	} else {
		targetIdx := filledLevel.Index - 1
		if targetIdx >= 0 {
			targetLevel = e.levels[targetIdx]
		}
	}
	e.mu.Unlock()

	if targetLevel == nil {
		e.logger.Warnw("[grid] no target level for flip, at grid boundary",
			"filledIndex", filledLevel.Index,
			"filledSide", filledLevel.Side,
		)
		return
	}

	// Skip if target already has an order
	e.mu.Lock()
	if targetLevel.Status == LevelOrderPending {
		e.mu.Unlock()
		e.logger.Debugw("[grid] target level already has order, skipping flip",
			"targetIndex", targetLevel.Index,
		)
		return
	}

	// Set target level direction
	if filledLevel.Side == exchanges.OrderSideBuy {
		targetLevel.Side = exchanges.OrderSideSell
	} else {
		targetLevel.Side = exchanges.OrderSideBuy
	}
	e.mu.Unlock()

	if err := e.placeGridOrder(targetLevel); err != nil {
		e.logger.Errorw("[grid] flip order failed",
			"targetIndex", targetLevel.Index,
			"side", targetLevel.Side,
			"price", targetLevel.Price,
			"error", err,
		)
	}
}

// handleOrderCancel handles order cancellation → auto re-place.
func (e *GridEngine) handleOrderCancel(order *exchanges.Order) {
	level, mapKey := e.findLevelByOrder(order)
	if level == nil {
		return
	}

	e.logger.Warnw("[grid] order cancelled",
		"index", level.Index,
		"side", level.Side,
		"price", level.Price,
		"oid", order.OrderID,
		"status", order.Status,
	)

	e.orderToLevel.Delete(mapKey)

	e.mu.Lock()
	level.Status = LevelEmpty
	level.OrderID = ""
	e.mu.Unlock()

	// Auto re-place if engine is still running (goroutine to avoid blocking WS readLoop)
	go func() {
		select {
		case <-e.ctx.Done():
			return
		default:
		}

		// Brief delay before retry (longer for rejections)
		delay := 1 * time.Second
		if order.Status == exchanges.OrderStatusRejected {
			delay = 2 * time.Second
		}
		time.Sleep(delay)

		select {
		case <-e.ctx.Done():
			return
		default:
		}

		e.logger.Infow("[grid] re-placing cancelled order",
			"index", level.Index,
			"side", level.Side,
			"price", level.Price,
		)
		if err := e.placeGridOrder(level); err != nil {
			e.logger.Errorw("[grid] re-place order failed",
				"index", level.Index,
				"error", err,
			)
		}
	}()
}

// ============================================================================
// Monitor
// ============================================================================

func (e *GridEngine) monitorLoop() {
	ticker := time.NewTicker(PositionCheckInterval)
	defer ticker.Stop()

	for {
		select {
		case <-e.ctx.Done():
			return
		case <-ticker.C:
			e.checkStopConditions()
			e.printGridStatus()
		}
	}
}

func (e *GridEngine) checkStopConditions() {
	e.bboMu.RLock()
	bestBid := e.bestBid
	bestAsk := e.bestAsk
	e.bboMu.RUnlock()

	// Stop loss
	if e.cfg.StopLossPrice > 0 {
		stopPrice := decimal.NewFromFloat(e.cfg.StopLossPrice)
		if bestBid.LessThanOrEqual(stopPrice) {
			e.logger.Errorw("[monitor] STOP LOSS triggered — aborting",
				"price", bestBid,
				"stopLoss", stopPrice,
			)
			e.cancel()
			return
		}
	}

	// Take profit
	if e.cfg.TakeProfitPrice > 0 {
		tpPrice := decimal.NewFromFloat(e.cfg.TakeProfitPrice)
		if bestAsk.GreaterThanOrEqual(tpPrice) {
			e.logger.Errorw("[monitor] TAKE PROFIT triggered — aborting",
				"price", bestAsk,
				"takeProfit", tpPrice,
			)
			e.cancel()
			return
		}
	}
}

func (e *GridEngine) printGridStatus() {
	e.mu.Lock()
	defer e.mu.Unlock()

	buyCount := 0
	sellCount := 0
	emptyCount := 0

	for _, level := range e.levels {
		switch {
		case level.Status == LevelOrderPending && level.Side == exchanges.OrderSideBuy:
			buyCount++
		case level.Status == LevelOrderPending && level.Side == exchanges.OrderSideSell:
			sellCount++
		default:
			emptyCount++
		}
	}

	e.bboMu.RLock()
	mid := e.bestBid.Add(e.bestAsk).Div(decimal.NewFromInt(2))
	e.bboMu.RUnlock()

	e.logger.Infow("[monitor] grid status",
		"buyOrders", buyCount,
		"sellOrders", sellCount,
		"emptyLevels", emptyCount,
		"realizedProfit", e.realizedProfit,
		"currentPrice", mid,
	)
}
