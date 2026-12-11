package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"candle/lang"
	"candle/market"
	"candle/wave"
)

const (
	waveSnapshotVersion    = 1
	waveSnapshotMaxEntries = 128
	waveSnapshotMaxHistory = 20
	waveSnapshotTailBars   = 64
)

type waveFrozenScenario struct {
	ID      int         `json:"id"`
	Code    string      `json:"code"`
	Route   string      `json:"route,omitempty"`
	Visible bool        `json:"visible"`
	Targets *[2]float64 `json:"targets,omitempty"`
	Defense float64     `json:"defense,omitempty"`
}

// waveSnapshot freezes an Elliott Wave setup as of AsOf and advances strictly
// on subsequent closed bars, completely isolated between live and replay modes.
type waveSnapshot struct {
	Symbol           string                `json:"symbol"`
	Market           string                `json:"market"`
	Timeframe        string                `json:"timeframe"`
	Session          string                `json:"session"`
	Adjustment       string                `json:"adjustment"`
	AsOf             int64                 `json:"as_of"`
	AlgorithmVersion string                `json:"algorithm_version"`
	ConfigHash       string                `json:"config_hash"`
	DataRevision     string                `json:"data_revision"`
	DataProvenance   string                `json:"data_provenance,omitempty"`
	SourceMode       string                `json:"source_mode,omitempty"` // "local" or "full"
	Degree           wave.Degree           `json:"degree"`
	Direction        int                   `json:"direction"`
	Phase            string                `json:"phase"`
	Status           string                `json:"status"` // "active", "target_hit", "invalidated", "revised", "superseded"
	Ambiguous        bool                  `json:"ambiguous,omitempty"`
	DefensePrice     float64               `json:"defense_price"`
	DefenseBreach    string                `json:"defense_breach"` // "below" or "above"
	Scenarios        [3]waveFrozenScenario `json:"scenarios"`
	CreatedAt        int64                 `json:"created_at"`
	EndedAt          int64                 `json:"ended_at,omitempty"`
	EndReason        string                `json:"end_reason,omitempty"`
	TargetHit        bool                  `json:"target_hit,omitempty"`
	TargetHitAt      int64                 `json:"target_hit_at,omitempty"`
	InvalidatedAt    int64                 `json:"invalidated_at,omitempty"`
	Through          int64                 `json:"through"`
	Evaluated        int                   `json:"evaluated"`
	Tail             []savedChanBar        `json:"tail"`
}

func waveSnapshotKey(symbol, mkt, tf, session, adj, cfgHash string) string {
	return fmt.Sprintf("%s|%s|%s|%s|%s|%s", symbol, mkt, tf, session, adj, cfgHash)
}

func (s waveSnapshot) terminal() bool {
	return s.Status == "invalidated" || s.Status == "target_hit" || s.Status == "revised" || s.Status == "superseded"
}

func (s waveSnapshot) valid() bool {
	if s.Symbol == "" || s.Timeframe == "" || s.ConfigHash == "" || s.AsOf <= 0 ||
		s.Through <= 0 || s.Direction == 0 || s.Phase == "" || s.DefensePrice <= 0 ||
		len(s.Tail) == 0 || len(s.Tail) > waveSnapshotTailBars {
		return false
	}
	switch s.Status {
	case "active", "target_hit", "invalidated", "revised", "superseded":
	default:
		return false
	}
	return s.Tail[len(s.Tail)-1].T == s.Through
}

func (s *waveSnapshot) setCheckpoint(bars []market.Bar) {
	if len(bars) == 0 {
		return
	}
	s.Through = bars[len(bars)-1].T
	start := max(0, len(bars)-waveSnapshotTailBars)
	s.Tail = make([]savedChanBar, 0, len(bars)-start)
	for _, b := range bars[start:] {
		s.Tail = append(s.Tail, savedBarFrom(b))
	}
}

func newWaveSnapshot(res wave.AnalysisResult, row *wave.LevelResult, tf, mkt, session, adj, sourceMode string, bars []market.Bar, asOfMs int64) (waveSnapshot, bool) {
	if row == nil || row.Active == nil || len(bars) == 0 || asOfMs <= 0 {
		return waveSnapshot{}, false
	}
	// Only confirmed "active" setups freeze into snapshots; provisional counts must wait confirmation.
	if row.Status != "active" {
		return waveSnapshot{}, false
	}
	var scens [3]waveFrozenScenario
	for i := 0; i < 3 && i < len(row.Scenarios); i++ {
		sc := row.Scenarios[i]
		def := row.Active.Invalidation.Price
		if sc.Invalidation != nil {
			def = sc.Invalidation.Price
		}
		scens[i] = waveFrozenScenario{
			ID:      sc.ID,
			Code:    sc.Code,
			Route:   sc.Route,
			Visible: sc.Visible,
			Targets: sc.Targets,
			Defense: def,
		}
	}
	snap := waveSnapshot{
		Symbol:           res.Symbol,
		Market:           mkt,
		Timeframe:        tf,
		Session:          session,
		Adjustment:       adj,
		AsOf:             asOfMs,
		AlgorithmVersion: res.AlgorithmVersion,
		ConfigHash:       res.ConfigHash,
		DataRevision:     res.DataRevision,
		DataProvenance:   res.DataProvenance,
		SourceMode:       sourceMode,
		Degree:           row.Level,
		Direction:        row.Active.Direction,
		Phase:            row.Active.Label,
		Status:           "active",
		DefensePrice:     row.Active.Invalidation.Price,
		DefenseBreach:    row.Active.Invalidation.Breach,
		Scenarios:        scens,
		CreatedAt:        asOfMs,
	}
	snap.setCheckpoint(bars)
	return snap, snap.valid()
}

func (s *waveSnapshot) advance(b market.Bar, closeMs int64) {
	if s.terminal() || b.T <= s.Through {
		return
	}
	// Never evaluate intra-bar extremes from bars opened before snapshot creation.
	if closeMs <= s.AsOf || b.T < s.AsOf {
		s.Through = b.T
		return
	}
	breached := (s.DefenseBreach == "below" && b.L < s.DefensePrice) ||
		(s.DefenseBreach == "above" && b.H > s.DefensePrice)

	hitTarget := false
	if sc := s.Scenarios[0]; sc.Visible && sc.Targets != nil {
		if s.Direction > 0 {
			hitTarget = b.H >= sc.Targets[0]
		} else {
			hitTarget = b.L <= sc.Targets[0]
		}
	}

	switch {
	case breached && hitTarget:
		s.Status = "invalidated"
		s.Ambiguous = true
		s.EndReason = "defense-target-same-bar"
		s.EndedAt = closeMs
		s.InvalidatedAt = closeMs
	case breached:
		s.Status = "invalidated"
		s.EndReason = "defense-breached"
		s.EndedAt = closeMs
		s.InvalidatedAt = closeMs
	case hitTarget:
		s.TargetHit = true
		s.TargetHitAt = closeMs
		s.Status = "target_hit"
		s.EndReason = "primary-target-reached"
		s.EndedAt = closeMs
	}
	s.Evaluated++
	s.Through = b.T
}

func (s *waveSnapshot) closeMsFor(openMs, ivMs int64) int64 {
	calName := wave.CalendarForSymbol(s.Symbol)
	if closeAt, _, ok := wave.ResolveBarCloseTimeForSession(calName, s.Session, s.Timeframe, time.UnixMilli(openMs)); ok {
		return closeAt.UnixMilli()
	}
	return openMs + ivMs
}

func (s *waveSnapshot) resume(bars []market.Bar, ivMs int64) bool {
	if len(bars) == 0 || s.terminal() {
		return false
	}
	at := slices.IndexFunc(bars, func(b market.Bar) bool { return b.T == s.Through })
	if at < 0 {
		s.Status = "revised"
		s.EndReason = "history-unavailable"
		s.EndedAt = s.closeMsFor(bars[len(bars)-1].T, ivMs)
		return true
	}
	for i, j := at, len(s.Tail)-1; i >= 0 && j >= 0; i, j = i-1, j-1 {
		if savedBarFrom(bars[i]) != s.Tail[j] {
			s.Status = "revised"
			s.EndReason = "history-changed"
			s.EndedAt = s.closeMsFor(bars[len(bars)-1].T, ivMs)
			return true
		}
	}
	changed := false
	for i := at + 1; i < len(bars); i++ {
		if !chanBarValidOHLCV(bars[i]) || bars[i].T <= bars[i-1].T {
			s.Status = "revised"
			s.EndReason = "history-unavailable"
			s.EndedAt = s.closeMsFor(bars[i-1].T, ivMs)
			return true
		}
		s.advance(bars[i], s.closeMsFor(bars[i].T, ivMs))
		changed = true
		if s.terminal() {
			s.setCheckpoint(bars[:i+1])
			return true
		}
	}
	if at < len(bars)-1 {
		s.setCheckpoint(bars)
		changed = true
	}
	return changed
}

type waveSnapshotFile struct {
	Version int                       `json:"version"`
	Order   []string                  `json:"order,omitempty"`
	Entries map[string]waveSnapshot   `json:"entries"`
	History map[string][]waveSnapshot `json:"history,omitempty"`
}

// waveSnapshotStore persists active and historical Wave snapshots atomically with bounded capacity.
type waveSnapshotStore struct {
	path    string
	loaded  bool
	order   []string
	entries map[string]waveSnapshot
	history map[string][]waveSnapshot
	loadErr error
}

func (s *waveSnapshotStore) load(path string) {
	waitSnapshotWrites(path)
	if s.loaded && s.path == path {
		return
	}
	s.loaded = true
	s.path = path
	s.order = nil
	s.entries = map[string]waveSnapshot{}
	s.history = map[string][]waveSnapshot{}
	s.loadErr = nil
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
	var file waveSnapshotFile
	if err := json.Unmarshal(data, &file); err != nil {
		s.loadErr = fmt.Errorf("invalid wave snapshot file: %w", err)
		return
	}
	if file.Version != waveSnapshotVersion {
		s.loadErr = fmt.Errorf("unsupported wave snapshot version: %d", file.Version)
		return
	}
	for k, snap := range file.Entries {
		if snap.valid() {
			s.entries[k] = snap
		}
	}
	for _, k := range file.Order {
		if _, ok := s.entries[k]; ok {
			s.order = append(s.order, k)
		}
	}
	for k := range s.entries {
		if !slices.Contains(s.order, k) {
			s.order = append(s.order, k)
		}
	}
	for k, hist := range file.History {
		var valid []waveSnapshot
		for _, h := range hist {
			if h.valid() {
				valid = append(valid, h)
			}
		}
		if len(valid) > waveSnapshotMaxHistory {
			valid = valid[len(valid)-waveSnapshotMaxHistory:]
		}
		if len(valid) > 0 {
			s.history[k] = valid
		}
	}
}

func (s *waveSnapshotStore) preparePut(key string, snap waveSnapshot, archived *waveSnapshot) waveSnapshotFile {
	if s.entries == nil {
		s.entries = map[string]waveSnapshot{}
	}
	if s.history == nil {
		s.history = map[string][]waveSnapshot{}
	}
	if archived != nil {
		hist := append(s.history[key], *archived)
		if len(hist) > waveSnapshotMaxHistory {
			hist = hist[len(hist)-waveSnapshotMaxHistory:]
		}
		s.history[key] = hist
	}
	s.order = slices.DeleteFunc(s.order, func(k string) bool { return k == key })
	if snap.Status == "" {
		delete(s.entries, key)
	} else {
		s.entries[key] = snap
		s.order = append(s.order, key)
	}
	for len(s.order) > waveSnapshotMaxEntries {
		evict := s.order[0]
		s.order = s.order[1:]
		delete(s.entries, evict)
		delete(s.history, evict)
	}
	return waveSnapshotFile{
		Version: waveSnapshotVersion,
		Order:   slices.Clone(s.order),
		Entries: copyWaveSnapshotMap(s.entries),
		History: copyWaveSnapshotHistMap(s.history),
	}
}

func (s *waveSnapshotStore) put(key string, snap waveSnapshot, archived *waveSnapshot) error {
	payload := s.preparePut(key, snap, archived)
	return writeWaveSnapshotFile(s.path, payload)
}

func (s *waveSnapshotStore) putAsync(key string, snap waveSnapshot, archived *waveSnapshot, onErr func(error)) {
	payload := s.preparePut(key, snap, archived)
	if s.path == "" {
		return
	}
	path := s.path
	enqueueSnapshotWrite(path, payload, onErr)
}

func copyWaveSnapshotMap(in map[string]waveSnapshot) map[string]waveSnapshot {
	out := make(map[string]waveSnapshot, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func copyWaveSnapshotHistMap(in map[string][]waveSnapshot) map[string][]waveSnapshot {
	out := make(map[string][]waveSnapshot, len(in))
	for k, v := range in {
		out[k] = slices.Clone(v)
	}
	return out
}

var snapshotCoordMu sync.Mutex
var snapshotCoords = map[string]*snapshotWriteCoord{}

type snapshotWriteCoord struct {
	mu       sync.Mutex
	wg       sync.WaitGroup
	nextSeq  uint64
	wroteSeq uint64
}

func coordForSnapshotPath(path string) *snapshotWriteCoord {
	snapshotCoordMu.Lock()
	defer snapshotCoordMu.Unlock()
	c := snapshotCoords[path]
	if c == nil {
		c = &snapshotWriteCoord{}
		snapshotCoords[path] = c
	}
	return c
}

func enqueueSnapshotWrite(path string, payload waveSnapshotFile, onErr func(error)) {
	snapshotCoordMu.Lock()
	c := snapshotCoords[path]
	if c == nil {
		c = &snapshotWriteCoord{}
		snapshotCoords[path] = c
	}
	c.nextSeq++
	seq := c.nextSeq
	snapshotCoordMu.Unlock()

	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		c.mu.Lock()
		defer c.mu.Unlock()
		if seq <= c.wroteSeq {
			return
		}
		c.wroteSeq = seq
		if err := writeWaveSnapshotFile(path, payload); err != nil && onErr != nil {
			onErr(err)
		}
	}()
}

func waitSnapshotWrites(path string) {
	if path == "" {
		return
	}
	snapshotCoordMu.Lock()
	c := snapshotCoords[path]
	snapshotCoordMu.Unlock()
	if c != nil {
		c.wg.Wait()
	}
}

func writeWaveSnapshotFile(path string, payload waveSnapshotFile) error {
	if path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "wave_snapshots_*.tmp")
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
	return os.Rename(tmp.Name(), path)
}

func (s *waveSnapshotStore) save() error {
	return writeWaveSnapshotFile(s.path, waveSnapshotFile{
		Version: waveSnapshotVersion,
		Order:   s.order,
		Entries: s.entries,
		History: s.history,
	})
}

func (a *application) waveSnapshotsPath() string {
	if a.file == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(a.file), "wave_snapshots.json")
}

// syncWaveSnapshot updates active/historical wave snapshots with strict live-vs-replay isolation.
func (a *application) syncWaveSnapshot(s *series, ind *indicator, bars []market.Bar, asOf time.Time) {
	if s == nil || s.wave == nil || len(bars) == 0 {
		return
	}
	res, ok := a.activeWaveResult(s)
	if !ok || waveReferenceOnly(s, res) {
		return
	}
	sourceMode := "local"
	if s.wave.hasResult && s.wave.resultRequestID == s.wave.latestRequestID {
		sourceMode = "full"
	}
	deg := a.selectedWaveDegree(res)
	row := res.Levels[deg]
	mkt := analysisMarketOf(a.symbol)
	session := analysisSessionTag(a, a.symbol)
	adj := waveAdjustmentTag(a, a.symbol)
	cfg := waveConfigFromIndicator(ind, a.set.Wave)
	key := waveSnapshotKey(a.symbol, mkt, a.interval, session, adj, cfg.Hash())

	iv, okIV := intervalOf(a.interval)
	ivMs := iv.ms
	if !okIV || ivMs <= 0 {
		ivMs = 3_600_000
	}

	if a.replay.active {
		if bars[len(bars)-1].T < s.wave.replayThru {
			s.wave.replay = nil
			s.wave.replayHist = nil
		}
		if s.wave.replay == nil {
			s.wave.replay = map[string]waveSnapshot{}
			s.wave.replayHist = map[string][]waveSnapshot{}
		}
		s.wave.replayThru = bars[len(bars)-1].T
		s.wave.usedReplay = true
		effAsOfMs := res.AsOfMs
		if effAsOfMs <= 0 {
			effAsOfMs = asOf.UnixMilli()
		}
		syncSnapshotBook(key, res, row, mkt, a.interval, session, adj, sourceMode, bars, ivMs, effAsOfMs, s.wave.replay, s.wave.replayHist, nil)
		if snap, exists := s.wave.replay[key]; exists {
			cp := snap
			s.wave.snapshot = &cp
			s.wave.snapshotKey = key
			s.wave.snapshotHist = slices.Clone(s.wave.replayHist[key])
		}
		return
	}

	s.wave.usedReplay = false
	a.waveSnapshots.load(a.waveSnapshotsPath())
	if a.waveSnapshots.loadErr != nil {
		s.wave.snapshotErr = a.waveSnapshots.loadErr.Error()
		return
	}
	s.wave.snapshotErr = ""
	effAsOfMs := res.AsOfMs
	if effAsOfMs <= 0 {
		effAsOfMs = asOf.UnixMilli()
	}
	syncSnapshotBook(key, res, row, mkt, a.interval, session, adj, sourceMode, bars, ivMs, effAsOfMs,
		a.waveSnapshots.entries, a.waveSnapshots.history, func(next waveSnapshot, archived *waveSnapshot) {
			a.waveSnapshots.putAsync(key, next, archived, nil)
		})
	if snap, exists := a.waveSnapshots.entries[key]; exists {
		cp := snap
		s.wave.snapshot = &cp
		s.wave.snapshotKey = key
		s.wave.snapshotHist = slices.Clone(a.waveSnapshots.history[key])
	} else {
		s.wave.snapshot = nil
		s.wave.snapshotKey = key
		s.wave.snapshotHist = slices.Clone(a.waveSnapshots.history[key])
	}
}

func syncSnapshotBook(
	key string,
	res wave.AnalysisResult,
	row *wave.LevelResult,
	mkt, tf, session, adj, sourceMode string,
	bars []market.Bar,
	ivMs, asOfMs int64,
	entries map[string]waveSnapshot,
	history map[string][]waveSnapshot,
	persist func(waveSnapshot, *waveSnapshot),
) {
	snap, exists := entries[key]
	if exists && !snap.valid() {
		exists = false
	}
	changed := false
	if exists && snap.resume(bars, ivMs) {
		changed = true
	}
	var archived *waveSnapshot
	localSuperseded := exists && snap.SourceMode == "local" && sourceMode == "full" && !snap.terminal()
	if !exists || localSuperseded || (snap.terminal() && snap.EndReason != "history-changed" && snap.EndReason != "history-unavailable") {
		if next, ok := newWaveSnapshot(res, row, tf, mkt, session, adj, sourceMode, bars, asOfMs); ok {
			if exists {
				prev := snap
				if localSuperseded {
					prev.Status = "superseded"
					prev.EndReason = "full-mtf-ready"
					prev.EndedAt = asOfMs
				}
				archived = &prev
				if persist == nil {
					history[key] = append(history[key], prev)
					if len(history[key]) > waveSnapshotMaxHistory {
						history[key] = history[key][len(history[key])-waveSnapshotMaxHistory:]
					}
				}
			}
			snap = next
			exists = true
			changed = true
		} else if localSuperseded {
			prev := snap
			prev.Status = "superseded"
			prev.EndReason = "full-mtf-ready"
			prev.EndedAt = asOfMs
			archived = &prev
			delete(entries, key)
			if persist == nil {
				history[key] = append(history[key], prev)
				if len(history[key]) > waveSnapshotMaxHistory {
					history[key] = history[key][len(history[key])-waveSnapshotMaxHistory:]
				}
			} else {
				persist(waveSnapshot{}, archived)
			}
			exists = false
			changed = false
		}
	}
	if exists && changed {
		entries[key] = snap
		if persist != nil {
			persist(snap, archived)
		}
	}
}

func waveSnapshotStatusLabel(status string) string {
	switch status {
	case "active":
		return lang.T("跟踪中")
	case "target_hit":
		return lang.T("目标已触达")
	case "invalidated":
		return lang.T("已失效")
	case "revised":
		return lang.T("历史已修正")
	case "superseded":
		return lang.T("已替换")
	default:
		return lang.T("跟踪中")
	}
}

func (a *application) watchWaveSnapshotCard(t *ui.Theme, k palette, s *series) {
	if s == nil || s.wave == nil || s.wave.snapshot == nil {
		return
	}
	if res, _ := a.displayWaveResult(s); waveReferenceOnly(s, res) {
		return
	}
	snap := s.wave.snapshot
	ind := a.activeWaveIndicator()
	if ind == nil {
		return
	}
	cfg := waveConfigFromIndicator(ind, a.set.Wave)
	if !waveSnapshotMatchesView(snap, a.symbol, a.interval, analysisSessionTag(a, a.symbol), waveAdjustmentTag(a, a.symbol), cfg.Hash(), s.wave.usedReplay, a.replay.active) || a.waveHubSourceBlocked(a.symbol) {
		analysisCard(k, func() {
			ui.Text(lang.T("波浪分析快照")).Style(mygostyle.FontSize(12), mygostyle.FontWeight(600), mygostyle.TextColor(k.text))
			ui.Text(lang.T("当前图表上下文尚未核验，暂停展示冻结快照")).Style(mygostyle.FontSize(10.5), mygostyle.TextColor(k.amber))
		})
		return
	}
	analysisCard(k, func() {
		ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Align(mygostyle.Center), mygostyle.Gap(6)).Children(func() {
			ui.Text(lang.T("波浪分析快照")).Style(mygostyle.FontSize(12), mygostyle.FontWeight(600), mygostyle.TextColor(k.text), mygostyle.SingleLine(true))
			ui.Box().Style(mygostyle.Grow(1))
			fg, bg := k.accent, k.accent.Alpha(0.14)
			switch snap.Status {
			case "target_hit":
				fg, bg = k.upInk, k.up.Alpha(0.14)
			case "invalidated", "revised":
				fg, bg = k.downInk, k.down.Alpha(0.14)
			}
			analysisBadge(waveSnapshotStatusLabel(snap.Status), fg, bg)
		})
		modeLbl := lang.T("实盘快照")
		if s.wave.usedReplay {
			modeLbl = lang.T("回放隔离快照")
		}
		stamp := time.UnixMilli(snap.AsOf).In(a.set.Chart.loc()).Format("01-02 15:04")
		source := lang.T("本地分析")
		if snap.SourceMode == "full" {
			source = lang.T("多周期分析")
		} else if snap.SourceMode != "local" {
			source = lang.T("来源未记录")
		}
		ui.Text(lang.F("冻结快照 · 主图 %s · 浪级 %s · %s", snap.Timeframe, string(snap.Degree), source)).Style(mygostyle.FontSize(10.5), mygostyle.TextColor(t.TextMuted))
		ui.Textf("%s · %s · %s %s · %s %s",
			modeLbl, stamp, lang.T("冻结防守位"), a.priceText(a.symbol, snap.DefensePrice), lang.T("历史记录"), fmt.Sprintf("%d", len(s.wave.snapshotHist))).
			Style(mygostyle.FontSize(10.5), mygostyle.TextColor(t.TextMuted))
		if snap.EndReason != "" {
			ui.Textf("%s: %s", lang.T("结束原因"), waveSnapshotEndReasonText(snap.EndReason)).Style(mygostyle.FontSize(10.5), mygostyle.TextColor(t.TextMuted))
		}
		if s.wave.snapshotErr != "" {
			ui.Text(lang.T("快照存储不可用")).Style(mygostyle.FontSize(10.5), mygostyle.TextColor(k.downInk))
		}
	})
}

func waveSnapshotEndReasonText(reason string) string {
	switch reason {
	case "defense-target-same-bar":
		return lang.T("同根K线触及防守与目标，顺序不明")
	case "defense-breached":
		return lang.T("结构防守位被突破")
	case "primary-target-reached":
		return lang.T("主要目标已到")
	case "history-unavailable":
		return lang.T("历史数据不可用")
	case "history-changed":
		return lang.T("历史数据发生变化")
	case "full-mtf-ready":
		return lang.T("多周期结果就绪，替换本地快照")
	default:
		return lang.T("其他结束原因")
	}
}

func waveSnapshotMatchesView(snap *waveSnapshot, symbol, tf, session, adj, cfg string, wasReplay, isReplay bool) bool {
	return snap != nil && snap.Symbol == symbol && snap.Timeframe == tf && snap.Session == session && snap.Adjustment == adj && snap.ConfigHash == cfg && wasReplay == isReplay
}
