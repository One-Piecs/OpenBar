package wave

import "testing"

func TestWaveDailyRevisionInvalidatesMTF(t *testing.T) {
	daily := []RawBar{{Time: 1, Open: 10, High: 12, Low: 9, Close: 11, Volume: 4}}
	before := ComputeDataRevision(daily, nil)
	changed := append([]RawBar(nil), daily...)
	changed[0].Close = 11.5
	if before == ComputeDataRevision(changed, nil) {
		t.Fatal("daily input revision did not change the multi-timeframe revision")
	}
}

func TestWaveHourlyRevisionInvalidatesMTF(t *testing.T) {
	daily := []RawBar{{Time: 1, Open: 10, High: 12, Low: 9, Close: 11, Volume: 4}}
	hourly := []RawBar{{Time: 2, CloseTime: 3, Open: 11, High: 12, Low: 10, Close: 11.5, Volume: 3}}
	before := ComputeDataRevision(daily, hourly)
	changed := append([]RawBar(nil), hourly...)
	changed[0].High = 13
	if before == ComputeDataRevision(daily, changed) {
		t.Fatal("hourly input revision did not change the multi-timeframe revision")
	}
}

func TestWaveHistoricalOHLCVRevision(t *testing.T) {
	bars := []RawBar{{Time: 1, Open: 10, High: 12, Low: 9, Close: 11}, {Time: 2, Open: 11, High: 13, Low: 10, Close: 12}}
	before := ComputeDataRevision(bars, nil)
	changed := append([]RawBar(nil), bars...)
	changed[0].Volume++
	if before == ComputeDataRevision(changed, nil) {
		t.Fatal("historical volume revision did not invalidate the full input digest")
	}
}

func TestWaveSameLastCloseDifferentHistory(t *testing.T) {
	a := []RawBar{{Time: 1, Open: 10, High: 12, Low: 9, Close: 11}, {Time: 2, Open: 11, High: 13, Low: 10, Close: 12}}
	b := append([]RawBar(nil), a...)
	b[0].High = 14
	if a[len(a)-1].Close != b[len(b)-1].Close || ComputeDataRevision(a, nil) == ComputeDataRevision(b, nil) {
		t.Fatal("same terminal close concealed a historical OHLC revision")
	}
}

func TestWaveSourceSwitchInvalidation(t *testing.T) {
	bars := "bars-v1"
	feed := ComputeAnalysisRevision(bars, "market.Binance", CalendarVersion, "rth", "split", 100)
	hub := ComputeAnalysisRevision(bars, "market.Longbridge", CalendarVersion, "rth", "split", 100)
	if feed == hub {
		t.Fatal("data source switch reused the same analysis revision")
	}
}

func TestWaveAdjustmentSwitchInvalidation(t *testing.T) {
	bars := "bars-v1"
	forward := ComputeAnalysisRevision(bars, "market.Longbridge", CalendarVersion, "rth", "forward", 100)
	split := ComputeAnalysisRevision(bars, "market.Longbridge", CalendarVersion, "rth", "split", 100)
	if forward == split {
		t.Fatal("adjustment switch reused the same analysis revision")
	}
}

func TestWaveReplayCacheIsolation(t *testing.T) {
	bars := ComputeAnalysisRevision("bars-v1", "market.Binance", CalendarVersion, "default", "none", 100)
	live := ComputeAnalysisRevision(bars, "market.Binance", CalendarVersion, "default", "none", 0)
	replay := ComputeAnalysisRevision(bars, "market.Binance", CalendarVersion, "default", "none", 50)
	if live == replay {
		t.Fatal("replay analysis reused live input revision")
	}
}

func TestWaveCalendarRevisionInvalidatesCache(t *testing.T) {
	v1 := ComputeAnalysisRevision("bars", "market.Longbridge", "calendar-v1", "rth", "forward", 100)
	v2 := ComputeAnalysisRevision("bars", "market.Longbridge", "calendar-v2", "rth", "forward", 100)
	if v1 == v2 {
		t.Fatal("calendar version change did not invalidate analysis revision")
	}
}
