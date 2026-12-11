// Package wave implements a pure Go, zero-lookahead Elliott Wave analysis engine
// ported from WaveDesk (MIT License; see LICENSE.WaveDesk) with explicit causal
// timestamps, configurable sensitivity presets, and multi-degree nesting.
package wave

// AlgorithmVersion identifies the structural counting and scenario ruleset.
const AlgorithmVersion = "wave-v5-unified-causal"

// Degree represents an analysis timeframe degree in top-down Elliott Wave ordering.
type Degree string

const (
	Degree3M  Degree = "3M"
	Degree1M  Degree = "1M"
	Degree1W  Degree = "1W"
	Degree1D  Degree = "1D"
	Degree4H  Degree = "4H"
	Degree1H  Degree = "1H"
	Degree30m Degree = "30m"
	Degree15m Degree = "15m"
	Degree5m  Degree = "5m"
	Degree1m  Degree = "1m"
)

var (
	// DailyDegrees are the daily-and-above degrees in top-down order.
	DailyDegrees = []Degree{Degree3M, Degree1M, Degree1W, Degree1D}
	// HourlyDegrees are the standard WaveDesk intraday degrees in top-down order.
	HourlyDegrees = []Degree{Degree4H, Degree1H}
	// StandardDegrees are the six default WaveDesk degrees.
	StandardDegrees = []Degree{Degree3M, Degree1M, Degree1W, Degree1D, Degree4H, Degree1H}
	// IntradayExtensionDegrees are optional sub-hour degrees gated behind explicit configuration.
	IntradayExtensionDegrees = []Degree{Degree30m, Degree15m, Degree5m, Degree1m}
)

// IsHourly reports whether d is an intraday degree.
func (d Degree) IsHourly() bool {
	switch d {
	case Degree4H, Degree1H, Degree30m, Degree15m, Degree5m, Degree1m:
		return true
	default:
		return false
	}
}

// LabelCN returns the concise Chinese label for d.
func (d Degree) LabelCN() string {
	switch d {
	case Degree3M:
		return "季"
	case Degree1M:
		return "月"
	case Degree1W:
		return "周"
	case Degree1D:
		return "日"
	case Degree4H:
		return "4 小时"
	case Degree1H:
		return "1 小时"
	default:
		return string(d)
	}
}

// NameCN returns the human-readable Chinese degree name matching WaveDesk level_name.
func (d Degree) NameCN() string {
	if d.IsHourly() {
		return d.LabelCN()
	}
	return d.LabelCN() + "线"
}

// RawBar is an input OHLCV bar supplied by an upstream market feed.
// Time is bar open time in Unix milliseconds; CloseTime is optional scheduled/actual close (0 to infer).
type RawBar struct {
	Time      int64
	CloseTime int64
	Open      float64
	High      float64
	Low       float64
	Close     float64
	Volume    float64
	Session   string
	Source    string
}

// Bar is a resampled, session-aware OHLCV bar with provenance and causal flags.
type Bar struct {
	Time      int64   `json:"time_ms"`
	CloseTime int64   `json:"close_time_ms"`
	Label     string  `json:"time"`
	PeriodEnd string  `json:"period_end"`
	Open      float64 `json:"open"`
	High      float64 `json:"high"`
	Low       float64 `json:"low"`
	Close     float64 `json:"close"`
	Volume    float64 `json:"volume"`
	HighOn    string  `json:"high_on"`
	LowOn     string  `json:"low_on"`
	HighTime  int64   `json:"high_time_ms"`
	LowTime   int64   `json:"low_time_ms"`
	IsForming bool    `json:"is_forming"`
	Session   string  `json:"session,omitempty"`
	Source    string  `json:"source,omitempty"`
}

// PriceBar is a minimal price/timestamp row used for historical boundary checks.
type PriceBar struct {
	Time   string
	TimeMs int64
	Open   float64
	High   float64
	Low    float64
	Close  float64
	Volume float64
}

// Pivot is an immutable, causally confirmed ATR reversal pivot.
type Pivot struct {
	Time           string  `json:"time"`
	EventTime      int64   `json:"event_time_ms"`
	Price          float64 `json:"price"`
	Kind           int     `json:"kind"` // +1 swing high, -1 swing low
	ConfirmedAt    string  `json:"confirmed_at"`
	ConfirmedTime  int64   `json:"confirmed_time_ms"`
	BarTime        string  `json:"bar_time"`
	AvailableSince string  `json:"available_since"`
	AvailableTime  int64   `json:"available_time_ms"`
}

// Swing is an unconfirmed provisional extreme tracked since the last pivot.
type Swing struct {
	Time      string  `json:"time"`
	EventTime int64   `json:"event_time_ms"`
	Price     float64 `json:"price"`
	Kind      int     `json:"kind"`
}

// Detection holds causal ATR pivot detection outputs for one series.
type Detection struct {
	Pivots  []Pivot `json:"pivots"`
	Pending *Swing  `json:"pending,omitempty"`
	ATR     float64 `json:"atr,omitempty"`
	HasATR  bool    `json:"has_atr"`
}

// Boundary encodes an auditable invalidation threshold for an active wave leg.
type Boundary struct {
	Price         float64 `json:"price"`
	Breach        string  `json:"breach"` // "below" or "above"
	Level         Degree  `json:"level"`
	ReasonCode    string  `json:"reason_code"`
	Reason        string  `json:"reason"`
	EffectiveFrom string  `json:"effective_from"`
	EffectiveTime int64   `json:"effective_time_ms"`
}

// Breached reports whether [low, high] violates this boundary.
func (b Boundary) Breached(low, high float64) bool {
	if b.Breach == "below" {
		return low < b.Price
	}
	return high > b.Price
}

// BreachInfo records the first observed violation of a structural Boundary.
type BreachInfo struct {
	Boundary
	Date       string `json:"date"`
	BreachTime int64  `json:"breach_time_ms"`
}

// Count is a validated sequence of Elliott Wave pivots under a structural template.
type Count struct {
	Labels        []string `json:"labels"`
	Points        []Pivot  `json:"points"`
	Direction     int      `json:"direction"`
	ViolationCode string   `json:"violation_code,omitempty"`
	Violation     string   `json:"violation,omitempty"`
}

// Done returns the number of completed wave legs in c.
func (c Count) Done() int {
	if len(c.Points) == 0 {
		return 0
	}
	return len(c.Points) - 1
}

// ChartPoint maps an internal pivot or extreme onto the chart's display timestamp.
type ChartPoint struct {
	Time           string  `json:"time"`
	Date           string  `json:"date"`
	EventTime      int64   `json:"event_time_ms,omitempty"`
	Value          float64 `json:"value"`
	State          string  `json:"state,omitempty"`
	AvailableSince string  `json:"available_since,omitempty"`
	SameBarOrder   int     `json:"same_bar_order,omitempty"`
	SameBarCount   int     `json:"same_bar_count,omitempty"`
}

// WaveMark is a wave label placed at a confirmed pivot on the chart.
type WaveMark struct {
	ChartPoint
	Label          string `json:"label"`
	Kind           int    `json:"kind"`
	AvailableSince string `json:"available_since"`
}

// Segment is one historical or live wave leg produced by nested layer analysis.
type Segment struct {
	ID                  string   `json:"id"`
	ParentSegmentID     string   `json:"parent_segment_id,omitempty"`
	Label               string   `json:"label,omitempty"`
	State               string   `json:"state"` // "counted", "technical", "active"
	StartTime           string   `json:"start_time"`
	StartPrice          float64  `json:"start_price"`
	EndTime             string   `json:"end_time,omitempty"`
	EndPrice            float64  `json:"end_price,omitempty"`
	Direction           int      `json:"direction"`
	ExpectedStructure   []string `json:"expected_structure,omitempty"`
	AvailableSince      string   `json:"available_since"`
	EndSource           string   `json:"end_source,omitempty"`
	EndpointConfirmedAt string   `json:"endpoint_confirmed_at,omitempty"`
}

// SubWaveGroup groups subwave segments inside one parent leg (or root).
type SubWaveGroup struct {
	ParentSegmentID string       `json:"parent_segment_id,omitempty"`
	ParentLabel     string       `json:"parent_label,omitempty"`
	StartTime       string       `json:"start_time,omitempty"`
	EndTime         string       `json:"end_time,omitempty"`
	AvailableSince  string       `json:"available_since,omitempty"`
	Status          string       `json:"status"` // "complete", "partial", "unresolved", "live"
	Path            []ChartPoint `json:"path"`
	Marks           []WaveMark   `json:"marks"`
	Segments        []Segment    `json:"segments"`
}

// SkeletonMark labels a parent skeleton segment endpoint.
type SkeletonMark struct {
	ChartPoint
	Label string `json:"label"`
	Kind  int    `json:"kind"`
}

// SkeletonPiece is one parent-degree wave leg projected onto the current degree's timeline.
type SkeletonPiece struct {
	SegmentID string        `json:"segment_id"`
	State     string        `json:"state"`
	Path      []ChartPoint  `json:"path"`
	Mark      *SkeletonMark `json:"mark,omitempty"`
}

// Coverage summarizes displayed subwave leg density and initial visible anchor.
type Coverage struct {
	Counted     int            `json:"counted"`
	Technical   int            `json:"technical"`
	Groups      map[string]int `json:"groups"`
	DisplayFrom string         `json:"display_from"`
}

// ActiveWave describes the currently developing Elliott Wave leg at a degree.
type ActiveWave struct {
	Level             Degree   `json:"level"`
	Label             string   `json:"label"`
	Direction         int      `json:"direction"`
	Phase             string   `json:"phase"` // "subdivision" or "after_subdivision"
	ExpectedStructure []string `json:"expected_structure"`
	AnchorStartTime   string   `json:"anchor_start_time"`
	AnchorStartPrice  float64  `json:"anchor_start_price"`
	ChartTime         string   `json:"chart_time"`
	AvailableSince    string   `json:"available_since"`
	Invalidation      Boundary `json:"invalidation"`
}

// ParentContext describes constraints inherited from the immediate larger active degree.
type ParentContext struct {
	Level              Degree   `json:"level"`
	AnchorStartTime    string   `json:"anchor_start_time"`
	AnchorStartPrice   float64  `json:"anchor_start_price"`
	ChildAnchorTime    string   `json:"child_anchor_time,omitempty"`
	ChartTime          string   `json:"chart_time"`
	Direction          int      `json:"direction"`
	ExpectedStructure  []string `json:"expected_structure"`
	AvailableSince     string   `json:"available_since"`
	ParentInvalidation Boundary `json:"parent_invalidation"`
}

// FibPoint is an anchor point for an Auto Fibonacci ruler.
type FibPoint struct {
	Time      string  `json:"time"`
	Price     float64 `json:"price"`
	ChartTime string  `json:"chart_time"`
}

// FibLevel is one retracement or extension price level on a FibRuler.
type FibLevel struct {
	Ratio float64 `json:"ratio"`
	Kind  string  `json:"kind"` // "retracement" or "extension"
	Price float64 `json:"price"`
}

// FibPosition locates the current close relative to active FibLevels.
type FibPosition struct {
	State string    `json:"state"` // "at", "between", "above", "below"
	Lower *FibLevel `json:"lower,omitempty"`
	Upper *FibLevel `json:"upper,omitempty"`
}

// FibRuler stores automatically selected wave-swing retracement and extension levels.
type FibRuler struct {
	Start          FibPoint    `json:"start"`
	End            FibPoint    `json:"end"`
	Direction      int         `json:"direction"`
	Source         string      `json:"source"`
	Confirmed      bool        `json:"confirmed"`
	AvailableSince string      `json:"available_since,omitempty"`
	CurrentPrice   float64     `json:"current_price"`
	Levels         []FibLevel  `json:"levels"`
	GoldenZone     [2]float64  `json:"golden_zone,omitempty"`
	HasGoldenZone  bool        `json:"has_golden_zone,omitempty"`
	Position       FibPosition `json:"position"`
	PositionDesc   string      `json:"position_desc"`
	AnchorDesc     string      `json:"anchor_desc"`
}

// ScenarioPoint is a single future projection coordinate.
type ScenarioPoint struct {
	Time   string  `json:"time"`
	TimeMs int64   `json:"time_ms,omitempty"`
	Value  float64 `json:"value"`
}

// Scenario is one of three conditional forward paths (normal, alternate, invalidation).
type Scenario struct {
	ID                 int             `json:"id"`
	Code               string          `json:"code"` // "normal", "alternate", "invalidation"
	Name               string          `json:"name"`
	Direction          int             `json:"direction,omitempty"`
	Visible            bool            `json:"visible"`
	Route              string          `json:"route,omitempty"` // "follow", "pullback", "deep_pullback", "extend", "range", "break"
	Trigger            string          `json:"trigger"`
	Targets            *[2]float64     `json:"targets,omitempty"`
	Invalidation       *Boundary       `json:"invalidation,omitempty"`
	ParentImpact       string          `json:"parent_impact"`
	Points             []ScenarioPoint `json:"points"`
	GeneratedAt        string          `json:"generated_at,omitempty"`
	AvailableSince     string          `json:"available_since,omitempty"`
	DataStatus         string          `json:"data_status,omitempty"`
	ReferenceAmplitude float64         `json:"reference_amplitude,omitempty"`
	ReferenceSource    string          `json:"reference_source,omitempty"`
	ObservedExtreme    float64         `json:"observed_extreme,omitempty"`
	FibMultipliers     []float64       `json:"fib_multipliers,omitempty"`
	TargetClipped      bool            `json:"target_clipped,omitempty"`
}

// LevelResult holds the full analysis output for one timeframe degree.
type LevelResult struct {
	Level              Degree          `json:"level"`
	Label              string          `json:"label"`
	Status             string          `json:"status"` // "active", "provisional", "complete", "invalidated", "conflict", "blocked", "insufficient"
	Message            string          `json:"message"`
	Skipped            bool            `json:"skipped,omitempty"`
	ClosedBars         int             `json:"closed_bars"`
	Bars               []Bar           `json:"bars"`
	PivotCount         int             `json:"pivot_count"`
	Pivots             []Pivot         `json:"pivots"`
	Pending            *Swing          `json:"pending,omitempty"`
	ConfirmedPath      []ChartPoint    `json:"confirmed_path"`
	PendingPath        []ChartPoint    `json:"pending_path"`
	WaveMarks          []WaveMark      `json:"wave_marks"`
	Structure          []string        `json:"structure,omitempty"`
	CompletedStructure []string        `json:"completed_structure,omitempty"`
	Active             *ActiveWave     `json:"active,omitempty"`
	Parent             *ParentContext  `json:"parent,omitempty"`
	Constraints        []Boundary      `json:"constraints"`
	Breach             *BreachInfo     `json:"breach,omitempty"`
	Scenarios          []Scenario      `json:"scenarios"`
	FutureDates        []string        `json:"future_dates"`
	FocusTime          string          `json:"focus_time,omitempty"`
	ATR14              *float64        `json:"atr14,omitempty"`
	Transition         string          `json:"transition,omitempty"`
	Segments           []Segment       `json:"segments"`
	ParentSkeleton     []SkeletonPiece `json:"parent_skeleton"`
	SubWaves           []SubWaveGroup  `json:"sub_waves"`
	Coverage           *Coverage       `json:"coverage,omitempty"`
	Fibonacci          *FibRuler       `json:"fibonacci,omitempty"`
}

// DataQuality tracks bar normalization, calendar anomalies, and omitted periods.
type DataQuality struct {
	DuplicateDropped int      `json:"duplicate_dropped,omitempty"`
	InvalidDropped   int      `json:"invalid_dropped,omitempty"`
	OutOfOrderFixed  int      `json:"out_of_order_fixed,omitempty"`
	OmittedDaily     int      `json:"omitted_daily,omitempty"`
	Omitted4H        int      `json:"omitted_4h,omitempty"`
	Warnings         []string `json:"warnings,omitempty"`
}

// HourlyCoverage summarizes extended/regular intraday bar coverage.
type HourlyCoverage struct {
	FirstDate string   `json:"first_date"`
	LastDate  string   `json:"last_date"`
	DayStart  string   `json:"day_start,omitempty"`
	DayEnd    string   `json:"day_end,omitempty"`
	Overnight bool     `json:"overnight"`
	Sources   []string `json:"overnight_sources,omitempty"`
}

// AnalysisResult is the complete multi-degree Elliott Wave analysis output.
type AnalysisResult struct {
	HistoryLimited bool `json:"history_limited,omitempty"` // panel-only reduced daily history
	HistoryLimitedStart string `json:"history_limited_start,omitempty"`
	HistoryLimitedEnd string `json:"history_limited_end,omitempty"`
	HistoryLimitedBars int `json:"history_limited_bars,omitempty"`
	HistoryLimitedGap string `json:"history_limited_gap,omitempty"`
	Symbol              string                  `json:"symbol"`
	Market              string                  `json:"market,omitempty"`
	Calendar            string                  `json:"calendar"`
	Session             string                  `json:"session,omitempty"`
	Adjustment          string                  `json:"adjustment,omitempty"`
	DataSource          string                  `json:"data_source,omitempty"`
	CalendarVersion     string                  `json:"calendar_version"`
	AssetType           string                  `json:"asset_type"`
	AlgorithmVersion    string                  `json:"algorithm_version"`
	ConfigHash          string                  `json:"config_hash"`
	DataRevision        string                  `json:"data_revision"`
	Timezone            string                  `json:"timezone"`
	AsOf                string                  `json:"as_of"`
	AsOfMs              int64                   `json:"as_of_ms"`
	ObservedAt          string                  `json:"observed_at"`
	LatestDate          string                  `json:"latest_date"`
	LatestClose         float64                 `json:"latest_close"`
	LatestIsForming     bool                    `json:"latest_is_forming"`
	EarliestDate        string                  `json:"earliest_date"`
	HighestLevel        Degree                  `json:"highest_level"`
	Chain               string                  `json:"chain"`
	Levels              map[Degree]*LevelResult `json:"levels"`
	Order               []Degree                `json:"order"`
	ETFOverlapUsed      bool                    `json:"etf_overlap_used"`
	ScaleUsed           ScaleMode               `json:"scale_used,omitempty"`
	ScaleTransitionFrom ScaleMode               `json:"scale_transition_from,omitempty"`
	ScaleTransitionAt   int64                   `json:"scale_transition_at,omitempty"`
	ScaleModeVersion    string                  `json:"scale_mode_version,omitempty"`
	PriceSpanRatio      float64                 `json:"price_span_ratio,omitempty"`
	CalendarStatus      string                  `json:"calendar_status,omitempty"`
	DataProvenance      string                  `json:"data_provenance,omitempty"`
	Factors             map[Degree]float64      `json:"factors"`
	MinGap              int                     `json:"min_gap"`
	ATRLength           int                     `json:"atr_length"`
	Quality             DataQuality             `json:"quality"`
	HourlyCoverage      *HourlyCoverage         `json:"hourly_coverage,omitempty"`
	Warning             string                  `json:"warning,omitempty"`
}

// BarWaveState is the per-bar causal wave state exported for Pine Script and backtesting.
type BarWaveState struct {
	Ready             bool      `json:"ready"`
	Direction         int       `json:"direction"`
	Phase             string    `json:"phase"`
	Confirmed         bool      `json:"confirmed"`
	PivotConfirmed    bool      `json:"pivot_confirmed"`
	Invalidation      float64   `json:"invalidation"`
	HasInvalidation   bool      `json:"has_invalidation"`
	Target1           float64   `json:"target1"`
	HasTarget1        bool      `json:"has_target1"`
	Target2           float64   `json:"target2"`
	HasTarget2        bool      `json:"has_target2"`
	Target3           float64   `json:"target3"`
	HasTarget3        bool      `json:"has_target3"`
	Fib236            float64   `json:"fib_236"`
	Fib382            float64   `json:"fib_382"`
	Fib500            float64   `json:"fib_500"`
	Fib618            float64   `json:"fib_618"`
	Fib786            float64   `json:"fib_786"`
	Fib1272           float64   `json:"fib_1272"`
	Fib1618           float64   `json:"fib_1618"`
	HasFib            bool      `json:"has_fib"`
	FibStart          float64   `json:"fib_start"`
	FibEnd            float64   `json:"fib_end"`
	ParentDirection   int       `json:"parent_direction"`
	HasParentDir      bool      `json:"has_parent_direction"`
	Status            string    `json:"status"`
	EffectiveScale    ScaleMode `json:"effective_scale,omitempty"`
	ScaleTransition   bool      `json:"scale_transition,omitempty"`
	ScaleTransitionAt int64     `json:"scale_transition_at,omitempty"`
	ScaleModeVersion  string    `json:"scale_mode_version,omitempty"`
	ScaleRecount      bool      `json:"scale_recount,omitempty"`
}
