package main

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"sort"
	"strings"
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
	Scope string `json:"scope,omitempty"`
	InputFirst int64 `json:"inputFirst,omitempty"`
	InputCount int `json:"inputCount,omitempty"`
	InputHash uint64 `json:"inputHash,omitempty"`
	InputPriceHash uint64 `json:"inputPriceHash,omitempty"`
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
	Audit *chanPublicationAudit `json:",omitempty"`
	Events []chanForecastEvent `json:",omitempty"`
}

func chanForecastSnapshotKey(symbol, interval string, old, rth bool, side string,scopes ...string) string {
	return chanPlanStoreKey(symbol, interval, old, rth,scopes...) + "|" + side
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
	s.Audit = &chanPublicationAudit{Protocol:chanJournalProtocol, Count:len(bars), First:bars[0].T, Last:bars[len(bars)-1].T, Hash:chanBarsHash(bars)}
	return s, s.valid()
}

func (s *chanForecastSnapshot) setCheckpoint(bars []market.Bar) {
	last := bars[len(bars)-1]
	s.Through, s.Last = last.T, savedBarFrom(last)
	s.InputFirst,s.InputCount,s.InputHash=bars[0].T,len(bars),chanBarsHash(bars)
	s.InputPriceHash=chanForecastPriceHash(bars)
	start := max(0, len(bars)-chanPlanTailBars)
	s.Tail = make([]savedChanBar, 0, len(bars)-start)
	for _, b := range bars[start:] {
		s.Tail = append(s.Tail, savedBarFrom(b))
	}
}

func (s *chanForecastSnapshot) end(reason string, bar market.Bar, status string) {
	s.Status, s.Reason, s.Ended = status, reason, bar.T
	s.recordForecastEvent("ended",reason,bar)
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
			if target1 && !s.FirstTarget {
				s.FirstTarget=true
				s.recordForecastEvent("target1","",b)
			}
		}
	} else {
		inside := b.C >= side.ZoneLow && b.C <= side.ZoneHigh
		retest := side.TriggerRule == "touch-then-close-above" || side.TriggerRule == "touch-then-close-below"
		condition := long && s.PreviousClose < side.TriggerPrice && b.C >= side.TriggerPrice ||
			!long && s.PreviousClose > side.TriggerPrice && b.C <= side.TriggerPrice
		if retest {
			// Match the reference journal: the touch and confirming close
			// belong to this candle. Keep Touched for legacy saved metadata.
			touch := long && b.L <= side.ZoneHigh || !long && b.H >= side.ZoneLow
			s.Touched = s.Touched || touch
			condition = touch && (long && b.C >= side.TriggerPrice || !long && b.C <= side.TriggerPrice)
		}
		switch {
		case condition && stop:
			s.end("entry-stop-same-bar", b, "invalidated")
		case condition && target1:
			s.end("entry-target-same-bar", b, "invalidated")
		case stop:
			s.end("stop-before-entry", b, "invalidated")
		case condition && !inside:
			s.end("entry-missed", b, "invalidated")
		case target1:
			s.end("target-before-entry", b, "invalidated")
		case condition && inside:
			s.Status = "triggered"
			s.recordForecastEvent("condition-met","",b)
		case s.Evaluated+1 >= chanForecastWaitingBars:
			// Reuse the established persisted terminal status.
			s.end("expired", b, "invalidated")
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
	priceOnly:=strings.HasPrefix(s.Scope,"hub-")&&s.InputPriceHash!=0&&chanForecastPriceCheckpointMatches(bars,*s)
	if s.Scope!="" && !priceOnly && !chanCheckpointMatches(bars,s.InputFirst,s.Through,s.InputCount,s.InputHash){
		reason:="history-changed"
		if bars[0].T>s.InputFirst || s.InputCount==0{reason="history-unavailable"}
		s.end(reason,bars[len(bars)-1],"invalidated")
		return true
	}
	for i, j := at, len(s.Tail)-1; i >= 0 && j >= 0; i, j = i-1, j-1 {
		current:=savedBarFrom(bars[i])
		if priceOnly {
			// Volume and session labels can be repaired without changing
			// the observed OHLC or frozen geometry. The original audit
			// and event rows remain immutable.
			current.V,current.S=s.Tail[j].V,s.Tail[j].S
		}
		if current != s.Tail[j] {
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

const chanForecastWaitingBars = 12
const chanForecastSnapshotVersion = 1

type chanForecastSnapshotFile struct {
	Version int                               `json:"version"`
	Entries map[string]chanForecastSnapshot   `json:"entries"`
	History map[string][]chanForecastSnapshot `json:"history,omitempty"`
	DirectionBooks map[string]chanDirectionBook `json:"directionBooks,omitempty"`
}

// Access is restricted to the application/UI thread.
type chanForecastSnapshotStore struct {
	path    string
	loaded  bool
	entries map[string]chanForecastSnapshot
	history map[string][]chanForecastSnapshot
	directionBooks map[string]chanDirectionBook
	loadErr error
}

func (s *chanForecastSnapshotStore) load(path string) {
	if s.loaded && s.path == path {
		return
	}
	s.loaded, s.path, s.entries, s.loadErr = true, path, map[string]chanForecastSnapshot{}, nil
	s.history = map[string][]chanForecastSnapshot{}
	s.directionBooks = map[string]chanDirectionBook{}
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
		if !snap.valid() || k != chanForecastSnapshotKey(snap.Symbol, snap.Interval, snap.Old, snap.RTH, snap.Side,snap.Scope) {
			s.entries = map[string]chanForecastSnapshot{}
			s.loadErr = fmt.Errorf("invalid forecast snapshot entry")
			return
		}
		s.entries[k] = snap
	}
	for key, records := range file.History {
		for _, snap := range records {
			if !snap.valid() || !snap.terminal() || key != chanForecastSnapshotKey(snap.Symbol, snap.Interval, snap.Old, snap.RTH, snap.Side,snap.Scope) {
				s.entries = map[string]chanForecastSnapshot{}
				s.history = map[string][]chanForecastSnapshot{}
				s.loadErr = fmt.Errorf("invalid forecast snapshot history")
				return
			}
		}
		s.history[key] = records
	}
	for key,book:=range file.DirectionBooks {
		if !book.valid(key) {
			s.loadErr = fmt.Errorf("invalid forecast direction book")
			return
		}
		s.directionBooks[key]=book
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
	// Stage the whole transaction. A failed write must not advance the
	// in-memory checkpoint or append history that was never persisted.
	next := *s
	next.entries = maps.Clone(s.entries)
	next.history = maps.Clone(s.history)
	if next.entries == nil { next.entries = make(map[string]chanForecastSnapshot) }
	if next.history == nil { next.history = make(map[string][]chanForecastSnapshot) }
	if previous != nil {
		if !previous.valid() || !previous.terminal() {
			return fmt.Errorf("invalid previous forecast snapshot")
		}
		next.history[key] = appendChanForecastHistory(slices.Clone(s.history[key]), *previous)
	}
	next.entries[key] = snap
	next.prune()
	if err := next.save(); err != nil { return err }
	*s = next
	return nil
}

func (s *chanForecastSnapshotStore) save() error {
	if s.loadErr != nil { return s.loadErr }
	if s.path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	data, err := json.Marshal(chanForecastSnapshotFile{Version: chanForecastSnapshotVersion, Entries: s.entries, History: s.history, DirectionBooks:s.directionBooks})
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
		return "入场前触及失效价"
	case "expired":
		return "12根已收盘K线未触发，预判到期"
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
	s.forecastJournal = nil
	s.directionBooks = nil
	scope,_,_:=a.chanMarketIdentity()
	identity := fmt.Sprintf("%d|%s|%s|%t|%t|%t|%s|%d", a.gen, a.symbol, a.interval, old, a.chanRTH(), a.replay.active,scope,a.analysisReplayGen)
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
	// Model direction alone issues a record; advance both existing sides
	// regardless of the user's presentation selection.
	fresh := a.chanDataFresh()
	last := bars[len(bars)-1]
	for _, side := range []string{"long", "short"} {
		key := chanForecastSnapshotKey(a.symbol, a.interval, old, a.chanRTH(), side, scope)
		snap, exists := entries[key]
		exists = exists && snap.valid()
		changed := false
		if exists && fresh && last.T>=snap.Through && snap.resume(bars) {
			changed = true
		}
		var previous *chanForecastSnapshot
		renew := !exists || snap.terminal() && last.T > snap.Forecast.LastClosedTime && last.T>=snap.Through
		// A correction/gap ends the old record; never move its frozen levels.
		// Wait for a later valid closed bar, not a confirmation button.
		if exists && (snap.Reason == "history-changed" || snap.Reason == "history-unavailable") {
			renew = renew && last.T > snap.Ended
		}
		if fresh && renew && draft.Direction == side && draft.LastClosedTime == last.T {
			created := chanForecastSnapshotNow() + a.clock
			if a.replay.active {
				created = chanForecastAvailableAt(a.symbol,analysisSessionTag(a,a.symbol),draft.Context.Source,chanForecastBar{Bar:last},a.interval)
			}
			if next, ok := newChanForecastSnapshot(draft, side, bars, old, a.chanRTH(), created, snap); ok {
				if exists {
					ended := snap
					previous = &ended
				}
				next.Scope = scope
				snap, exists, changed = next, true, true
			}
		}
		if !exists || !changed {
			continue
		}
		if a.replay.active {
			if previous != nil {
				history[key] = appendChanForecastHistory(history[key], *previous)
			}
			entries[key] = snap
		} else if err := a.forecastStore.replace(key, snap, previous); err != nil {
			s.forecastSaveErr = err.Error()
		} else {
			s.forecastSaveErr = ""
			// Successful transaction publishes replacement maps.
			entries, history = a.forecastStore.entries, a.forecastStore.history
		}
	}
	if !a.replay.active {
		a.syncChanDirection(s,bars,old,scope,fresh)
	}
	// Both sides are included regardless of the user's selected side.
	for _, side := range []string{"long","short"} {
		key:=chanForecastSnapshotKey(a.symbol,a.interval,old,a.chanRTH(),side,scope)
		s.forecastJournal=append(s.forecastJournal,history[key]...)
		if record,ok:=entries[key];ok&&record.valid(){s.forecastJournal=append(s.forecastJournal,record)}
	}
	// Selection is presentation only; follow the model by default.
	side := draft.Direction
	if a.chanForecastGen == a.gen && a.chanForecastPick != 0 {
		side = "long"
		if a.chanForecastPick < 0 {
			side = "short"
		}
	}
	if side != "long" && side != "short" {
		for _, candidate := range []string{"long", "short"} {
			key := chanForecastSnapshotKey(a.symbol, a.interval, old, a.chanRTH(), candidate, scope)
			if record, ok := entries[key]; ok && record.valid() {
				side = candidate
				break
			}
		}
	}
	s.forecastPreferred = side
	key := chanForecastSnapshotKey(a.symbol, a.interval, old, a.chanRTH(), side, scope)
	if record, ok := entries[key]; ok && record.valid() {
		s.forecastSnapshot, s.forecastSnapshotKey = record, key
		s.forecastHistory = history[key]
		s.forecast = record.Forecast
	}
}


// Separate a frozen plan's price-event checkpoint from the complete
// publication OHLCV/session fingerprint. A metadata repair is not a
// price event; a price correction or missing timestamp remains strict.
func chanForecastPriceHash(bars []market.Bar)uint64{
	h:=uint64(14695981039346656037)
	for _,b:=range bars{
		for _,v:=range []uint64{uint64(b.T),math.Float64bits(b.O),math.Float64bits(b.H),math.Float64bits(b.L),math.Float64bits(b.C)}{
			h=(h^v)*1099511628211
		}
	}
	return h
}

func chanForecastPriceCheckpointMatches(bars []market.Bar,s chanForecastSnapshot)bool{
	if s.InputCount<=0||s.InputFirst<=0||s.Through<s.InputFirst||s.InputPriceHash==0{return false}
	i:=sort.Search(len(bars),func(i int)bool{return bars[i].T>=s.InputFirst})
	j:=sort.Search(len(bars),func(i int)bool{return bars[i].T>=s.Through})
	return i<len(bars)&&j<len(bars)&&bars[i].T==s.InputFirst&&bars[j].T==s.Through&&j-i+1==s.InputCount&&chanForecastPriceHash(bars[i:j+1])==s.InputPriceHash
}
