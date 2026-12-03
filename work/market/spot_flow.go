package market

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"strconv"
)

type SpotFlow struct {
	Start      int64
	Minutes    int
	Buy, Total float64
}

// BreakoutFlow measures completed Binance spot minutes from the final crossing.
func (b Binance) BreakoutFlow(ctx context.Context, symbol string, start, end int64, boundary, close float64, up bool) (SpotFlow, error) {
	if symbol != "BTCUSDT" && symbol != "ETHUSDT" {
		return SpotFlow{}, fmt.Errorf("unsupported symbol")
	}
	if start <= 0 || end <= start || start%60000 != 0 || end%60000 != 0 || (end-start)/60000 > 1000 {
		return SpotFlow{}, fmt.Errorf("unsupported window")
	}
	q := url.Values{"symbol": {symbol}, "interval": {"1m"}, "startTime": {strconv.FormatInt(start, 10)}, "endTime": {strconv.FormatInt(end-1, 10)}, "limit": {strconv.FormatInt((end-start)/60000, 10)}}
	body, err := get(ctx, b.HTTP, binanceREST+"/api/v3/klines?"+q.Encode())
	if err != nil {
		return SpotFlow{}, err
	}
	var rows [][]json.RawMessage
	if err = json.Unmarshal(body, &rows); err != nil || int64(len(rows)) != (end-start)/60000 {
		return SpotFlow{}, fmt.Errorf("incomplete minute history")
	}
	type minute struct{ close, volume, buy float64 }
	values := make([]minute, len(rows))
	for i, row := range rows {
		if len(row) < 10 {
			return SpotFlow{}, fmt.Errorf("incomplete minute")
		}
		var ts, endTime int64
		if json.Unmarshal(row[0], &ts) != nil || json.Unmarshal(row[6], &endTime) != nil || ts != start+int64(i)*60000 || endTime != ts+59999 {
			return SpotFlow{}, fmt.Errorf("invalid minute time")
		}
		parse := func(field json.RawMessage) (float64, error) {
			var s string
			if err := json.Unmarshal(field, &s); err != nil {
				return 0, err
			}
			return strconv.ParseFloat(s, 64)
		}
		open, err := parse(row[1])
		if err != nil {
			return SpotFlow{}, err
		}
		high, err := parse(row[2])
		if err != nil {
			return SpotFlow{}, err
		}
		low, err := parse(row[3])
		if err != nil {
			return SpotFlow{}, err
		}
		v := &values[i]
		if v.close, err = parse(row[4]); err != nil {
			return SpotFlow{}, err
		}
		if v.volume, err = parse(row[5]); err != nil {
			return SpotFlow{}, err
		}
		if v.buy, err = parse(row[9]); err != nil {
			return SpotFlow{}, err
		}
		for _, value := range []float64{open, high, low, v.close, v.volume, v.buy} {
			if math.IsNaN(value) || math.IsInf(value, 0) {
				return SpotFlow{}, fmt.Errorf("invalid number")
			}
		}
		if open <= 0 || low <= 0 || high < max(open, v.close) || low > min(open, v.close) || v.close <= 0 || v.volume < 0 || v.buy < 0 || v.buy > v.volume {
			return SpotFlow{}, fmt.Errorf("invalid volume")
		}
	}
	beyond := func(v float64) bool {
		if up {
			return v > boundary
		}
		return v < boundary
	}
	if len(values) == 0 || values[len(values)-1].close != close || !beyond(close) {
		return SpotFlow{}, fmt.Errorf("parent close mismatch")
	}
	first := len(values) - 1
	for first > 0 && beyond(values[first-1].close) {
		first--
	}
	result := SpotFlow{Start: start + int64(first)*60000}
	for _, v := range values[first:min(len(values), first+5)] {
		result.Buy += v.buy
		result.Total += v.volume
		result.Minutes++
	}
	if result.Total <= 0 {
		return SpotFlow{}, fmt.Errorf("no trades")
	}
	return result, nil
}
