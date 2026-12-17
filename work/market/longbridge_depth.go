package market

import (
	"context"
	"encoding/json/v2"
	"errors"
	"math"
	"net/url"
	"strings"
	"time"

	lbhub "github.com/One-Piecs/longbridge-hub/v2/hub"
)

// SupportsLongbridgeDepth reports whether a listed instrument has a Longbridge
// symbol that can have an order book. The account determines the actual depth.
func SupportsLongbridgeDepth(id string) bool {
	_, ok := longbridgeDepthSymbol(id)
	return ok
}

func longbridgeDepthSymbol(id string) (string, bool) {
	symbol, ok := hubSymbol(id)
	if !ok {
		return "", false
	}
	instrument, _ := InstrumentOf(id)
	if instrument.Index || strings.HasPrefix(instrument.Code, ".") || strings.HasPrefix(instrument.Code, "^") {
		return "", false
	}
	return symbol, true
}

type LongbridgeDepthUpdate struct {
	Book    OrderBook
	Pushed  bool
	Delayed bool
}

// WatchDepth publishes a snapshot and then replacement books from the same
// Hub endpoint. A disconnect or Hub gap ends the watch so the caller can reseed.
func (h Longbridge) WatchDepth(ctx context.Context, id string, publish func(LongbridgeDepthUpdate)) error {
	symbol, ok := longbridgeDepthSymbol(id)
	if !ok {
		return errors.New("longbridge hub: unsupported order book symbol")
	}
	var snapshot lbhub.NormalizedDepth
	seedCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	endpoint, err := h.getWithEndpoint(seedCtx, "/v1/depth", url.Values{"symbol": {symbol}}, &snapshot)
	cancel()
	if err != nil {
		return err
	}
	if !h.endpointCurrent(endpoint) {
		return errHubResync
	}
	last, err := time.Parse(time.RFC3339Nano, snapshot.Timestamp)
	if snapshot.Symbol != symbol || err != nil {
		return errors.New("longbridge hub: invalid depth snapshot")
	}

	delayed := longbridgeOrderFlowDelayed(endpoint, snapshot.Market)
	publish(LongbridgeDepthUpdate{Book: longbridgeDepthBook(id, snapshot, last), Delayed: delayed})

	request := map[string]any{"action": "subscribe", "symbols": []string{symbol}, "channels": []string{"depth"}}
	return h.streamAt(ctx, endpoint, request, func(msg []byte) error {
		var frame struct {
			Type   string                `json:"type"`
			Symbol string                `json:"symbol"`
			Data   lbhub.NormalizedDepth `json:"data"`
		}
		if err := json.Unmarshal(msg, &frame); err != nil {
			return err
		}
		if frame.Type != "depth" || frame.Symbol != symbol || frame.Data.Symbol != symbol {
			return nil
		}
		if !h.endpointCurrent(endpoint) {
			return errHubResync
		}
		at, err := time.Parse(time.RFC3339Nano, frame.Data.Timestamp)
		if err != nil {
			return err
		}
		// The first frame can be the Hub's cached book from before our pull.
		if at.Before(last) {
			return nil
		}
		last = at
		publish(LongbridgeDepthUpdate{Book: longbridgeDepthBook(id, frame.Data, at), Pushed: true, Delayed: delayed})
		return nil
	})
}

func longbridgeOrderFlowDelayed(endpoint LongbridgeEndpoint, market lbhub.MarketCode) bool {
	for _, entitlement := range endpoint.Meta.MarketLevels() {
		if entitlement.Market == string(market) {
			return entitlement.Level == "Delay"
		}
	}
	return false
}

func longbridgeDepthBook(id string, depth lbhub.NormalizedDepth, at time.Time) OrderBook {
	return OrderBook{
		Symbol: id, UpdatedAt: at.UnixMilli(),
		Bids: longbridgeDepthLevels(depth.Bids, true),
		Asks: longbridgeDepthLevels(depth.Asks, false),
	}
}

func longbridgeDepthLevels(rows []lbhub.NormalizedDepthLevel, bid bool) []DepthLevel {
	levels := make([]DepthLevel, 0, len(rows))
	for _, row := range rows {
		if row.Price == nil || *row.Price <= 0 || math.IsNaN(*row.Price) || math.IsInf(*row.Price, 0) || row.Volume <= 0 {
			continue
		}
		levels = append(levels, DepthLevel{Price: *row.Price, Qty: float64(row.Volume)})
	}
	return cumulativeDepthLevels(levels, bid)
}
