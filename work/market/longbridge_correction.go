package market

import (
	"context"
	"fmt"
	"strings"
)

// reconcileClosedUSMinute uses the upstream history endpoint, not the live
// candle cache, and accepts only the requested bar identity.
func (h Longbridge) reconcileClosedUSMinute(ctx context.Context, symbol string, provisional Bar) (Bar, error) {
	bars, err := h.hubKlines(ctx, symbol, "1m", provisional.T+59_999, 4)
	if err != nil {
		return Bar{}, err
	}
	for _, b := range bars {
		if b.T == provisional.T && (provisional.Session == "" || strings.EqualFold(b.Session, provisional.Session)) &&
			b.V >= 0 && b.H >= max(b.O, b.C) && b.L <= min(b.O, b.C) && b.H >= b.L {
			b.Finality = FinalityConfirmed
			return b, nil
		}
	}
	return Bar{}, fmt.Errorf("longbridge hub: closed candle not found in history")
}
