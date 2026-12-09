package main

import (
	"cmp"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"candle/market"
)

const (
	chanPlanStoreVersion = 1
	chanPlanTailBars     = 64
	chanPlanMaxEntries   = 128
)

type savedChanBar struct {
	T int64   `json:"t"`
	O float64 `json:"o"`
	H float64 `json:"h"`
	L float64 `json:"l"`
	C float64 `json:"c"`
	V float64 `json:"v"`
	S string  `json:"s,omitempty"`
}

func savedBarFrom(b market.Bar) savedChanBar {
	return savedChanBar{T: b.T, O: b.O, H: b.H, L: b.L, C: b.C, V: b.V, S: b.Session}
}

func (b savedChanBar) toMarketBar() market.Bar {
	return market.Bar{T: b.T, O: b.O, H: b.H, L: b.L, C: b.C, V: b.V, Session: b.S}
}

func (b savedChanBar) valid() bool {
	return b.T > 0 &&
		finiteFloats(b.O, b.H, b.L, b.C, b.V) &&
		b.O > 0 && b.H > 0 && b.L > 0 && b.C > 0 && b.V >= 0
}

type savedChanPlan struct {
	Long          bool    `json:"long"`
	EntryLow      float64 `json:"entryLow"`
	EntryHigh     float64 `json:"entryHigh"`
	Trigger       float64 `json:"trigger"`
	Stop          float64 `json:"stop"`
	Target1       float64 `json:"target1"`
	Target2       float64 `json:"target2"`
	ATR           float64 `json:"atr"`
	Generated     int64   `json:"generated"`
	Through       int64   `json:"through"`
	AnchorTime    int64   `json:"anchorTime"`
	PreviousClose float64 `json:"previousClose"`
	Evaluated     int     `json:"evaluated"`
	Status        string  `json:"status"`
}

func savedPlanFrom(p chanPlan) savedChanPlan {
	return savedChanPlan{
		Long:          p.long,
		EntryLow:      p.entryLow,
		EntryHigh:     p.entryHigh,
		Trigger:       p.trigger,
		Stop:          p.stop,
		Target1:       p.target1,
		Target2:       p.target2,
		ATR:           p.atr,
		Generated:     p.generated,
		Through:       p.through,
		AnchorTime:    p.anchorTime,
		PreviousClose: p.previousClose,
		Evaluated:     p.evaluated,
		Status:        p.status,
	}
}

func (p savedChanPlan) toChanPlan() chanPlan {
	return chanPlan{
		long:           p.Long,
		entryLow:       p.EntryLow,
		entryHigh:      p.EntryHigh,
		trigger:        p.Trigger,
		stop:           p.Stop,
		target1:        p.Target1,
		target2:        p.Target2,
		atr:            p.ATR,
		generated:      p.Generated,
		through:        p.Through,
		generatedIndex: -1,
		anchorIndex:    -1,
		anchorTime:     p.AnchorTime,
		previousClose:  p.PreviousClose,
		evaluated:      p.Evaluated,
		status:         p.Status,
	}
}

func (p savedChanPlan) valid(lastTime int64, wantLong bool) bool {
	if p.Long != wantLong {
		return false
	}
	switch p.Status {
	case "waiting", "triggered", "invalidated", "target":
	default:
		return false
	}
	if p.Through != lastTime || p.Generated <= 0 || p.Generated > lastTime || p.AnchorTime <= 0 || p.AnchorTime > lastTime || p.Evaluated < 0 {
		return false
	}
	if !finiteFloats(p.EntryLow, p.EntryHigh, p.Trigger, p.Stop, p.Target1, p.Target2, p.ATR, p.PreviousClose) {
		return false
	}
	if p.EntryLow <= 0 || p.EntryHigh < p.EntryLow || p.Trigger <= 0 || p.Stop <= 0 || p.Target1 <= 0 || p.Target2 <= 0 || p.ATR < 0 || p.PreviousClose <= 0 {
		return false
	}
	if wantLong {
		return p.Stop < p.EntryLow && p.Target1 > p.EntryHigh && p.Target2 >= p.Target1
	}
	return p.Stop > p.EntryHigh && p.Target1 < p.EntryLow && p.Target2 <= p.Target1
}

type savedChanPlanEntry struct {
	Symbol    string           `json:"symbol"`
	Interval  string           `json:"interval"`
	Old       bool             `json:"old,omitempty"`
	RTH       bool             `json:"rth,omitempty"`
	Scope string `json:"scope,omitempty"`
	InputFirst int64 `json:"inputFirst,omitempty"`
	InputCount int `json:"inputCount,omitempty"`
	InputHash uint64 `json:"inputHash,omitempty"`
	UpdatedAt int64            `json:"updatedAt"`
	Last      savedChanBar     `json:"last"`
	Tail      []savedChanBar   `json:"tail"`
	Plans     [2]savedChanPlan `json:"plans"`
}

func (e savedChanPlanEntry) valid() bool {
	if e.Symbol == "" || e.Interval == "" || !e.Last.valid() {
		return false
	}
	if len(e.Tail) == 0 || len(e.Tail) > chanPlanTailBars || e.Tail[len(e.Tail)-1] != e.Last {
		return false
	}
	var prev int64
	for _, b := range e.Tail {
		if !b.valid() || b.T <= prev {
			return false
		}
		prev = b.T
	}
	return e.Plans[0].valid(e.Last.T, true) && e.Plans[1].valid(e.Last.T, false)
}

func (e savedChanPlanEntry) plans() [2]chanPlan {
	return [2]chanPlan{e.Plans[0].toChanPlan(), e.Plans[1].toChanPlan()}
}

func (e savedChanPlanEntry) tailBars() []market.Bar {
	bars := make([]market.Bar, len(e.Tail))
	for i, b := range e.Tail {
		bars[i] = b.toMarketBar()
	}
	return bars
}

func (e savedChanPlanEntry) sameState(other savedChanPlanEntry) bool {
	return e.Symbol == other.Symbol &&
		e.Interval == other.Interval &&
		e.Old == other.Old &&
		e.RTH == other.RTH &&
		e.Scope == other.Scope &&
		e.InputFirst==other.InputFirst && e.InputCount==other.InputCount && e.InputHash==other.InputHash &&
		e.Last == other.Last &&
		e.Plans == other.Plans &&
		slices.Equal(e.Tail, other.Tail)
}

type savedChanPlanFile struct {
	Version int                           `json:"version"`
	Entries map[string]savedChanPlanEntry `json:"entries"`
}

func chanPlanStoreKey(symbol, interval string, old, rth bool, scopes ...string) string {
	stroke := "new"
	if old {
		stroke = "old"
	}
	session := "eth"
	if rth {
		session = "rth"
	}
	key:=fmt.Sprintf("%s|%s|%s|%s", symbol, interval, stroke, session)
	if len(scopes)>0&&scopes[0]!=""{key+="|"+scopes[0]}
	return key
}

func finiteFloats(vals ...float64) bool {
	for _, v := range vals {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return false
		}
	}
	return true
}

func loadChanPlanEntries(path string) map[string]savedChanPlanEntry {
	entries := map[string]savedChanPlanEntry{}
	if path == "" {
		return entries
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return entries
	}
	var file savedChanPlanFile
	if json.Unmarshal(data, &file) != nil || file.Version != chanPlanStoreVersion {
		return entries
	}
	for k, entry := range file.Entries {
		if chanPlanStoreKey(entry.Symbol, entry.Interval, entry.Old, entry.RTH,entry.Scope) != k || !entry.valid() {
			continue
		}
		entries[k] = entry
	}
	pruneChanPlanEntries(entries, chanPlanMaxEntries)
	return entries
}

func pruneChanPlanEntries(entries map[string]savedChanPlanEntry, maxEntries int) {
	if maxEntries <= 0 || len(entries) <= maxEntries {
		return
	}
	keys := make([]string, 0, len(entries))
	for k := range entries {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(a, b string) int {
		if c := cmp.Compare(entries[a].UpdatedAt, entries[b].UpdatedAt); c != 0 {
			return c
		}
		return cmp.Compare(a, b)
	})
	for _, k := range keys[:len(keys)-maxEntries] {
		delete(entries, k)
	}
}

func saveChanPlanEntries(path string, entries map[string]savedChanPlanEntry) error {
	if path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.Marshal(savedChanPlanFile{Version: chanPlanStoreVersion, Entries: entries})
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	for wait := 10 * time.Millisecond; ; wait *= 2 {
		err := os.Rename(tmp, path)
		if err == nil {
			return nil
		}
		if wait > 80*time.Millisecond {
			_ = os.Remove(tmp)
			return err
		}
		time.Sleep(wait)
	}
}

// chanPlanStore persists frozen Chan trade plans beside settings.json.
type chanPlanStore struct {
	mu         sync.Mutex
	loadedPath string
	entries    map[string]savedChanPlanEntry
	now        func() int64
}

func (s *chanPlanStore) ensureLoadedLocked(path string) {
	if s.entries == nil {
		s.entries = map[string]savedChanPlanEntry{}
	}
	if path != "" && s.loadedPath != path {
		s.entries = loadChanPlanEntries(path)
		s.loadedPath = path
	}
}

func (s *chanPlanStore) get(path, symbol, interval string, old, rth bool, scopes ...string) (savedChanPlanEntry, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureLoadedLocked(path)
	entry, ok := s.entries[chanPlanStoreKey(symbol, interval, old, rth,scopes...)]
	if !ok || !entry.valid() {
		return savedChanPlanEntry{}, false
	}
	entry.Tail = slices.Clone(entry.Tail)
	return entry, true
}

func (s *chanPlanStore) put(path, symbol, interval string, old, rth bool, plans [2]chanPlan, bars []market.Bar, scopes ...string) error {
	if len(bars) == 0 {
		return nil
	}
	now := time.Now().UnixMilli()
	if s.now != nil {
		now = s.now()
	}
	tailStart := max(0, len(bars)-chanPlanTailBars)
	tail := make([]savedChanBar, 0, len(bars)-tailStart)
	for _, b := range bars[tailStart:] {
		tail = append(tail, savedBarFrom(b))
	}
	entry := savedChanPlanEntry{
		Symbol:    symbol,
		Interval:  interval,
		Old:       old,
		RTH:       rth,
		UpdatedAt: now,
		Last:      savedBarFrom(bars[len(bars)-1]),
		Tail:      tail,
		Plans:     [2]savedChanPlan{savedPlanFrom(plans[0]), savedPlanFrom(plans[1])},
	}
	if !entry.valid() {
		return nil
	}
	if len(scopes)>0{entry.Scope=scopes[0]}
	if entry.Scope!=""{entry.InputFirst,entry.InputCount,entry.InputHash=bars[0].T,len(bars),chanBarsHash(bars)}
	key := chanPlanStoreKey(symbol, interval, old, rth,entry.Scope)

	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureLoadedLocked(path)
	if existing, ok := s.entries[key]; ok {
		if existing.Last.T > entry.Last.T {
			return nil
		}
		if existing.sameState(entry) {
			return nil
		}
	}
	s.entries[key] = entry
	pruneChanPlanEntries(s.entries, chanPlanMaxEntries)
	if path == "" {
		return nil
	}
	return saveChanPlanEntries(path, s.entries)
}

func (a *application) chanPlansPath() string {
	if a.file == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(a.file), "chan_plans.json")
}
