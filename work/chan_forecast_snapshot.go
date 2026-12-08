package main

import (
	"cmp"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	"candle/market"
)

// A forecast snapshot is independent of the separate historical trade plan.
// Only completed bars after its creation can advance its state.
type chanForecastSnapshot struct {
	Symbol, Interval string
	Side             string
	Old, RTH         bool
	Forecast         chanForecast
	Status           string // waiting, triggered, invalidated, target
	Reason           string
	Created          int64 // wall clock time, Unix milliseconds
	Ended            int64 // opening time of the closed bar ending the setup
	Through          int64
	PreviousClose    float64
	Touched          bool
	FirstTarget      bool
	Evaluated        int
	PreviousReason   string
	PreviousEnded    int64
	Last             savedChanBar
	Tail             []savedChanBar
}

func chanForecastSnapshotKey(symbol, interval string, old, rth bool, side string) string {
	return chanPlanStoreKey(symbol, interval, old, rth) + "|" + side
}

func (s chanForecastSnapshot) selectedSide() chanForecastSide {
	if s.Side == "short" {
		return s.Forecast.Short
	}
	return s.Forecast.Long
}

func (s chanForecastSnapshot) terminal() bool {
	return s.Status == "invalidated" || s.Status == "target"
}

func (s chanForecastSnapshot) valid() bool {
	if s.Symbol == "" || s.Interval == "" || (s.Side != "long" && s.Side != "short") ||
		s.Forecast.Context.Symbol != s.Symbol || s.Forecast.Context.Interval != s.Interval ||
		s.Forecast.Status != "ready" || s.Forecast.Direction == "neutral" ||
		s.Created <= 0 || s.Through <= 0 || s.Last.T != s.Through ||
		!chanBarValidOHLCV(s.Last.toMarketBar()) || !chanPositive(s.PreviousClose) ||
		len(s.Tail) == 0 || len(s.Tail) > chanPlanTailBars || s.Tail[len(s.Tail)-1] != s.Last {
		return false
	}
	switch s.Status {
	case "waiting", "triggered", "invalidated", "target":
	default:
		return false
	}
	if s.terminal() != (s.Reason != "" && s.Ended > 0) {
		return false
	}
	if s.selectedSide().Side != s.Side || s.selectedSide().Status != "ready" || !validChanForecastGeometry(s.selectedSide()) {
		return false
	}
	switch s.selectedSide().TriggerRule {
	case "close-above", "touch-then-close-above":
		if s.Side != "long" {
			return false
		}
	case "close-below", "touch-then-close-below":
		if s.Side != "short" {
			return false
		}
	default:
		return false
	}
	for i, b := range s.Tail {
		if !chanBarValidOHLCV(b.toMarketBar()) || i > 0 && b.T <= s.Tail[i-1].T {
			return false
		}
	}
	return true
}

func newChanForecastSnapshot(f chanForecast, side string, bars []market.Bar, old, rth bool, now int64, previous chanForecastSnapshot) (chanForecastSnapshot, bool) {
	if len(bars) == 0 || f.Status != "ready" || f.Direction == "neutral" || now <= 0 {
		return chanForecastSnapshot{}, false
	}
	s := chanForecastSnapshot{
		Symbol: f.Context.Symbol, Interval: f.Context.Interval, Side: side, Old: old, RTH: rth,
		Forecast: f, Status: "waiting", Created: now, PreviousClose: bars[len(bars)-1].C,
		PreviousReason: previous.Reason, PreviousEnded: previous.Ended,
	}
	s.setCheckpoint(bars)
	return s, s.valid()
}

func (s *chanForecastSnapshot) setCheckpoint(bars []market.Bar) {
	last := bars[len(bars)-1]
	s.Through, s.Last = last.T, savedBarFrom(last)
	start := max(0, len(bars)-chanPlanTailBars)
	s.Tail = make([]savedChanBar, 0, len(bars)-start)
	for _, b := range bars[start:] {
		s.Tail = append(s.Tail, savedBarFrom(b))
	}
}

func (s *chanForecastSnapshot) end(reason string, bar market.Bar, status string) {
	s.Status, s.Reason, s.Ended = status, reason, bar.T
}

func (s *chanForecastSnapshot) advance(b market.Bar) {
	if s.terminal() || b.T <= s.Through {
		return
	}
	// The bar may contain price extremes from before publication. Retain its
	// closing price as the baseline, but do not interpret its high or low.
	if b.T < s.Created {
		s.Through, s.PreviousClose = b.T, b.C
		return
	}
	side := s.selectedSide()
	long := s.Side == "long"
	stop := long && b.L <= side.InvalidationPrice || !long && b.H >= side.InvalidationPrice
	target1 := long && b.H >= side.Targets[0].Price || !long && b.L <= side.Targets[0].Price
	target2 := long && b.H >= side.Targets[1].Price || !long && b.L <= side.Targets[1].Price
	if s.Status == "triggered" {
		switch {
		case stop && target1:
			s.end("stop-target-same-bar", b, "invalidated")
		case stop:
			s.end("stop", b, "invalidated")
		case target2:
			s.end("target", b, "target")
		default:
			s.FirstTarget = s.FirstTarget || target1
		}
	} else {
		touch := b.L <= side.ZoneHigh && b.H >= side.ZoneLow
		inside := b.C >= side.ZoneLow && b.C <= side.ZoneHigh
		retest := side.TriggerRule == "touch-then-close-above" || side.TriggerRule == "touch-then-close-below"
		if retest && touch {
			s.Touched = true
		}
		trigger := false
		if retest {
			trigger = s.Touched && inside && (long && b.C >= side.TriggerPrice || !long && b.C <= side.TriggerPrice)
		} else {
			cross := long && s.PreviousClose < side.TriggerPrice && b.C >= side.TriggerPrice ||
				!long && s.PreviousClose > side.TriggerPrice && b.C <= side.TriggerPrice
			trigger = cross && inside
			if cross && !inside {
				s.end("entry-missed", b, "invalidated")
			}
		}
		switch {
		case s.terminal():
		case trigger && stop:
			s.end("entry-stop-same-bar", b, "invalidated")
		case trigger && target1:
			s.end("entry-target-same-bar", b, "invalidated")
		case trigger:
			s.Status = "triggered"
			s.FirstTarget = target1
		case retest && s.Touched && stop:
			s.end("stop-before-entry", b, "invalidated")
		case target1:
			s.end("target-before-entry", b, "invalidated")
		}
	}
	s.Evaluated++
	s.Through, s.PreviousClose = b.T, b.C
}

// A checkpoint and every overlapping stored bar must match. A gap or a
// correction is reported explicitly; it must never silently move an order.
func (s *chanForecastSnapshot) resume(bars []market.Bar) (changed bool) {
	if len(bars) == 0 || s.terminal() {
		return false
	}
	at := slices.IndexFunc(bars, func(b market.Bar) bool { return b.T == s.Through })
	if at < 0 {
		s.end("history-unavailable", bars[len(bars)-1], "invalidated")
		return true
	}
	for i, j := at, len(s.Tail)-1; i >= 0 && j >= 0; i, j = i-1, j-1 {
		if savedBarFrom(bars[i]) != s.Tail[j] {
			s.end("history-changed", bars[len(bars)-1], "invalidated")
			return true
		}
	}
	for i := at + 1; i < len(bars); i++ {
		if !chanBarValidOHLCV(bars[i]) || bars[i].T <= bars[i-1].T {
			s.end("history-unavailable", bars[i-1], "invalidated")
			return true
		}
		s.advance(bars[i])
		if s.terminal() {
			s.setCheckpoint(bars[:i+1])
			return true
		}
	}
	if at < len(bars)-1 {
		s.setCheckpoint(bars)
		return true
	}
	return false
}

const chanForecastSnapshotVersion = 1

type chanForecastSnapshotFile struct {
	Version int                               `json:"version"`
	Entries map[string]chanForecastSnapshot   `json:"entries"`
	History map[string][]chanForecastSnapshot `json:"history,omitempty"`
}

// Access is restricted to the application/UI thread.
type chanForecastSnapshotStore struct {
	path    string
	loaded  bool
	entries map[string]chanForecastSnapshot
	history map[string][]chanForecastSnapshot
	loadErr error
}

func (s *chanForecastSnapshotStore) load(path string) {
	if s.loaded && s.path == path {
		return
	}
	s.loaded, s.path, s.entries, s.loadErr = true, path, map[string]chanForecastSnapshot{}, nil
	s.history = map[string][]chanForecastSnapshot{}
	if path == "" {
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if !os.IsNotExist(err) {
			s.loadErr = err
		}
		return
	}
	var file chanForecastSnapshotFile
	if err := json.Unmarshal(data, &file); err != nil {
		s.loadErr = fmt.Errorf("invalid forecast snapshot file: %w", err)
		return
	}
	if file.Version != chanForecastSnapshotVersion {
		s.loadErr = fmt.Errorf("unsupported forecast snapshot version: %d", file.Version)
		return
	}
	for k, snap := range file.Entries {
		if !snap.valid() || k != chanForecastSnapshotKey(snap.Symbol, snap.Interval, snap.Old, snap.RTH, snap.Side) {
			s.entries = map[string]chanForecastSnapshot{}
			s.loadErr = fmt.Errorf("invalid forecast snapshot entry")
			return
		}
		s.entries[k] = snap
	}
	for key, records := range file.History {
		for _, snap := range records {
			if !snap.valid() || !snap.terminal() || key != chanForecastSnapshotKey(snap.Symbol, snap.Interval, snap.Old, snap.RTH, snap.Side) {
				s.entries = map[string]chanForecastSnapshot{}
				s.history = map[string][]chanForecastSnapshot{}
				s.loadErr = fmt.Errorf("invalid forecast snapshot history")
				return
			}
		}
		s.history[key] = records
	}
	s.prune()
}

func (s *chanForecastSnapshotStore) prune() {
	if len(s.entries) <= chanPlanMaxEntries {
		return
	}
	keys := make([]string, 0, len(s.entries))
	for k := range s.entries {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(a, b string) int {
		return cmp.Or(cmp.Compare(s.entries[a].Created, s.entries[b].Created), cmp.Compare(a, b))
	})
	for _, k := range keys[:len(keys)-chanPlanMaxEntries] {
		delete(s.entries, k)
		delete(s.history, k)
	}
}

func (s *chanForecastSnapshotStore) put(key string, snap chanForecastSnapshot) error {
	return s.replace(key, snap, nil)
}

const chanForecastHistoryLimit = 20

func appendChanForecastHistory(history []chanForecastSnapshot, snap chanForecastSnapshot) []chanForecastSnapshot {
	history = append(history, snap)
	if len(history) > chanForecastHistoryLimit {
		history = slices.Clone(history[len(history)-chanForecastHistoryLimit:])
	}
	return history
}

func (s *chanForecastSnapshotStore) replace(key string, snap chanForecastSnapshot, previous *chanForecastSnapshot) error {
	if !snap.valid() {
		return fmt.Errorf("invalid forecast snapshot")
	}
	if s.loadErr != nil {
		return s.loadErr
	}
	if previous != nil {
		if !previous.valid() || !previous.terminal() {
			return fmt.Errorf("invalid previous forecast snapshot")
		}
		s.history[key] = appendChanForecastHistory(s.history[key], *previous)
	}
	s.entries[key] = snap
	s.prune()
	return s.save()
}

func (s *chanForecastSnapshotStore) archive(key string, snap chanForecastSnapshot) error {
	if !snap.valid() || !snap.terminal() {
		return fmt.Errorf("invalid forecast snapshot")
	}
	if s.loadErr != nil {
		return s.loadErr
	}
	s.history[key] = appendChanForecastHistory(s.history[key], snap)
	delete(s.entries, key)
	return s.save()
}

func (s *chanForecastSnapshotStore) save() error {
	if s.path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	data, err := json.Marshal(chanForecastSnapshotFile{Version: chanForecastSnapshotVersion, Entries: s.entries, History: s.history})
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.path), ".chan-forecast-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err = tmp.Chmod(0o600); err == nil {
		_, err = tmp.Write(data)
	}
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), s.path)
}

func (a *application) chanForecastSnapshotPath() string {
	if a.file == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(a.file), "chan_forecast_snapshots.json")
}

func chanForecastSnapshotReason(reason string) string {
	switch reason {
	case "stop":
		return "触及止损"
	case "target":
		return "第二止盈已到"
	case "entry-missed":
		return "收盘价已越过入场区间"
	case "entry-stop-same-bar":
		return "同一根K线触发入场与止损，顺序不明"
	case "entry-target-same-bar":
		return "同一根K线触发入场与止盈，顺序不明"
	case "stop-target-same-bar":
		return "同一根K线触及止损与止盈，顺序不明"
	case "stop-before-entry":
		return "入场前回踩触及失效价"
	case "target-before-entry":
		return "入场前已触及第一止盈"
	case "history-changed":
		return "历史K线发生修正"
	case "history-unavailable":
		return "历史K线断档，无法继续跟踪"
	}
	return ""
}

func chanForecastSnapshotStatus(status string) string {
	switch status {
	case "waiting":
		return "等待触发"
	case "triggered":
		return "已触发"
	case "invalidated":
		return "已失效"
	case "target":
		return "目标已到"
	}
	return ""
}

func chanForecastSnapshotNow() int64 { return time.Now().UnixMilli() }

// syncChanForecastSnapshot projects a saved setup onto the chart and detail
// card. Replay has a separate, ephemeral book and resets it when rewound.
func (a *application) syncChanForecastSnapshot(s *series, bars []market.Bar, old bool) {
	draft := s.forecastDraft
	s.forecast = draft
	s.forecastSnapshot = chanForecastSnapshot{}
	s.forecastSnapshotKey = ""
	s.forecastHistory = nil
	if a.v3SnapshotChart() { return }
	identity := fmt.Sprintf("%d|%s|%s|%t|%t|%t", a.gen, a.symbol, a.interval, old, a.chanRTH(), a.replay.active)
	if identity != s.forecastSnapshotIdentity {
		s.forecastSnapshotIdentity = identity
		s.forecastPreferred = ""
		s.forecastReplay = nil
		s.forecastReplayHistory = nil
		s.forecastReplayThrough = 0
	}
	if len(bars) == 0 {
		return
	}
	if a.replay.active && bars[len(bars)-1].T < s.forecastReplayThrough {
		s.forecastReplay = nil
		s.forecastReplayHistory = nil
		s.forecastPreferred = ""
	}
	var entries map[string]chanForecastSnapshot
	var history map[string][]chanForecastSnapshot
	if a.replay.active {
		if s.forecastReplay == nil {
			s.forecastReplay = map[string]chanForecastSnapshot{}
			s.forecastReplayHistory = map[string][]chanForecastSnapshot{}
		}
		entries = s.forecastReplay
		history = s.forecastReplayHistory
		s.forecastReplayThrough = bars[len(bars)-1].T
	} else {
		a.forecastStore.load(a.chanForecastSnapshotPath())
		if a.forecastStore.loadErr != nil {
			s.forecastSaveErr = a.forecastStore.loadErr.Error()
			s.forecast.Status = "insufficient"
			return
		}
		entries = a.forecastStore.entries
		history = a.forecastStore.history
	}
	if a.chanForecastGen == a.gen && a.chanForecastPick != 0 {
		if a.chanForecastPick < 0 {
			s.forecastPreferred = "short"
		} else {
			s.forecastPreferred = "long"
		}
	}
	if s.forecastPreferred == "" {
		for _, side := range []string{"long", "short"} {
			key := chanForecastSnapshotKey(a.symbol, a.interval, old, a.chanRTH(), side)
			if snap, ok := entries[key]; ok && snap.valid() {
				s.forecastPreferred = side
				if side == draft.Direction {
					break
				}
			} else if len(history[key]) > 0 && s.forecastPreferred == "" {
				s.forecastPreferred = side
				if side == draft.Direction {
					break
				}
			}
		}
		if s.forecastPreferred == "" && (draft.Direction == "long" || draft.Direction == "short") {
			s.forecastPreferred = draft.Direction
		}
	}
	if s.forecastPreferred == "" {
		return
	}
	if a.chanForecastGen != a.gen || a.chanForecastPick == 0 {
		a.chanForecastPick = 1
		if s.forecastPreferred == "short" {
			a.chanForecastPick = -1
		}
		a.chanForecastGen = a.gen
	}
	key := chanForecastSnapshotKey(a.symbol, a.interval, old, a.chanRTH(), s.forecastPreferred)
	snap, exists := entries[key]
	if exists && !snap.valid() {
		exists = false
	}
	changed := false
	if exists && snap.resume(bars) {
		changed = true
	}
	var archivedPrevious *chanForecastSnapshot
	autoRenew := exists && snap.terminal()
	currentDraft := draft.LastClosedTime == bars[len(bars)-1].T
	if (!exists || autoRenew) && a.chanDataFresh() && currentDraft {
		snapshotPrevious := snap
		if !exists && len(history[key]) > 0 {
			snapshotPrevious = history[key][len(history[key])-1]
		}
		created := chanForecastSnapshotNow() + a.clock
		if a.replay.active {
			if iv, ok := intervalOf(a.interval); ok {
				created = barClose(bars[len(bars)-1].T, iv)
			} else {
				created = bars[len(bars)-1].T + 1
			}
		}
		if next, ok := newChanForecastSnapshot(draft, s.forecastPreferred, bars, old, a.chanRTH(), created, snapshotPrevious); ok {
			if exists {
				ended := snap
				archivedPrevious = &ended
			}
			snap, exists, changed = next, true, true
		}
	}
	if exists && snap.terminal() {
		if a.replay.active {
			history[key] = appendChanForecastHistory(history[key], snap)
			delete(entries, key)
		} else if err := a.forecastStore.archive(key, snap); err != nil {
			s.forecastSaveErr = err.Error()
		} else {
			s.forecastSaveErr = ""
		}
		exists = false
		changed = false
	}
	if !exists {
		if s.forecast.Status == "ready" && s.forecast.Direction != "neutral" {
			s.forecast.Status = "insufficient"
		}
		s.forecastHistory = history[key]
		return
	}
	if changed {
		if a.replay.active {
			if archivedPrevious != nil {
				history[key] = appendChanForecastHistory(history[key], *archivedPrevious)
			}
			entries[key] = snap
		} else if err := a.forecastStore.replace(key, snap, archivedPrevious); err != nil {
			s.forecastSaveErr = err.Error()
		} else {
			s.forecastSaveErr = ""
		}
	}
	s.forecastSnapshot, s.forecastSnapshotKey = snap, key
	s.forecastHistory = history[key]
	s.forecast = snap.Forecast
}
