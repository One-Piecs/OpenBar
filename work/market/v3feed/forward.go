package v3feed

import (
	"context"
	"encoding/json"
	"errors"
	"math/big"
	"strings"
	"time"
)

// Wire-compatible subset of Hub v3 adjustment at
// 942c24d2cd594e7ce4aa6d3a8d979aa840b91b91.
// Only canonical US/HK/SH/SZ regular 1m, native 1d and boundary-validated 1w/1M date-v1 inputs are admitted.
const MaxFactorRecordBytes = 1 << 20
const maxFactorBands = 4096

var ErrFactors = errors.New("invalid or unavailable V3 forward factor record")

type FactorBand struct {
	Interval Interval `json:"interval"`
	Factor string `json:"factor"`
}
type FactorSet struct {
	Raw Dataset `json:"raw_dataset"`
	Interval Interval `json:"interval"`
	KnownAt int64 `json:"known_at"`
	Source string `json:"factor_source"`
	Evidence string `json:"evidence"`
	Bands []FactorBand `json:"bands"`
}
type FactorRecord struct {
	ID int64 `json:"id"`
	Basis string `json:"basis"`
	RegisteredAt int64 `json:"registered_at"`
	Factors FactorSet `json:"factors"`
}
type ProjectedBar struct {
	Bar Bar
	Raw Observation
	Factor string
	KnownAt int64
}

// ProjectionIdentity excludes cursor-only advancement outside the range.
// FactorRecordSHA256 pins exact trusted bytes including registration metadata.
// InputSHA256 binds the full exact raw dataset/range/observations.
type ProjectionIdentity struct {
	Analysis AnalysisIdentity
	Basis string
	FactorRecordSHA256 string
	InputSHA256 string
}
type ForwardProjection struct {
	Identity ProjectionIdentity
	Dataset Dataset
	Interval Interval
	AsOf int64
	Coverage string
	Bars []ProjectedBar
}

func canonicalDecimal(s string) string {
	s = strings.TrimLeft(s,"0")
	if strings.Contains(s,".") {
		s = strings.TrimRight(strings.TrimRight(s,"0"),".")
	}
	if s=="" || s[0]=='.' {
		s="0"+s
	}
	return s
}
func positiveDecimal(s string) bool {
	return len(s)<=80 && pricePattern.MatchString(s) && canonicalDecimal(s)!="0"
}
func decimalScale(s string) int {
	if i:=strings.IndexByte(s,'.');i>=0{return len(s)-i-1}
	return 0
}
func multiplyDecimal(a,b string)(string,error){
	if !positiveDecimal(a)||!positiveDecimal(b){return "",ErrFactors}
	x,_:=new(big.Rat).SetString(a)
	y,_:=new(big.Rat).SetString(b)
	v:=canonicalDecimal(x.Mul(x,y).FloatString(decimalScale(a)+decimalScale(b)))
	if !positiveDecimal(v){return "",ErrFactors}
	return v,nil
}

func normalizeFactors(f FactorSet)(FactorSet,string,error){
	if !f.Raw.valid() || f.Raw.Basis!="date-v1" ||
		f.Interval.Start<0 || f.Interval.End<=f.Interval.Start || f.KnownAt<f.Interval.End ||
		f.Source=="" || len(f.Source)>64 || f.Evidence=="" || len(f.Evidence)>1024 ||
		len(f.Bands)<1 || len(f.Bands)>maxFactorBands {
		return FactorSet{},"",ErrFactors
	}
	f.Bands=append([]FactorBand(nil),f.Bands...)
	end:=f.Interval.Start
	for i,b:=range f.Bands{
		if b.Interval.Start!=end || b.Interval.End<=end || b.Interval.End>f.Interval.End || !positiveDecimal(b.Factor){
			return FactorSet{},"",ErrFactors
		}
		f.Bands[i].Factor=canonicalDecimal(b.Factor)
		end=b.Interval.End
	}
	if end!=f.Interval.End || f.Bands[len(f.Bands)-1].Factor!="1"{return FactorSet{},"",ErrFactors}
	raw,e:=json.Marshal(f)
	if e!=nil{return FactorSet{},"",e}
	return f,"forward-factor-v1:"+digest(raw),nil
}

func readFactors(raw []byte,pin string)(FactorRecord,error){
	var r FactorRecord
	if len(raw)==0 || len(raw)>MaxFactorRecordBytes || !hexID(pin,32) || digest(raw)!=pin || !decodeWire(raw,&r){
		return FactorRecord{},ErrFactors
	}
	f,basis,e:=normalizeFactors(r.Factors)
	if e!=nil || r.ID<=0 || r.Basis!=basis || r.RegisteredAt<f.KnownAt {
		return FactorRecord{},ErrFactors
	}
	r.Factors=f
	return r,nil
}

// projectForward is intentionally not exported as a historical analysis API.
// The Store only calls it for its currently admitted durable state, at a
// locally sampled evaluation cutoff. Hub receipt time is not OpenBar receipt
// time, and a current checkpoint cannot establish historical availability.
func projectForward(s State,raw []byte,pin string,asOf int64)(ForwardProjection,error){
	key,ok:=s.AnalysisIdentity()
	p:=s.Checkpoint
	if !ok || p.validate(10000)!=nil || asOf<=0{return ForwardProjection{},ErrFactors}
	r,e:=readFactors(raw,pin)
	if e!=nil{return ForwardProjection{},e}
	f:=r.Factors
	if p.Dataset!=f.Raw || p.Interval.Start<f.Interval.Start || p.Interval.End>f.Interval.End || r.RegisteredAt>asOf{
		return ForwardProjection{},ErrFactors
	}
	input,e:=json.Marshal(struct{
		Dataset Dataset
		Interval Interval
		Bars []Observation
	}{p.Dataset,p.Interval,p.Bars})
	if e!=nil{return ForwardProjection{},e}
	d:=p.Dataset
	d.Adjustment,d.Basis="forward",r.Basis
	v:=ForwardProjection{Identity:ProjectionIdentity{key,r.Basis,pin,digest(input)},Dataset:d,Interval:p.Interval,AsOf:asOf,Coverage:"unknown",Bars:make([]ProjectedBar,0,len(p.Bars))}
	j:=0
	var prevClose int64
	for _,o:=range p.Bars{
		at:=o.Bar.OpenAt
		if o.ReceivedAt<at || o.ReceivedAt>asOf{return ForwardProjection{},ErrFactors}
		for at>=f.Bands[j].Interval.End{j++}
		band:=f.Bands[j]
		if longPeriod(p.Dataset.Period){
			if o.Bar.CloseAt==nil||*o.Bar.CloseAt>o.ReceivedAt||at<prevClose{return ForwardProjection{},ErrFactors}
			prevClose=*o.Bar.CloseAt
		}
		if o.Bar.CloseAt!=nil && *o.Bar.CloseAt>band.Interval.End{return ForwardProjection{},ErrFactors}
		// Unknown boundary remains unknown. No inferred close or finality.
		o=clone(o)
		b:=clone(o).Bar
		b.Confirmed=nil
		for _,price:=range []*string{&b.Open,&b.High,&b.Low,&b.Close}{
			*price,e=multiplyDecimal(*price,band.Factor)
			if e!=nil{return ForwardProjection{},e}
		}
		v.Bars=append(v.Bars,ProjectedBar{b,o,band.Factor,max(r.RegisteredAt,o.ReceivedAt)})
	}
	return v,nil
}

// SelectForward selects an independently pinned, trusted Hub registry record.
// This is explicit owner selection, not automatic factor discovery or proof of
// factor correctness. Any failed selection clears the previous projection.
// The caller must invalidate existing UI results on selection/failure.
func (s *Store) SelectForward(ctx context.Context,raw []byte,pin string)(ForwardProjection,error){
	s.mu.Lock()
	defer s.mu.Unlock()
	s.projection=ProjectionIdentity{}
	if !s.ready{return ForwardProjection{},ErrStaleAnalysis}
	v,exists,e:=s.load(ctx)
	if e!=nil{s.ready=false;return ForwardProjection{},e}
	if !exists{return ForwardProjection{},ErrCheckpoint}
	out,e:=projectForward(v,raw,pin,time.Now().UnixMilli())
	if e!=nil{return ForwardProjection{},e}
	if e=ctx.Err();e!=nil{return ForwardProjection{},e}
	s.projection=out.Identity
	return out,nil
}

// PublishForwardIfCurrent requires both the selected factor/input identity and
// current raw generation. The callback must publish synchronously and must not
// reenter Store. Engine config/build binding remains the caller's duty.
func (s *Store) PublishForwardIfCurrent(ctx context.Context,want ProjectionIdentity,publish func()error)error{
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.ready || publish==nil || want!=(s.projection) || want.Basis==""{
		return ErrStaleAnalysis
	}
	v,exists,e:=s.load(ctx)
	if e!=nil{s.ready=false;return e}
	key,ok:=v.AnalysisIdentity()
	if !exists || !ok || key!=want.Analysis{return ErrStaleAnalysis}
	return publish()
}

// ValidateForwardRecord is a no-I/O preflight for explicit current consumers.
// It does not establish factor authority or availability of any raw rows.
// Selection revalidates the same record against the committed checkpoint.
func ValidateForwardRecord(raw []byte, pin string, dataset Dataset, interval Interval, now time.Time) error {
	r, err := readFactors(raw, pin)
	if err != nil {
		return err
	}
	if !interval.valid() || r.Factors.Raw != dataset ||
		interval.Start < r.Factors.Interval.Start || interval.End > r.Factors.Interval.End ||
		r.RegisteredAt > now.UnixMilli() {
		return ErrFactors
	}
	return nil
}

// ResolveForwardInput derives only omitted fields from a validated, pinned
// factor record. Explicit caller identity/range restrictions cannot be widened.
// Default interval is the last seven days of factor coverage, not wall time.
func ResolveForwardInput(raw []byte, pin string, d Dataset, start, end *int64, now time.Time) (Dataset, Interval, error) {
	r, err := readFactors(raw, pin)
	if err != nil {
		return Dataset{}, Interval{}, err
	}
	if d.Symbol == "" {
		d.Symbol = r.Factors.Raw.Symbol
	}
	if d.Scope == "" {
		d.Scope = r.Factors.Raw.Scope
	}
	i := r.Factors.Interval
	if end != nil {
		i.End = *end
	}
	if start != nil {
		i.Start = *start
	} else if i.End >= 7*24*60*60*1000 {
		i.Start = max(i.Start, i.End-7*24*60*60*1000)
	}
	if !i.validFor(d) || d != r.Factors.Raw || i.Start < r.Factors.Interval.Start ||
		i.End > r.Factors.Interval.End || r.RegisteredAt > now.UnixMilli() {
		return Dataset{}, Interval{}, ErrFactors
	}
	return d, i, nil
}

// ProjectSnapshot computes an ephemeral pinned projection without persistence.
func ProjectSnapshot(ctx context.Context,p Checkpoint,raw []byte,pin string,now time.Time)(ForwardProjection,error){
	if e:=ctx.Err();e!=nil{return ForwardProjection{},e}
	epoch,e:=newEpoch()
	if e!=nil{return ForwardProjection{},e}
	out,e:=projectForward(State{Epoch:epoch,Generation:1,Checkpoint:p},raw,pin,now.UnixMilli())
	if e!=nil{return ForwardProjection{},e}
	if e=ctx.Err();e!=nil{return ForwardProjection{},e}
	return out,nil
}

// ResolveForwardWindow selects a bounded suffix of the exact registered
// factor record. It never extrapolates factor coverage or moves the end
// to the wall clock. Existing preview/workspace defaults are unchanged.
func ResolveForwardWindow(raw []byte,pin string,d Dataset,days int,now time.Time)(Dataset,Interval,error){
	maxDays:=31
	if d.Period=="1d"||longPeriod(d.Period){maxDays=730}
	if days<1||days>maxDays{return Dataset{},Interval{},ErrFactors}
	r,e:=readFactors(raw,pin)
	if e!=nil{return Dataset{},Interval{},e}
	end:=r.Factors.Interval.End
	start:=max(r.Factors.Interval.Start,end-int64(days)*24*60*60*1000)
	return ResolveForwardInput(raw,pin,d,&start,&end,now)
}
