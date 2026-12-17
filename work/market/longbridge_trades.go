package market

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"errors"
	"math"
	"net/url"
	"slices"
	"strconv"
	"time"

	lbhub "github.com/One-Piecs/longbridge-hub/v2/hub"
)

const longbridgeRecentTrades = 50

type LongbridgeTrade struct {
	Time      int64
	Price     float64
	Volume    int64
	Direction string
}

type LongbridgeTradesUpdate struct {
	// Trades are ordered from oldest to newest within the recent window.
	Trades  []LongbridgeTrade
	Pushed  bool
	Delayed bool
}

// WatchTrades seeds recent trades and follows the prints available on that
// endpoint. After a gap, the caller opens a new watch with a fresh window.
func (h Longbridge) WatchTrades(ctx context.Context, id string, publish func(LongbridgeTradesUpdate)) error {
	symbol, ok := longbridgeDepthSymbol(id)
	if !ok {
		return errors.New("longbridge hub: unsupported trades symbol")
	}
	var snapshot struct {
		Symbol string                  `json:"symbol"`
		Market lbhub.MarketCode        `json:"market"`
		Trades []lbhub.NormalizedTrade `json:"trades"`
	}
	seedCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	query := url.Values{"symbol": {symbol}, "count": {strconv.Itoa(longbridgeRecentTrades)}}
	endpoint, err := h.getWithEndpoint(seedCtx, "/v1/trades", query, &snapshot)
	cancel()
	if err != nil {
		return err
	}
	if !h.endpointCurrent(endpoint) {
		return errHubResync
	}
	if snapshot.Symbol != symbol {
		return errors.New("longbridge hub: invalid trades snapshot")
	}
	delayed := longbridgeOrderFlowDelayed(endpoint, snapshot.Market)
	rows := recentLongbridgeTrades(nil, parseLongbridgeTrades(snapshot.Trades))
	publish(LongbridgeTradesUpdate{Trades: slices.Clone(rows), Delayed: delayed})

	pushed := false
	request := map[string]any{"action": "subscribe", "symbols": []string{symbol}, "channels": []string{"trades"}}
	return h.streamAt(ctx, endpoint, request, func(msg []byte) error {
		var frame struct {
			Type   string                  `json:"type"`
			Symbol string                  `json:"symbol"`
			Trades []lbhub.NormalizedTrade `json:"trades"`
		}
		if err := json.Unmarshal(msg, &frame); err != nil {
			return err
		}
		if frame.Type != "trades" || frame.Symbol != symbol {
			return nil
		}
		if !h.endpointCurrent(endpoint) {
			return errHubResync
		}
		batch := parseLongbridgeTrades(frame.Trades)
		if !pushed && len(rows) > 0 {
			batch = afterTradesSnapshot(rows, batch)
		}
		if len(batch) == 0 {
			return nil
		}
		pushed = true
		rows = recentLongbridgeTrades(rows, batch)
		publish(LongbridgeTradesUpdate{Trades: slices.Clone(rows), Pushed: true, Delayed: delayed})
		return nil
	})
}

func parseLongbridgeTrades(raw []lbhub.NormalizedTrade) []LongbridgeTrade {
	trades := make([]LongbridgeTrade, 0, len(raw))
	for _, row := range raw {
		if row.Time <= 0 || row.Price <= 0 || row.Volume <= 0 || math.IsNaN(row.Price) || math.IsInf(row.Price*float64(row.Volume), 0) {
			continue
		}
		trades = append(trades, LongbridgeTrade{Time: row.Time, Price: row.Price, Volume: row.Volume, Direction: row.Direction})
	}
	slices.SortStableFunc(trades, func(a, b LongbridgeTrade) int { return cmp.Compare(a.Time, b.Time) })
	return trades
}

func recentLongbridgeTrades(recent, additions []LongbridgeTrade) []LongbridgeTrade {
	rows := append(recent, additions...)
	slices.SortStableFunc(rows, func(a, b LongbridgeTrade) int { return cmp.Compare(a.Time, b.Time) })
	return rows[max(0, len(rows)-longbridgeRecentTrades):]
}

func afterTradesSnapshot(snapshot, batch []LongbridgeTrade) []LongbridgeTrade {
	last := snapshot[len(snapshot)-1].Time
	first := slices.IndexFunc(batch, func(trade LongbridgeTrade) bool { return trade.Time >= last })
	if first < 0 {
		return nil
	}
	batch = batch[first:]
	// The API has no execution ID. Reconcile only the boundary overlap and
	// preserve otherwise identical executions within live batches.
	for overlap := min(len(snapshot), len(batch)); overlap > 0; overlap-- {
		if slices.Equal(snapshot[len(snapshot)-overlap:], batch[:overlap]) {
			return batch[overlap:]
		}
	}
	return batch
}
