package market

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

var ErrResearchUnavailable = errors.New("offline research feed: unsupported or unavailable")
var ErrResearchBundle = errors.New("offline research feed: invalid bundle or pin")

const maxResearchBundle = 8 << 20

// ResearchFeedPin must come from the trusted local export, not from the file
// being checked. SHA256 binds exact file bytes; it is not a signature.
type ResearchFeedPin struct {
	SHA256, SnapshotID, Symbol, Scope, Basis string
}

type researchDataset struct {
	Symbol, Period, Session, Adjustment, Source, Scope, Basis string
}
type researchInterval struct {
	Start int64 `json:"start_at"`
	End   int64 `json:"end_at"`
}
type researchBar struct {
	OpenAt                 int64  `json:"open_at"`
	CloseAt                *int64 `json:"close_at"`
	Open, High, Low, Close string
	Volume                 int64
	Confirmed              *bool
}
type researchObservation struct {
	Bar        researchBar
	ReceivedAt int64 `json:"received_at"`
	Revision   int64
	CommitID   int64 `json:"commit_id"`
}
type researchRow struct {
	Bar     researchBar
	Origin  researchObservation
	KnownAt int64 `json:"known_at"`
}
type researchBundle struct {
	Version    int
	SnapshotID string `json:"snapshot_id"`
	InputID    string `json:"input_id"`
	Dataset    researchDataset
	Interval   researchInterval
	AsOf       int64 `json:"as_of"`
	SavedAt    int64 `json:"saved_at"`
	Coverage   string
	VolumeUnit string `json:"volume_unit"`
	Rows       []researchRow
}

// ResearchFeed is an opt-in, immutable chart display feed. It does not start
// an owner, fetch missing history, produce live signals, or imply coverage.
// Klines slices by open label, not by the causal availability of each bar.
// Do not install it as the normal live Feed or use it for historical signals.
type ResearchFeed struct {
	pin    ResearchFeedPin
	bundle researchBundle
	bars   []Bar
	raw    []byte
}

var _ Feed = (*ResearchFeed)(nil)

func researchHex(s string) bool {
	b, err := hex.DecodeString(s)
	return err == nil && len(b) == 32 && hex.EncodeToString(b) == s
}

var researchDecimal = regexp.MustCompile(`^[0-9]+(\.[0-9]+)?$`)

func researchPrices(b researchBar) ([4]float64, bool) {
	var out [4]float64
	var exact [4]*big.Rat
	for i, s := range []string{b.Open, b.High, b.Low, b.Close} {
		if len(s) > 80 || !researchDecimal.MatchString(s) {
			return out, false
		}
		v, ok := new(big.Rat).SetString(s)
		if !ok || v.Sign() <= 0 {
			return out, false
		}
		f, err := strconv.ParseFloat(s, 64)
		if err != nil || f <= 0 {
			return out, false
		}
		exact[i], out[i] = v, f
	}
	return out, exact[1].Cmp(exact[0]) >= 0 && exact[1].Cmp(exact[3]) >= 0 && exact[2].Cmp(exact[0]) <= 0 && exact[2].Cmp(exact[3]) <= 0
}

// NewResearchFeed only admits the explicit forward-adjusted US/HK 1m display
// contract. asOf is the caller's evaluation cutoff, not the chart's end label.
func NewResearchFeed(raw []byte, pin ResearchFeedPin, asOf time.Time) (*ResearchFeed, error) {
	if len(raw) == 0 || len(raw) > maxResearchBundle || !researchHex(pin.SHA256) || !researchHex(pin.SnapshotID) {
		return nil, ErrResearchBundle
	}
	h := sha256.Sum256(raw)
	if hex.EncodeToString(h[:]) != pin.SHA256 {
		return nil, ErrResearchBundle
	}
	var v researchBundle
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&v) != nil || dec.Decode(new(any)) != io.EOF {
		return nil, ErrResearchBundle
	}
	d := v.Dataset
	symbol, ok := hubSymbol(pin.Symbol)
	factor := strings.HasPrefix(d.Basis, "forward-factor-v1:")
	provider := strings.HasPrefix(d.Basis, "provider-forward-v1:")
	_, suffix, _ := strings.Cut(d.Basis, ":")
	if v.Version != 1 || v.SnapshotID != pin.SnapshotID || !researchHex(v.InputID) || !ok || symbol != d.Symbol || (!strings.HasSuffix(symbol, ".US") && !strings.HasSuffix(symbol, ".HK")) || d.Source != "longbridge" || d.Period != "1m" || d.Session != "regular" || d.Adjustment != "forward" || d.Scope == "" || len(d.Scope) > 128 || d.Scope != pin.Scope || d.Basis != pin.Basis || (!factor && !provider) || !researchHex(suffix) || v.Coverage != "unknown" || v.VolumeUnit != "provider_raw" || v.Interval.Start < 0 || v.Interval.End <= v.Interval.Start || v.AsOf < v.Interval.End || v.SavedAt < v.AsOf || v.SavedAt > asOf.UnixMilli() || v.Rows == nil || len(v.Rows) > 10000 {
		return nil, ErrResearchBundle
	}
	bars := make([]Bar, 0, len(v.Rows))
	var prev int64
	for _, row := range v.Rows {
		b, o := row.Bar, row.Origin
		p, valid := researchPrices(b)
		_, originValid := researchPrices(o.Bar)
		if !valid || !originValid || b.OpenAt <= prev || b.OpenAt < v.Interval.Start || b.OpenAt >= v.Interval.End || b.OpenAt != o.Bar.OpenAt || b.Volume < 0 || b.Volume > 9007199254740991 || b.Volume != o.Bar.Volume || b.Confirmed != nil || o.ReceivedAt < b.OpenAt || row.KnownAt < o.ReceivedAt || row.KnownAt > v.AsOf || (factor && (o.Revision <= 0 || o.CommitID <= 0)) || (provider && (o.Revision != 0 || o.CommitID != 0)) {
			return nil, ErrResearchBundle
		}
		if (b.CloseAt == nil) != (o.Bar.CloseAt == nil) || (b.CloseAt != nil && (*b.CloseAt <= b.OpenAt || *b.CloseAt != *o.Bar.CloseAt)) {
			return nil, ErrResearchBundle
		}
		if o.Bar.Confirmed != nil && *o.Bar.Confirmed && (o.Bar.CloseAt == nil || *o.Bar.CloseAt > o.ReceivedAt) {
			return nil, ErrResearchBundle
		}
		bars = append(bars, Bar{T: b.OpenAt, O: p[0], H: p[1], L: p[2], C: p[3], V: float64(b.Volume), Finality: FinalityUnknown})
		prev = b.OpenAt
	}
	return &ResearchFeed{pin: pin, bundle: v, bars: bars, raw: bytes.Clone(raw)}, nil
}

func (f *ResearchFeed) FeedSource() string  { return "Longbridge V3 offline research" }
func (f *ResearchFeed) BundleBytes() []byte { return bytes.Clone(f.raw) }
func (f *ResearchFeed) Klines(ctx context.Context, symbol, interval string, end int64, limit int) ([]Bar, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	w := f.bundle.Interval
	if symbol != f.pin.Symbol || interval != "1m" || end < 0 || (end != 0 && (end < w.Start || end >= w.End)) || limit > 10000 {
		return nil, ErrResearchUnavailable
	}
	if limit <= 0 {
		return []Bar{}, nil
	}
	n := len(f.bars)
	if end != 0 {
		n = sort.Search(n, func(i int) bool { return f.bars[i].T > end })
	}
	return append([]Bar{}, f.bars[max(0, n-limit):n]...), nil
}
func (f *ResearchFeed) Stream(context.Context, string, string, func(Bar, bool, int64)) error {
	return ErrResearchUnavailable
}
func (f *ResearchFeed) Symbols(context.Context, ...string) ([]Symbol, error) {
	return nil, ErrResearchUnavailable
}
func (f *ResearchFeed) Watch(context.Context, []string, func(Ticker)) error {
	return ErrResearchUnavailable
}
