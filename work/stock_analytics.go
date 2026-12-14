package main

import (
	"math"
	"slices"
	"strings"
	"time"

	"candle/market"
)

type StockAnalytics struct {
	AvgVolume30D float64
	LatestVolume float64
	Performance  []StockPerfMetric
	Seasonality  []SeasonalitySeries
	Beta1Y       *float64
	Technicals   TechnicalGauge
}

type StockPerfMetric struct {
	Label     string
	ChangePct float64
	Valid     bool
}

type SeasonalitySeries struct {
	Year   int
	Points []SeasonalityPoint
}

type SeasonalityPoint struct {
	DayOfYear int
	ReturnPct float64
}

type TechnicalGauge struct {
	Score   float64
	Verdict string
	Buy     int
	Neutral int
	Sell    int
}

// BenchmarkSymbolFor returns the market index/ETF benchmark used for 1Y Beta calculation.
func BenchmarkSymbolFor(sym string) string {
	switch {
	case strings.HasPrefix(sym, "US:"):
		if sym == "US:SPY" {
			return ""
		}
		return "US:SPY"
	case strings.HasPrefix(sym, "HKEX:"):
		if sym == "HKEX:02800" {
			return ""
		}
		return "HKEX:02800"
	case strings.HasPrefix(sym, "SSE:"), strings.HasPrefix(sym, "SZSE:"):
		if sym == "SSE:000300" {
			return ""
		}
		return "SSE:000300"
	default:
		return ""
	}
}

// DaysUntilDate parses dateStr (YYYY-MM-DD) and returns non-negative days remaining from now.
func DaysUntilDate(dateStr string, now time.Time) (int, bool) {
	dateStr = strings.TrimSpace(dateStr)
	if dateStr == "" {
		return 0, false
	}
	loc := now.Location()
	if loc == nil {
		loc = time.UTC
	}
	target, err := time.ParseInLocation("2006-01-02", dateStr, loc)
	if err != nil {
		return 0, false
	}
	y, m, d := now.In(loc).Date()
	today := time.Date(y, m, d, 0, 0, 0, 0, loc)
	days := int(math.Round(target.Sub(today).Hours() / 24))
	if days < 0 {
		return 0, false
	}
	return days, true
}

// ComputeStockAnalytics derives 30D average volume, 1W-1Y returns, multi-year
// seasonality curves, 1Y Beta against benchmark daily bars, and a composite
// technicals gauge strictly from daily OHLCV history.
func ComputeStockAnalytics(daily []market.Bar, benchDaily []market.Bar, now time.Time) StockAnalytics {
	bars := cleanSortedDailyBars(daily)
	if len(bars) == 0 {
		return StockAnalytics{}
	}
	out := StockAnalytics{
		LatestVolume: bars[len(bars)-1].V,
		AvgVolume30D: computeAvgVolume(bars, 30),
		Performance:  computePerformance(bars, now),
		Seasonality:  computeSeasonality(bars),
		Technicals:   computeTechnicalGauge(bars),
	}
	if len(benchDaily) > 0 {
		out.Beta1Y = computeBeta1Y(bars, cleanSortedDailyBars(benchDaily))
	}
	return out
}

func cleanSortedDailyBars(in []market.Bar) []market.Bar {
	if len(in) == 0 {
		return nil
	}
	out := make([]market.Bar, 0, len(in))
	for _, b := range in {
		if b.T <= 0 || b.C <= 0 || math.IsNaN(b.C) || math.IsInf(b.C, 0) {
			continue
		}
		out = append(out, b)
	}
	if len(out) == 0 {
		return nil
	}
	slices.SortFunc(out, func(a, b market.Bar) int {
		if a.T < b.T {
			return -1
		}
		if a.T > b.T {
			return 1
		}
		return 0
	})
	n := 0
	for _, b := range out {
		if n > 0 && out[n-1].T == b.T {
			out[n-1] = b
			continue
		}
		out[n] = b
		n++
	}
	return out[:n]
}

func computeAvgVolume(bars []market.Bar, n int) float64 {
	if len(bars) == 0 || n <= 0 {
		return 0
	}
	start := max(0, len(bars)-n)
	var sum float64
	var cnt int
	for _, b := range bars[start:] {
		if b.V > 0 && !math.IsNaN(b.V) && !math.IsInf(b.V, 0) {
			sum += b.V
			cnt++
		}
	}
	if cnt == 0 {
		return 0
	}
	return sum / float64(cnt)
}

func computePerformance(bars []market.Bar, now time.Time) []StockPerfMetric {
	last := bars[len(bars)-1]
	ref := time.UnixMilli(last.T).UTC()
	if !now.IsZero() && now.UTC().Before(ref) {
		ref = now.UTC()
	}

	atOrBefore := func(target time.Time) (float64, bool) {
		ms := target.UnixMilli()
		idx := -1
		for i := len(bars) - 1; i >= 0; i-- {
			if bars[i].T <= ms {
				idx = i
				break
			}
		}
		if idx < 0 || idx == len(bars)-1 || bars[idx].C <= 0 {
			return 0, false
		}
		return (last.C/bars[idx].C - 1) * 100, true
	}

	ytdPct, ytdOK := func() (float64, bool) {
		jan1 := time.Date(ref.Year(), 1, 1, 0, 0, 0, 0, time.UTC).UnixMilli()
		prevIdx := -1
		firstInYear := -1
		for i, b := range bars {
			if b.T < jan1 {
				prevIdx = i
			} else if firstInYear < 0 {
				firstInYear = i
				break
			}
		}
		baseIdx := prevIdx
		if baseIdx < 0 {
			baseIdx = firstInYear
		}
		if baseIdx < 0 || baseIdx >= len(bars)-1 || bars[baseIdx].C <= 0 {
			return 0, false
		}
		return (last.C/bars[baseIdx].C - 1) * 100, true
	}()

	specs := []struct {
		label string
		t     time.Time
		isYTD bool
	}{
		{"1W", ref.AddDate(0, 0, -7), false},
		{"1M", ref.AddDate(0, -1, 0), false},
		{"3M", ref.AddDate(0, -3, 0), false},
		{"6M", ref.AddDate(0, -6, 0), false},
		{"YTD", time.Time{}, true},
		{"1Y", ref.AddDate(-1, 0, 0), false},
	}

	metrics := make([]StockPerfMetric, 0, len(specs))
	for _, sp := range specs {
		var pct float64
		var ok bool
		if sp.isYTD {
			pct, ok = ytdPct, ytdOK
		} else {
			pct, ok = atOrBefore(sp.t)
		}
		metrics = append(metrics, StockPerfMetric{Label: sp.label, ChangePct: pct, Valid: ok})
	}
	return metrics
}

func computeSeasonality(bars []market.Bar) []SeasonalitySeries {
	if len(bars) < 2 {
		return nil
	}
	byYear := make(map[int][]market.Bar)
	yearOrder := make([]int, 0, 4)
	for _, b := range bars {
		y := time.UnixMilli(b.T).UTC().Year()
		if _, exists := byYear[y]; !exists {
			yearOrder = append(yearOrder, y)
		}
		byYear[y] = append(byYear[y], b)
	}
	slices.Sort(yearOrder)
	if len(yearOrder) > 3 {
		yearOrder = yearOrder[len(yearOrder)-3:]
	}

	out := make([]SeasonalitySeries, 0, len(yearOrder))
	// Newest year first so legend shows e.g. 2026, 2025, 2024.
	for idx := len(yearOrder) - 1; idx >= 0; idx-- {
		y := yearOrder[idx]
		yb := byYear[y]
		if len(yb) < 2 {
			continue
		}
		var base float64
		if prevBars := byYear[y-1]; len(prevBars) > 0 {
			base = prevBars[len(prevBars)-1].C
		} else {
			base = yb[0].C
		}
		if base <= 0 {
			continue
		}
		pts := make([]SeasonalityPoint, 0, len(yb))
		for _, b := range yb {
			doy := time.UnixMilli(b.T).UTC().YearDay()
			pts = append(pts, SeasonalityPoint{
				DayOfYear: doy,
				ReturnPct: (b.C/base - 1) * 100,
			})
		}
		out = append(out, SeasonalitySeries{Year: y, Points: pts})
	}
	return out
}

func computeBeta1Y(stockBars, benchBars []market.Bar) *float64 {
	if len(stockBars) < 62 || len(benchBars) < 62 {
		return nil
	}
	dailyReturns := func(bars []market.Bar) map[string]float64 {
		m := make(map[string]float64, len(bars))
		for i := 1; i < len(bars); i++ {
			if bars[i-1].C <= 0 {
				continue
			}
			day := time.UnixMilli(bars[i].T).UTC().Format("2006-01-02")
			m[day] = bars[i].C/bars[i-1].C - 1
		}
		return m
	}
	benchRet := dailyReturns(benchBars)
	type pair struct{ s, b float64 }
	pairs := make([]pair, 0, 260)
	for i := 1; i < len(stockBars); i++ {
		if stockBars[i-1].C <= 0 {
			continue
		}
		day := time.UnixMilli(stockBars[i].T).UTC().Format("2006-01-02")
		rb, ok := benchRet[day]
		if !ok {
			continue
		}
		rs := stockBars[i].C/stockBars[i-1].C - 1
		if math.IsNaN(rs) || math.IsNaN(rb) || math.IsInf(rs, 0) || math.IsInf(rb, 0) {
			continue
		}
		pairs = append(pairs, pair{s: rs, b: rb})
	}
	if len(pairs) > 252 {
		pairs = pairs[len(pairs)-252:]
	}
	if len(pairs) < 60 {
		return nil
	}
	var sumS, sumB float64
	for _, p := range pairs {
		sumS += p.s
		sumB += p.b
	}
	n := float64(len(pairs))
	meanS, meanB := sumS/n, sumB/n
	var cov, varB float64
	for _, p := range pairs {
		ds := p.s - meanS
		db := p.b - meanB
		cov += ds * db
		varB += db * db
	}
	if varB <= 1e-12 {
		return nil
	}
	beta := cov / varB
	if math.IsNaN(beta) || math.IsInf(beta, 0) {
		return nil
	}
	return &beta
}

func computeTechnicalGauge(bars []market.Bar) TechnicalGauge {
	n := len(bars)
	if n < 15 {
		return TechnicalGauge{Verdict: "neutral"}
	}
	closes := make([]float64, n)
	highs := make([]float64, n)
	lows := make([]float64, n)
	vols := make([]float64, n)
	for i, b := range bars {
		closes[i], highs[i], lows[i], vols[i] = b.C, b.H, b.L, b.V
	}
	last := closes[n-1]
	var buy, neutral, sell int
	vote := func(v int) {
		switch {
		case v > 0:
			buy++
		case v < 0:
			sell++
		default:
			neutral++
		}
	}

	// Moving Averages (13 indicators).
	for _, period := range []int{10, 20, 30, 50, 100, 200} {
		if n >= period {
			if s, ok := lastSMA(closes, period); ok {
				vote(comparePriceMA(last, s))
			}
			if e, ok := lastEMA(closes, period); ok {
				vote(comparePriceMA(last, e))
			}
		}
	}
	if n >= 20 {
		if vw, ok := lastVWMA(closes, vols, 20); ok {
			vote(comparePriceMA(last, vw))
		}
	}

	// Oscillators (up to 8 indicators).
	if n >= 16 {
		if r, prev, ok := rsiPair(closes, 14); ok {
			switch {
			case r < 30 && r > prev:
				vote(1)
			case r > 70 && r < prev:
				vote(-1)
			default:
				vote(0)
			}
		}
	}
	if n >= 18 {
		if k, d, ok := stochKD(highs, lows, closes, 14, 3); ok {
			switch {
			case k < 20 && k > d:
				vote(1)
			case k > 80 && k < d:
				vote(-1)
			default:
				vote(0)
			}
		}
	}
	if n >= 22 {
		if c, prev, ok := cciPair(highs, lows, closes, 20); ok {
			switch {
			case c < -100 && c > prev:
				vote(1)
			case c > 100 && c < prev:
				vote(-1)
			default:
				vote(0)
			}
		}
	}
	if n >= 12 {
		momNow := closes[n-1] - closes[n-11]
		momPrev := closes[n-2] - closes[n-12]
		switch {
		case momNow > 0 && momNow > momPrev:
			vote(1)
		case momNow < 0 && momNow < momPrev:
			vote(-1)
		default:
			vote(0)
		}
	}
	if n >= 35 {
		if macdLine, sigLine, ok := lastMACD(closes, 12, 26, 9); ok {
			switch {
			case macdLine > sigLine:
				vote(1)
			case macdLine < sigLine:
				vote(-1)
			default:
				vote(0)
			}
		}
	}
	if n >= 16 {
		if wr, prev, ok := williamsRPair(highs, lows, closes, 14); ok {
			switch {
			case wr < -80 && wr > prev:
				vote(1)
			case wr > -20 && wr < prev:
				vote(-1)
			default:
				vote(0)
			}
		}
	}
	if n >= 15 {
		if bbp, prev, ok := bullBearPair(highs, lows, closes, 13); ok {
			switch {
			case bbp > 0 && bbp > prev:
				vote(1)
			case bbp < 0 && bbp < prev:
				vote(-1)
			default:
				vote(0)
			}
		}
	}
	if n >= 36 {
		if ao, prev, ok := awesomeOscPair(highs, lows); ok {
			switch {
			case ao > 0 && ao > prev:
				vote(1)
			case ao < 0 && ao < prev:
				vote(-1)
			default:
				vote(0)
			}
		}
	}

	total := buy + neutral + sell
	if total == 0 {
		return TechnicalGauge{Verdict: "neutral"}
	}
	score := float64(buy-sell) / float64(total)
	var verdict string
	switch {
	case score <= -0.5:
		verdict = "strong_sell"
	case score < -0.1:
		verdict = "sell"
	case score <= 0.1:
		verdict = "neutral"
	case score < 0.5:
		verdict = "buy"
	default:
		verdict = "strong_buy"
	}
	return TechnicalGauge{
		Score:   score,
		Verdict: verdict,
		Buy:     buy,
		Neutral: neutral,
		Sell:    sell,
	}
}

func comparePriceMA(price, ma float64) int {
	if ma <= 0 {
		return 0
	}
	if price > ma*1.0005 {
		return 1
	}
	if price < ma*0.9995 {
		return -1
	}
	return 0
}

func lastSMA(vals []float64, n int) (float64, bool) {
	if len(vals) < n || n <= 0 {
		return 0, false
	}
	var sum float64
	for _, v := range vals[len(vals)-n:] {
		sum += v
	}
	return sum / float64(n), true
}

func emaSeries(vals []float64, n int) ([]float64, bool) {
	if len(vals) < n || n <= 0 {
		return nil, false
	}
	out := make([]float64, len(vals))
	var sum float64
	for i := 0; i < n; i++ {
		sum += vals[i]
	}
	k := 2.0 / float64(n+1)
	out[n-1] = sum / float64(n)
	for i := n; i < len(vals); i++ {
		out[i] = vals[i]*k + out[i-1]*(1-k)
	}
	return out, true
}

func lastEMA(vals []float64, n int) (float64, bool) {
	s, ok := emaSeries(vals, n)
	if !ok {
		return 0, false
	}
	return s[len(s)-1], true
}

func lastVWMA(closes, vols []float64, n int) (float64, bool) {
	if len(closes) < n || len(vols) < n || n <= 0 {
		return 0, false
	}
	var pv, vv float64
	for i := len(closes) - n; i < len(closes); i++ {
		if vols[i] > 0 {
			pv += closes[i] * vols[i]
			vv += vols[i]
		}
	}
	if vv <= 0 {
		return 0, false
	}
	return pv / vv, true
}

func rsiPair(closes []float64, n int) (float64, float64, bool) {
	if len(closes) <= n+1 || n <= 0 {
		return 0, 0, false
	}
	var gain, loss float64
	for i := 1; i <= n; i++ {
		d := closes[i] - closes[i-1]
		if d > 0 {
			gain += d
		} else {
			loss -= d
		}
	}
	avgGain := gain / float64(n)
	avgLoss := loss / float64(n)
	calc := func(g, l float64) float64 {
		if l == 0 {
			if g == 0 {
				return 50
			}
			return 100
		}
		rs := g / l
		return 100 - 100/(1+rs)
	}
	prev := calc(avgGain, avgLoss)
	cur := prev
	for i := n + 1; i < len(closes); i++ {
		prev = cur
		d := closes[i] - closes[i-1]
		var g, l float64
		if d > 0 {
			g = d
		} else {
			l = -d
		}
		avgGain = (avgGain*float64(n-1) + g) / float64(n)
		avgLoss = (avgLoss*float64(n-1) + l) / float64(n)
		cur = calc(avgGain, avgLoss)
	}
	return cur, prev, true
}

func stochKD(highs, lows, closes []float64, kLen, dLen int) (float64, float64, bool) {
	if len(closes) < kLen+dLen {
		return 0, 0, false
	}
	ks := make([]float64, 0, dLen)
	for idx := len(closes) - dLen; idx < len(closes); idx++ {
		hi := highs[idx]
		lo := lows[idx]
		for j := idx - kLen + 1; j <= idx; j++ {
			if highs[j] > hi {
				hi = highs[j]
			}
			if lows[j] < lo {
				lo = lows[j]
			}
		}
		if hi == lo {
			ks = append(ks, 50)
		} else {
			ks = append(ks, (closes[idx]-lo)/(hi-lo)*100)
		}
	}
	var sum float64
	for _, k := range ks {
		sum += k
	}
	return ks[len(ks)-1], sum / float64(len(ks)), true
}

func cciPair(highs, lows, closes []float64, n int) (float64, float64, bool) {
	if len(closes) < n+1 {
		return 0, 0, false
	}
	tp := make([]float64, len(closes))
	for i := range closes {
		tp[i] = (highs[i] + lows[i] + closes[i]) / 3
	}
	calcAt := func(end int) float64 {
		start := end - n + 1
		var sum float64
		for i := start; i <= end; i++ {
			sum += tp[i]
		}
		sma := sum / float64(n)
		var dev float64
		for i := start; i <= end; i++ {
			dev += math.Abs(tp[i] - sma)
		}
		md := dev / float64(n)
		if md == 0 {
			return 0
		}
		return (tp[end] - sma) / (0.015 * md)
	}
	return calcAt(len(closes) - 1), calcAt(len(closes) - 2), true
}

func lastMACD(closes []float64, fast, slow, sig int) (float64, float64, bool) {
	if len(closes) < slow+sig {
		return 0, 0, false
	}
	ef, ok1 := emaSeries(closes, fast)
	es, ok2 := emaSeries(closes, slow)
	if !ok1 || !ok2 {
		return 0, 0, false
	}
	macdSlice := make([]float64, len(closes)-(slow-1))
	for i := slow - 1; i < len(closes); i++ {
		macdSlice[i-(slow-1)] = ef[i] - es[i]
	}
	sigSeries, ok3 := emaSeries(macdSlice, sig)
	if !ok3 {
		return 0, 0, false
	}
	return macdSlice[len(macdSlice)-1], sigSeries[len(sigSeries)-1], true
}

func williamsRPair(highs, lows, closes []float64, n int) (float64, float64, bool) {
	if len(closes) < n+1 {
		return 0, 0, false
	}
	calcAt := func(end int) float64 {
		hi := highs[end]
		lo := lows[end]
		for j := end - n + 1; j <= end; j++ {
			if highs[j] > hi {
				hi = highs[j]
			}
			if lows[j] < lo {
				lo = lows[j]
			}
		}
		if hi == lo {
			return -50
		}
		return (hi - closes[end]) / (hi - lo) * -100
	}
	return calcAt(len(closes) - 1), calcAt(len(closes) - 2), true
}

func bullBearPair(highs, lows, closes []float64, n int) (float64, float64, bool) {
	if len(closes) < n+1 {
		return 0, 0, false
	}
	es, ok := emaSeries(closes, n)
	if !ok {
		return 0, 0, false
	}
	i1 := len(closes) - 1
	i0 := len(closes) - 2
	cur := (highs[i1] - es[i1]) + (lows[i1] - es[i1])
	prev := (highs[i0] - es[i0]) + (lows[i0] - es[i0])
	return cur, prev, true
}

func awesomeOscPair(highs, lows []float64) (float64, float64, bool) {
	if len(highs) < 35 {
		return 0, 0, false
	}
	med := make([]float64, len(highs))
	for i := range highs {
		med[i] = (highs[i] + lows[i]) / 2
	}
	s5_1, _ := lastSMA(med, 5)
	s34_1, _ := lastSMA(med, 34)
	s5_0, _ := lastSMA(med[:len(med)-1], 5)
	s34_0, _ := lastSMA(med[:len(med)-1], 34)
	return s5_1 - s34_1, s5_0 - s34_0, true
}
