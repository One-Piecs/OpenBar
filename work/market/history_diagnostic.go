package market

import "strings"

// Only stable, non-secret diagnostics cross the Hub request boundary.
// Preserve the reason that matters to Wave without showing URLs or tokens.
func HistoryDiagnostic(err error) string {
	switch {
	case err == nil:
		return ""
	case strings.Contains(err.Error(), "ambiguous history row"):
		return "AMBIGUOUS_HISTORY"
	case strings.Contains(err.Error(), "conflicting longbridge candle timestamp"):
		return "CONFLICTING_CANDLES"
	case strings.Contains(err.Error(), "invalid longbridge candle session"):
		return "INVALID_SESSION"
	case strings.Contains(err.Error(), "invalid longbridge candle"):
		return "INVALID_OHLCV"
	default:
		return HubDiagnostic(err)+historyPageDiagnostic(err)
	}
}

