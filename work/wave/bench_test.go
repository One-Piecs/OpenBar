package wave

import (
	"fmt"
	"math"
	"testing"
	"time"
)

func genBenchRawBars(n int, stepMs int64, extended bool) []RawBar {
	if n <= 0 {
		return nil
	}
	base := time.Date(2010, 1, 4, 14, 30, 0, 0, time.UTC)
	if !extended && stepMs >= 86_400_000 {
		base = time.Date(2005, 1, 3, 0, 0, 0, 0, time.UTC)
	}
	out := make([]RawBar, 0, n)
	price := 100.0
	t := base
	for len(out) < n {
		if stepMs >= 86_400_000 {
			for t.Weekday() == time.Saturday || t.Weekday() == time.Sunday {
				t = t.AddDate(0, 0, 1)
			}
		} else {
			if t.Weekday() == time.Saturday || t.Weekday() == time.Sunday {
				t = t.Add(time.Hour)
				continue
			}
		}
		i := len(out)
		cycle := i % 40
		delta := 0.9
		switch {
		case cycle < 12:
			delta = 1.25
		case cycle < 19:
			delta = -1.05
		case cycle < 32:
			delta = 1.35
		default:
			delta = -1.15
		}
		o := price
		c := math.Max(10.0, o+delta)
		hi := math.Max(o, c) + 0.7
		lo := math.Min(o, c) - 0.7
		ms := t.UnixMilli()
		out = append(out, RawBar{
			Time:      ms,
			CloseTime: ms + stepMs,
			Open:      o,
			High:      hi,
			Low:       lo,
			Close:     c,
			Volume:    1000 + float64(i%11)*100,
			Source:    "bench",
		})
		price = c
		if stepMs >= 86_400_000 {
			t = t.AddDate(0, 0, 1)
		} else {
			t = t.Add(time.Duration(stepMs) * time.Millisecond)
		}
	}
	return out
}

func rawToWaveBars(raw []RawBar) []Bar {
	out := make([]Bar, len(raw))
	for i, r := range raw {
		lbl := UTCLabel(time.UnixMilli(r.Time).UTC())
		out[i] = Bar{
			Time:      r.Time,
			CloseTime: r.CloseTime,
			Label:     lbl,
			PeriodEnd: lbl,
			Open:      r.Open,
			High:      r.High,
			Low:       r.Low,
			Close:     r.Close,
			Volume:    r.Volume,
			HighOn:    lbl,
			LowOn:     lbl,
			HighTime:  r.Time,
			LowTime:   r.Time,
		}
	}
	return out
}

func BenchmarkWilderATR(b *testing.B) {
	for _, n := range []int{1000, 3000, 10000, 100000} {
		bars := rawToWaveBars(genBenchRawBars(n, 3_600_000, true))
		b.Run(fmt.Sprintf("%d", n), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				_ = WilderATR(bars, 14)
			}
		})
	}
}

func BenchmarkDetectPivots(b *testing.B) {
	for _, n := range []int{1000, 3000, 10000, 100000} {
		bars := rawToWaveBars(genBenchRawBars(n, 3_600_000, true))
		atr := WilderATR(bars, 14)
		b.Run(fmt.Sprintf("%d", n), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				_ = Detect(bars, 1.8, 2, 14, nil, atr)
			}
		})
	}
}

func BenchmarkPivotDetectorIncremental(b *testing.B) {
	for _, n := range []int{1000, 3000, 10000, 100000} {
		bars := rawToWaveBars(genBenchRawBars(n, 3_600_000, true))
		b.Run(fmt.Sprintf("%d", n), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				st := NewATRState(14)
				det := NewPivotDetector(1.8, 2, nil)
				for _, bar := range bars {
					v, ok := st.Update(bar)
					det.StepClosed(bar, v, ok)
				}
				_ = det.Snapshot()
			}
		})
	}
}

func BenchmarkEvaluateSeries(b *testing.B) {
	cfg := DefaultConfig()
	for _, n := range []int{1000, 3000, 10000, 100000} {
		bars := genBenchRawBars(n, 3_600_000, true)
		parent := genBenchRawBars(max(20, n/4), 4*3_600_000, true)
		b.Run(fmt.Sprintf("%d", n), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				_ = EvaluateSeries(bars, parent, cfg, Degree1H, "BTCUSDT", "", true)
			}
		})
	}
}

func BenchmarkAnalyzeMultiTimeframe(b *testing.B) {
	cfg := DefaultConfig()
	for _, n := range []int{1000, 3000, 10000} {
		daily := genBenchRawBars(n, 86_400_000, false)
		hourlyN := min(n, 1500)
		hourlyStart := time.UnixMilli(daily[len(daily)-1].Time).AddDate(0, 0, -90)
		hourly := make([]RawBar, 0, hourlyN)
		t := hourlyStart
		price := 150.0
		for len(hourly) < hourlyN {
			if t.Weekday() != time.Saturday && t.Weekday() != time.Sunday && t.Hour() >= 4 && t.Hour() < 20 {
				delta := 0.4
				if len(hourly)%14 >= 8 {
					delta = -0.35
				}
				o := price
				c := o + delta
				ms := t.UnixMilli()
				hourly = append(hourly, RawBar{
					Time: ms, CloseTime: ms + 3_600_000,
					Open: o, High: max(o, c) + 0.3, Low: min(o, c) - 0.3, Close: c, Volume: 500, Source: "bench",
				})
				price = c
			}
			t = t.Add(time.Hour)
		}
		lastObs := time.UnixMilli(daily[len(daily)-1].Time).Add(24 * time.Hour)
		b.Run(fmt.Sprintf("%d", n), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				_, err := Analyze(AnalysisInput{
					Symbol:           "US:AAPL",
					Calendar:         "XNYS",
					Session:          "eth",
					ExtendedHourly:   true,
					ObservedAt:       lastObs,
					AsOf:             lastObs,
					HourlyObservedAt: lastObs,
					Daily:            daily,
					Hourly:           hourly,
				}, cfg)
				if err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkPriceSlice(b *testing.B) {
	daily := genBenchRawBars(2500, 86_400_000, false)
	hourlyStart := time.Date(2019, 1, 2, 0, 0, 0, 0, time.UTC)
	hourly := make([]RawBar, 0, 10000)
	t := hourlyStart
	for len(hourly) < 10000 {
		if t.Weekday() != time.Saturday && t.Weekday() != time.Sunday {
			ms := t.UnixMilli()
			hourly = append(hourly, RawBar{
				Time: ms, CloseTime: ms + 3_600_000,
				Open: 100, High: 101, Low: 99, Close: 100.5, Volume: 100, Source: "bench",
			})
		}
		t = t.Add(time.Hour)
	}
	obs := t.Add(time.Hour)
	mb, err := NewMarketBars(daily, hourly, obs, obs, MarketOpts{
		CalendarName:     "XNYS",
		Extended:         true,
		SupportsIntraday: true,
	})
	if err != nil {
		b.Fatal(err)
	}
	midStart := daily[len(daily)/2].Time
	dStart := time.UnixMilli(midStart).UTC().Format("2006-01-02")
	dEnd := mb.Daily[len(mb.Daily)-10].date
	hStart := mb.HourPrices[len(mb.HourPrices)/2].Time
	hEnd := mb.HourPrices[len(mb.HourPrices)-5].Time

	b.Run("Daily_2500", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			s := mb.PriceSlice(Degree1D, dStart, dEnd, true)
			if len(s) == 0 {
				b.Fatal("empty daily slice")
			}
		}
	})
	b.Run("Hourly_10000", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			s := mb.PriceSlice(Degree1H, hStart, hEnd, true)
			if len(s) == 0 {
				b.Fatal("empty hourly slice")
			}
		}
	})
}

func BenchmarkAutoScaleSwitch(b *testing.B) {
	cfg := DefaultConfig()
	cfg.ScaleMode = ScaleAuto
	for _, n := range []int{10000, 100000} {
		bars := genBenchRawBars(n, 3_600_000, true)
		// Escalate recent closes >20x to trigger causal Auto->Log switch mid-series.
		half := n / 2
		for i := half; i < len(bars); i++ {
			mul := 1.0 + 25.0*float64(i-half)/float64(max(1, len(bars)-half))
			bars[i].Open *= mul
			bars[i].High *= mul
			bars[i].Low *= mul
			bars[i].Close *= mul
		}
		b.Run(fmt.Sprintf("%d", n), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				out := EvaluateSeries(bars, nil, cfg, Degree1H, "BTCUSDT", "", true)
				if out[len(out)-1].EffectiveScale != ScaleLog {
					b.Fatalf("expected ScaleLog at tail, got %s", out[len(out)-1].EffectiveScale)
				}
			}
		})
	}
}

func BenchmarkNormalizeBars(b *testing.B) {
	base := genBenchRawBars(5000, 86_400_000, false)
	dirty := make([]RawBar, 0, len(base)+200)
	dirty = append(dirty, base...)
	for i := 0; i < 100; i++ {
		dirty = append(dirty, base[i*40]) // duplicates
	}
	// Swap adjacent chunks out of order.
	for i := 10; i+1 < 500; i += 20 {
		dirty[i], dirty[i+1] = dirty[i+1], dirty[i]
	}
	b.ReportAllocs()
	for b.Loop() {
		norm, _ := NormalizeBars(dirty, false, time.UTC)
		if len(norm) != len(base) {
			b.Fatalf("unexpected len %d want %d", len(norm), len(base))
		}
	}
}

func BenchmarkCalendarResolveCloseTime(b *testing.B) {
	openUS := time.Date(2025, 3, 12, 14, 30, 0, 0, time.UTC)
	openCN := time.Date(2025, 3, 12, 1, 30, 0, 0, time.UTC)
	openHK := time.Date(2025, 3, 12, 2, 0, 0, 0, time.UTC)
	b.ReportAllocs()
	for b.Loop() {
		_, _, _ = ResolveBarCloseTimeForSession("XNYS", "rth", "1h", openUS)
		_, _, _ = ResolveBarCloseTimeForSession("XNYS", "eth", "1h", openUS)
		_, _, _ = ResolveBarCloseTimeForSession("XSHG", "rth", "1d", openCN)
		_, _, _ = ResolveBarCloseTimeForSession("XHKG", "rth", "1h", openHK)
	}
}

func BenchmarkReplayStepByStep(b *testing.B) {
	daily := genBenchRawBars(220, 86_400_000, false)
	cfg := DefaultConfig()
	obsEnd := time.UnixMilli(daily[len(daily)-1].CloseTime)
	b.ReportAllocs()
	for b.Loop() {
		for idx := 120; idx < len(daily); idx += 5 {
			asOf := time.UnixMilli(daily[idx].CloseTime)
			_, err := Analyze(AnalysisInput{
				Symbol:     "BTCUSDT",
				Calendar:   "24/7",
				ObservedAt: obsEnd,
				AsOf:       asOf,
				Daily:      daily,
			}, cfg)
			if err != nil {
				b.Fatal(err)
			}
		}
	}
}
