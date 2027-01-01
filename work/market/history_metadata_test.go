package market

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func historyMetadata(t *testing.T, dir, code, zone, open, close string) {
	t.Helper()
	data := fmt.Sprintf(`{"version":1,"timezone":%q,"session_open":%q,"session_close":%q,"currency":"INR","tick":0.05}`, zone, open, close)
	if err := os.WriteFile(filepath.Join(dir, code, "instrument.json"), []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestHistoryMetadataIndia(t *testing.T) {
	from := time.Date(2026, 12, 29, 9, 15, 0, 0, kolkata)
	dir, _ := historyDir(t, "NIFTY", from, from.Add(375*time.Minute), func(time.Time) bool { return true })
	h := History{dir}
	sym := "HIST:NIFTY"
	// Existing files and cache remain backward compatible with legacy sessions.
	old, err := h.Klines(t.Context(), sym, "1h", 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	if old[0].T == from.UnixMilli() {
		t.Fatal("fixture must reproduce legacy misalignment")
	}
	historyMetadata(t, dir, "NIFTY", "Asia/Kolkata", "09:15", "15:30")
	in, err := h.Instrument(sym)
	if err != nil {
		t.Fatal(err)
	}
	if in.Currency != "INR" || in.Tick != .05 || in.Minutes() != 375 || in.SessionStart(from.Add(4*time.Hour).UnixMilli()) != from.UnixMilli() {
		t.Fatalf("metadata %+v", in)
	}
	if close, ok := in.HistorySessionClose(from.UnixMilli()); !ok || close != from.Add(375*time.Minute).UnixMilli() {
		t.Fatalf("close %d %v", close, ok)
	}
	bars, err := h.Klines(t.Context(), sym, "1h", 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(bars) != 7 || bars[0].T != from.UnixMilli() || bars[0].V != 60 || bars[6].T != from.Add(6*time.Hour).UnixMilli() || bars[6].V != 15 {
		t.Fatalf("hourly session %+v", bars)
	}
	day, err := h.Klines(t.Context(), sym, "1d", 0, 1)
	if err != nil || len(day) != 1 || day[0].T != from.UnixMilli() || day[0].V != 375 {
		t.Fatalf("daily %+v %v", day, err)
	}
	// Session metadata is part of the cached aggregation identity, not the file
	// mtime only. These are the same CSV rows but a different session origin.
	historyMetadata(t, dir, "NIFTY", "Asia/Kolkata", "09:00", "15:30")
	changed, err := h.Klines(t.Context(), sym, "1h", 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	if changed[0].T != from.Add(-15*time.Minute).UnixMilli() || changed[0].V != 45 {
		t.Fatalf("stale cached buckets %+v", changed)
	}
	symbols, err := h.Symbols(t.Context(), sym)
	if err != nil || len(symbols) != 1 || symbols[0].Tick != .05 {
		t.Fatalf("symbols %+v %v", symbols, err)
	}
}

func TestHistoryMetadataDSTAndCalendar(t *testing.T) {
	// The configured afternoon session tests dates on both sides of US DST,
	// with local-day, weekly, monthly, and multi-day aggregation.
	from := time.Date(2026, 10, 30, 12, 0, 0, 0, newYork)
	to := time.Date(2026, 11, 4, 16, 0, 0, 0, newYork)
	dir, minutes := historyDir(t, "PM", from, to, func(v time.Time) bool {
		d := v.In(newYork)
		return d.Weekday() != time.Saturday && d.Weekday() != time.Sunday && d.Hour() >= 12 && d.Hour() < 16
	})
	historyMetadata(t, dir, "PM", "America/New_York", "12:00", "16:00")
	h := History{dir}
	sym := "HIST:PM"
	for _, iv := range []string{"1h", "1d", "1w", "1M", "2d"} {
		bars, err := h.Klines(t.Context(), sym, iv, 0, 100)
		if err != nil {
			t.Fatal(iv, err)
		}
		var volume float64
		for i, b := range bars {
			volume += b.V
			if i > 0 && b.T <= bars[i-1].T {
				t.Fatal("nonascending bars", iv)
			}
			d := time.UnixMilli(b.T).In(newYork)
			if d.Minute() != 0 || (iv != "1h" && d.Hour() != 12) {
				t.Fatalf("%s wrong local open %v", iv, d)
			}
		}
		if volume != float64(len(minutes)) {
			t.Fatalf("%s volume %g want %d", iv, volume, len(minutes))
		}
		if iv == "1M" && len(bars) != 2 {
			t.Fatalf("wrong month split %v", bars)
		}
		if iv == "1w" && len(bars) != 2 {
			t.Fatalf("wrong week split %v", bars)
		}
		if iv == "1h" {
			if len(bars) != 16 || bars[4].T != time.Date(2026, 11, 2, 12, 0, 0, 0, newYork).UnixMilli() {
				t.Fatalf("DST %v", bars)
			}
			page, err := h.Klines(t.Context(), sym, iv, bars[4].T, 2)
			if err != nil || len(page) != 2 || page[1] != bars[4] {
				t.Fatalf("pagination %v %v", page, err)
			}
		}
	}
}

func TestHistoryMetadataValidation(t *testing.T) {
	from := time.Date(2026, 12, 29, 9, 15, 0, 0, kolkata)
	dir, _ := historyDir(t, "NIFTY", from, from.Add(time.Hour), func(time.Time) bool { return true })
	h := History{dir}
	sym := "HIST:NIFTY"
	path := filepath.Join(dir, "NIFTY", "instrument.json")
	valid := `{"version":1,"timezone":"Asia/Kolkata","session_open":"09:15","session_close":"15:30","currency":"INR","tick":0.05}`
	for _, data := range []string{"{", valid + "{}", strings.Replace(valid, "Kolkata", "Bogus", 1), strings.Replace(valid, "09:15", "19:15", 1), strings.Replace(valid, "0.05", "0", 1), strings.Replace(valid, "version", "typo", 1), strings.Replace(valid, "INR", "inr", 1)} {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := h.Klines(t.Context(), sym, "1h", 0, 10); err == nil {
			t.Errorf("invalid metadata accepted: %s", data)
		}
	}
	historyMetadata(t, dir, "NIFTY", "Asia/Kolkata", "09:30", "15:30")
	if _, err := h.Klines(t.Context(), sym, "1h", 0, 10); err == nil || !strings.Contains(err.Error(), "outside configured session") {
		t.Fatalf("out of session: %v", err)
	}
}

func TestHistoryMetadataSave(t *testing.T) {
	from := time.Date(2026, 12, 29, 9, 15, 0, 0, kolkata)
	dir, _ := historyDir(t, "NIFTY", from, from.Add(time.Minute), func(time.Time) bool { return true })
	h := History{dir}
	historyMetadata(t, dir, "NIFTY", "Asia/Kolkata", "09:15", "15:30")
	b := Bar{T: from.Add(time.Minute).UnixMilli(), O: 100, H: 101, L: 99, C: 100, V: 5}
	if err := h.Save("NIFTY", []Bar{b}); err != nil {
		t.Fatal(err)
	}
	got, err := h.Klines(t.Context(), "HIST:NIFTY", "1m", 0, 10)
	if err != nil || len(got) != 2 || got[1] != b {
		t.Fatalf("saved bars=%+v err=%v", got, err)
	}
	b.T = from.Add(375 * time.Minute).UnixMilli()
	if err := h.Save("NIFTY", []Bar{b}); err == nil {
		t.Fatal("accepted an out-of-session minute")
	}
	after, err := h.Klines(t.Context(), "HIST:NIFTY", "1m", 0, 10)
	if err != nil || len(after) != 2 || after[1] != got[1] {
		t.Fatalf("rejected save changed history: %+v err=%v", after, err)
	}
}
