package main

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"candle/market"
)

// minuteTransport is Binance with a bar a minute since first, its price how
// many minutes after that it opens.
type minuteTransport struct{ first time.Time }

func (m minuteTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	q := r.URL.Query()
	limit, _ := strconv.ParseInt(q.Get("limit"), 10, 64)
	end, _ := strconv.ParseInt(q.Get("endTime"), 10, 64)
	last := (end - m.first.UnixMilli()) / 60_000
	var rows []string
	for i := max(last-limit+1, 0); i <= last; i++ {
		t := m.first.UnixMilli() + i*60_000
		rows = append(rows, fmt.Sprintf(`[%d,"%d","%d","%d","%d","1",%d,"1",1,"1","1","0"]`, t, i, i, i, i, t+59_999))
	}
	return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader("[" + strings.Join(rows, ",") + "]"))}, nil
}

// 工具 › 下载历史 K 线 fetches the minutes between two dates page by page into
// history, a file a month beside those there, for HIST: to show offline; or
// exports them.
func TestHistoryDownload(t *testing.T) {
	a := testApp()
	dir := t.TempDir()
	a.file = filepath.Join(dir, "settings.json")
	a.set.Chart.Zone = "UTC"
	first := time.Date(2026, 10, 30, 12, 0, 0, 0, time.UTC) // where the source begins
	a.bin.HTTP = &http.Client{Transport: minuteTransport{first}}
	a.spawn = func(f func()) { f() }
	var name, file string
	a.saveCSV = func(n string, data []byte) (string, error) { name, file = n, string(data); return n, nil }

	// November has a minute before the source's and one it has too.
	kept := time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC)
	if err := a.history().Save("BTCUSDT", []market.Bar{{T: kept.Add(-time.Minute).UnixMilli(), O: 7, H: 7, L: 7, C: 7}, {T: kept.AddDate(0, 0, 9).UnixMilli(), O: 8, H: 8, L: 8, C: 8}}); err != nil {
		t.Fatal(err)
	}

	tt := newTester(a, true)
	click(t, tt, "工具")
	click(t, tt, "下载历史 K 线…")
	a.histDown.From, a.histDown.To = "2026-10-01", "2026-11-01"
	click(t, tt, "存为本地历史")
	total := int(time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC).Sub(first).Minutes())
	if d := a.histDown; d.Failed || d.Saved != "HIST:BTCUSDT" || !strings.Contains(d.Message, "数据源没有更早的 K 线了") || !strings.Contains(d.Message, fmt.Sprintf("共 %d 根，2026-10-30 12:00 至 2026-11-01 23:59", total)) {
		t.Fatalf("saved %q, failed %v: %s", d.Saved, d.Failed, d.Message)
	}
	for _, month := range []string{"2026-10.csv", "2026-11.csv"} {
		if _, err := os.Stat(filepath.Join(dir, "history", "BTCUSDT", month)); err != nil {
			t.Fatal(err)
		}
	}
	bars, err := a.history().Klines(t.Context(), "HIST:BTCUSDT", "1m", 0, 1_000_000)
	if err != nil || len(bars) != total+1 { // and the one kept that the source was not asked for
		t.Fatalf("%d bars offline, want %d: %v", len(bars), total+1, err)
	}
	if b := bars[total-1]; b.T != kept.Add(-time.Minute).UnixMilli() || b.C != float64(total-1) || bars[total].C != 8 {
		t.Fatalf("joined as %+v, %+v", b, bars[total])
	}

	a.histDown.Interval = "1h"
	a.histDown.From = "2026-10-31"
	a.publishUI()
	tt.Frame()
	click(t, tt, "导出 CSV…")
	if lines := strings.Split(strings.TrimSpace(file), "\n"); name != "BTCUSDT_1h_2026-10-31_2026-11-01.csv" || !strings.HasPrefix(lines[0], "time,timestamp_ms,open") || !strings.HasPrefix(lines[1], "2026-10-31T00:00:00Z,") {
		t.Fatalf("exported %q: %.200s", name, file)
	}
	if strings.Contains(a.histDown.Message, "没有更早") {
		t.Fatalf("a source reaching past the start is said to end: %s", a.histDown.Message)
	}

	a.histDown.Interval = "1m"
	a.publishUI()
	tt.Frame()
	click(t, tt, "存为本地历史")
	a.spawn = func(func()) {}
	click(t, tt, "打开离线历史")
	if a.symbol != "HIST:BTCUSDT" || a.interval != "1m" || a.histDown.Open {
		t.Fatalf("shows %s %s", a.symbol, a.interval)
	}
}
