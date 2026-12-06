# `candle/wave` Go Engine API & Quant Workbench Contract

Package `candle/wave` (`work/wave/`) is a zero-UI, zero-network, zero-lookahead Go package implementing Elliott Wave multi-degree analysis and O(N) bar-by-bar evaluation. It provides a stable, deterministic interface suitable both for OpenBar's native MyGo chart UI (`work/wave_*.go`, `work/pine/wave.go`) and for future Quant Workbench research/backtesting consumers.

## 1. Engine & Versioning Contracts

- `const AlgorithmVersion = "wave-v1"` — Bumps on any change to structural counting, iron rules, Fibonacci anchors, or scenario logic.
- `Config.Hash() string` — Canonical SHA-256 hex digest covering `AlgorithmVersion`, `ATRLength`, `MinGap`, `AllowETFOverlap`, `ETFOverlapRatio`, `EnableIntradayExt`, ordered degree multipliers `Factors`, `Degrees`, `RetracementRatios`, and `ExtensionRatios`. Use `(Symbol, Interval, Session, Adjustment, AlgorithmVersion, ConfigHash, DataRev, ReplayCutoff)` as the deterministic cache key.

## 2. Sensitivity Presets & Configuration (`work/wave/config.go`)

```go
type Preset string // "fine" | "standard" | "macro" | "custom"

func DefaultConfig() Config
func ConfigForPreset(preset Preset) Config
func (c Config) Validate() Config
func (c Config) Factor(d Degree) float64
func (c Config) ActiveOverlap(symbol, assetType string) float64
func (c Config) Hash() string
```

| Preset | `3M` | `1M` | `1W` | `1D` | `4H` | `1H` | `MinGap` |
| :--- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| `PresetFine` | `1.2` | `1.3` | `1.4` | `1.5` | `1.5` | `1.6` | `1` |
| `PresetStandard` | `1.4` | `1.5` | `1.6` | `1.8` | `1.8` | `2.0` | `2` |
| `PresetMacro` | `1.8` | `2.0` | `2.2` | `2.5` | `2.2` | `2.5` | `2` |

- `AllowETFOverlap bool`: When `true` **and** instrument is an ETF (`AssetType == "ETF"` or known ETF ticker fallback), permits Wave 4 retracement up to `ETFOverlapRatio` (default `0.03`, i.e., 3%) of Wave 1 range before invalidating Iron Rule 3. Strictly disabled for standard equities and crypto.
- `EnableIntradayExt bool`: Explicit opt-in for sub-hour degrees (`30m`, `15m`, `5m`, `1m`). Default `false` maintains strict parity with WaveDesk's 6 standard degrees (`3M -> 1M -> 1W -> 1D -> 4H -> 1H`).

## 3. Core Entry Points

### 3.1 Full Multi-Degree Analysis (`work/wave/engine.go`)

```go
func Analyze(in AnalysisInput, cfg Config) (AnalysisResult, error)
```

Inputs:
- `Symbol`, `Market`, `AssetType` (`"EQUITY"`, `"ETF"`, `"CRYPTO"`, etc.), `Calendar` (`"XNYS"`, `"XSHG"`, `"XSHE"`, `"XHKG"`, `"24/7"`), `Session` (`"rth"`, `"eth"`, `"default"`), `Adjustment` (`"forward"`, `"split"`, `"none"`).
- `ObservedAt`, `HourlyObservedAt`, `AsOf` (UTC timestamps governing closed vs forming sessions and historical replay truncation).
- `Daily []RawBar`, `Hourly []RawBar`, `ExtendedHourly bool`, optional `IntradayExt map[Degree][]RawBar`.

Returns `AnalysisResult` containing `HighestLevel`, `Chain`, `Order`, `Levels map[Degree]*LevelResult`, `ETFOverlapUsed`, `Quality`, `HourlyCoverage`, `ConfigHash`, `DataRevision`, `AlgorithmVersion`.

### 3.2 O(N) Causal Series Evaluation (`work/wave/engine.go`)

```go
func EvaluateSeries(bars []RawBar, parentBars []RawBar, cfg Config, degree Degree, symbol, assetType string, lastClosed bool) []BarWaveState
```

Designed for Pine Script `wave.*` built-ins and vectorized/step-by-step Quant Workbench backtesting:
- Runs strictly causally in `O(N)` time (`~3.9 ms` for 10,000 bars, `~38.7 ms` for 100,000 bars on Apple M5) with zero lookahead.
- Consumes `parentBars[pIdx]` ONLY when `parentBars[pIdx].CloseTime <= bar.CloseTime` (and `<= bar.Time` when forming).
- Returns `[]BarWaveState` aligned 1:1 with `bars` (`Ready`, `Direction`, `Phase`, `Confirmed`, `PivotConfirmed`, `Invalidation`, `HasInvalidation`, `Target1..3`, `Fib236..Fib1618`, `ParentDirection`, `Status`).

### 3.3 Low-Level Primitives

- **ATR (`work/wave/atr.go`)**: `WilderATR(bars []Bar, length int) map[string]float64` and streaming `NewATRState(length int)` (`Update(Bar) (float64, bool)`, `Value() (float64, bool)`).
- **Pivot Detection (`work/wave/pivots.go`)**: Batch `Detect(bars []Bar, factor float64, minGap int, atrLen int, seed *Pivot, atrByPeriod map[string]float64) Detection` and streaming `NewPivotDetector(factor float64, minGap int, seed *Pivot)` (`StepClosed(Bar, atr, hasATR) bool`, `Snapshot(forming ...Bar) Detection`).
- **Exchange Calendar & Resampling (`work/wave/calendar.go`)**: `CalendarForSymbol(symbol)`, `LookupCalendar(name)`, `NormalizeBars(raw, hourly, loc)`, `NewMarketBars(...)`, `MarketBars.PriceSlice(level, start, end, closedOnly)`.
- **Rules & Invalidation (`work/wave/rules.go`, `validation.go`)**: `ImpulseViolation`, `ReadCount`, `RootCandidates`, `ChildCandidates`, `ActiveBoundary`, `BoundsFor`, `Crossed`, `CompletedLegsViolation`.
- **Fibonacci & Conditional Scenarios (`work/wave/fibonacci.go`, `scenarios.go`)**: `BuildRuler`, `FibPricePosition`, `LevelRuler`, `Projections`, `DescribeScenarios`, `Waiting`.
