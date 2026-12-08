package v3feed

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const MaxJournalBytes = 32 << 20
const MaxJournalRecords = 128
const journalName = "v3-causal-journal-v1.json"

var ErrJournal = errors.New("invalid V3 causal journal")

// Journal is an opt-in HTTP/WebSocket consumer, separate from Store. Its file is
// the sole durable cursor authority for this capture. It cannot be seeded from
// a mutable checkpoint or reconstruct observations before the first snapshot.
// One trusted owner must exclusively control the directory.
type Journal struct {
	mu sync.Mutex
	path string
	dataset Dataset
	interval Interval
	maxBars int
	now func() time.Time
}

type journalRecord struct {
	Kind string `json:"kind"`
	ObservedAt int64 `json:"observed_at"`
	Snapshot *Checkpoint `json:"snapshot,omitempty"`
	Page *eventPage `json:"page,omitempty"`
	Factor []byte `json:"factor,omitempty"`
	Pin string `json:"factor_sha256,omitempty"`
}

type journalData struct {
	Epoch string `json:"epoch"`
	Dataset Dataset `json:"dataset"`
	Interval Interval `json:"interval"`
	MaxBars int `json:"max_bars"`
	Records []journalRecord `json:"records"`
}

type journalEnvelope struct {
	Version int `json:"version"`
	SHA256 string `json:"sha256"`
	Payload json.RawMessage `json:"payload"`
}

// JournalFrame is a retrospective view at a recorded logical boundary, not a
// historical trading signal or proof of market coverage. ObservedAt is sampled
// after receipt and before validation/file adoption, not a durable commit clock.
// Sequence (one-based) is the ordering authority, even for same-ms records.
type JournalFrame struct {
	Sequence int
	ObservedAt int64
	Kind string
	State State
	More bool
	Projection *ForwardProjection
}

type journalReplay struct {
	frame JournalFrame
	factor []byte
	pin string
}

func OpenJournal(dir string,d Dataset,i Interval,maxBars int)(*Journal,error){
	if dir==""||!d.valid()||!i.valid()||maxBars<1||maxBars>10000{return nil,ErrInvalid}
	abs,e:=filepath.Abs(dir)
	if e!=nil{return nil,e}
	st,e:=os.Lstat(abs)
	if e!=nil{return nil,e}
	if !st.IsDir(){return nil,ErrJournal}
	// Refuse accidental mixing with the ordinary latest-only checkpoint.
	if _,e=os.Lstat(filepath.Join(abs,checkpointName));e==nil{return nil,ErrJournal}else if !errors.Is(e,os.ErrNotExist){return nil,e}
	return &Journal{path:filepath.Join(abs,journalName),dataset:d,interval:i,maxBars:maxBars,now:time.Now},nil
}

func readJournalFile(path string)([]byte,error){
	st,e:=os.Lstat(path)
	if e!=nil{return nil,e}
	if !st.Mode().IsRegular()||st.Size()<=0||st.Size()>MaxJournalBytes{return nil,ErrJournal}
	f,e:=os.Open(path)
	if e!=nil{return nil,e}
	defer f.Close()
	st,e=f.Stat()
	if e!=nil{return nil,e}
	if !st.Mode().IsRegular()||st.Size()<=0||st.Size()>MaxJournalBytes{return nil,ErrJournal}
	raw,e:=io.ReadAll(io.LimitReader(f,MaxJournalBytes+1))
	if e!=nil{return nil,e}
	if len(raw)>MaxJournalBytes{return nil,ErrLimit}
	return raw,nil
}

func decodeJournal(raw []byte)(journalData,error){
	var d journalData
	var env journalEnvelope
	if len(raw)==0||len(raw)>MaxJournalBytes||!decodeExact(raw,&env)||env.Version!=1||digest(env.Payload)!=env.SHA256||!decodeExact(env.Payload,&d)||
		!hexID(d.Epoch,16)||!d.Dataset.valid()||!d.Interval.valid()||d.MaxBars<1||d.MaxBars>10000||len(d.Records)<1||len(d.Records)>MaxJournalRecords{return journalData{},ErrJournal}
	return d,nil
}

func observedBy(o Observation,at int64)bool{
	return o.ReceivedAt>=o.Bar.OpenAt&&o.ReceivedAt<=at
}

func (r *journalReplay) apply(d journalData,rec journalRecord,seq int)error{
	f:=&r.frame
	if rec.ObservedAt<=0||rec.ObservedAt<f.ObservedAt||seq!=f.Sequence+1{return ErrJournal}
	s:=f.State
	switch rec.Kind{
	case "snapshot":
		if rec.Snapshot==nil||rec.Page!=nil||len(rec.Factor)!=0||rec.Pin!=""{return ErrJournal}
		p:=*rec.Snapshot
		if p.Dataset!=d.Dataset||p.Interval!=d.Interval||p.validate(d.MaxBars)!=nil{return ErrJournal}
		for _,o:=range p.Bars{if !observedBy(o,rec.ObservedAt){return ErrJournal}}
		if seq==1{s.Epoch=d.Epoch;s.Generation=1}else if e:=advance(&s);e!=nil{return e}
		s.Checkpoint,s.NeedsResync=p,false
		r.factor,r.pin=nil,""
		f.More=false
	case "revision_page", "ws_revision_page":
		if seq==1||s.NeedsResync||rec.Snapshot!=nil||rec.Page==nil||len(rec.Factor)!=0||rec.Pin!=""{return ErrJournal}
		for _,e:=range rec.Page.Events{if !observedBy(e.Observation,rec.ObservedAt){return ErrJournal}}
		c:=Client{maxBars:d.MaxBars}
		limit:=pageLimit
		if rec.Kind=="ws_revision_page"{limit=wsPageLimit}
		u,e:=c.applyLimit(s.Checkpoint,*rec.Page,limit)
		if e!=nil{return e}
		s.Checkpoint=u.Checkpoint
		if u.Invalidate{if e=advance(&s);e!=nil{return e}}
		f.More=u.More
	case "factor_selected":
		if seq==1||s.NeedsResync||rec.Snapshot!=nil||rec.Page!=nil||len(rec.Factor)==0||rec.Pin==""{return ErrJournal}
		if _,e:=projectForward(s,rec.Factor,rec.Pin,rec.ObservedAt);e!=nil{return e}
		r.factor,r.pin=rec.Factor,rec.Pin
	case "resync_required":
		if seq==1||s.NeedsResync||rec.Snapshot!=nil||rec.Page!=nil||len(rec.Factor)!=0||rec.Pin!=""{return ErrJournal}
		if e:=advance(&s);e!=nil{return e}
		s.NeedsResync=true
		r.factor,r.pin=nil,""
		f.More=false
	default:return ErrJournal
	}
	f.Sequence,f.ObservedAt,f.Kind,f.State=seq,rec.ObservedAt,rec.Kind,s
	f.Projection=nil
	return nil
}

func (r journalReplay) view()JournalFrame{
	f:=r.frame
	if len(r.factor)>0&&!f.State.NeedsResync{
		if p,e:=projectForward(f.State,r.factor,r.pin,f.ObservedAt);e==nil{
			// Conservative whole-frame local receipt bound. Do not expose Hub
			// receipt as OpenBar historical availability.
			for i:=range p.Bars{p.Bars[i].KnownAt=f.ObservedAt}
			f.Projection=&p
		}
	}
	return f
}

// ReplayJournal validates the entire exact pinned transcript before returning
// one logical step. A later page cannot modify the earlier returned frame.
// sequence==0 selects the final step; no wall-clock as-of API is provided.
func ReplayJournal(ctx context.Context,raw []byte,pin string,sequence int)(JournalFrame,error){
	if !hexID(pin,32)||digest(raw)!=pin{return JournalFrame{},ErrJournal}
	d,e:=decodeJournal(raw)
	if e!=nil{return JournalFrame{},e}
	if sequence==0{sequence=len(d.Records)}
	if sequence<1||sequence>len(d.Records){return JournalFrame{},ErrJournal}
	var r journalReplay
	var out JournalFrame
	for i,rec:=range d.Records{
		if e=ctx.Err();e!=nil{return JournalFrame{},e}
		if e=r.apply(d,rec,i+1);e!=nil{return JournalFrame{},e}
		if i+1==sequence{out=r.view()}
	}
	return out,ctx.Err()
}

func (j *Journal) load(ctx context.Context)(journalData,journalReplay,error){
	var r journalReplay
	if e:=ctx.Err();e!=nil{return journalData{},r,e}
	raw,e:=readJournalFile(j.path)
	if errors.Is(e,os.ErrNotExist){return journalData{Dataset:j.dataset,Interval:j.interval,MaxBars:j.maxBars},r,nil}
	if e!=nil{return journalData{},r,e}
	d,e:=decodeJournal(raw)
	if e!=nil||d.Dataset!=j.dataset||d.Interval!=j.interval||d.MaxBars!=j.maxBars{return journalData{},r,ErrJournal}
	for i,rec:=range d.Records{
		if e=ctx.Err();e!=nil{return journalData{},r,e}
		if e=r.apply(d,rec,i+1);e!=nil{return journalData{},r,e}
	}
	return d,r,nil
}

func (j *Journal) append(ctx context.Context,d journalData,r journalReplay,rec journalRecord)(JournalFrame,error){
	if e:=j.commit(ctx,&d,&r,rec);e!=nil{return JournalFrame{},e}
	return r.view(),nil
}

// commit adopts the full page and cursor before any ACK. A failed commit
// leaves the caller's logical replay state unchanged.
func (j *Journal) commit(ctx context.Context,data *journalData,replay *journalReplay,rec journalRecord)error{
	d,r:=*data,*replay
	if len(d.Records)>=MaxJournalRecords{return ErrLimit}
	rec.ObservedAt=j.now().UnixMilli()
	if e:=r.apply(d,rec,len(d.Records)+1);e!=nil{return e}
	d.Records=append(d.Records,rec)
	payload,e:=json.Marshal(d)
	if e!=nil{return e}
	raw,e:=json.Marshal(journalEnvelope{1,digest(payload),payload})
	if e!=nil{return e}
	if len(raw)>MaxJournalBytes{return ErrLimit}
	if e=ctx.Err();e!=nil{return e}
	if st,e:=os.Lstat(j.path);e==nil&&!st.Mode().IsRegular(){return ErrJournal}else if e!=nil&&!errors.Is(e,os.ErrNotExist){return e}
	f,e:=os.CreateTemp(filepath.Dir(j.path),".v3-journal-*")
	if e!=nil{return e}
	defer os.Remove(f.Name())
	defer f.Close()
	if _,e=f.Write(raw);e!=nil{return e}
	if e=f.Sync();e!=nil{return e}
	if e=f.Close();e!=nil{return e}
	if e=ctx.Err();e!=nil{return e}
	if e=os.Rename(f.Name(),j.path);e!=nil{return e}
	*data,*replay=d,r
	return nil
}

// CaptureHTTP logs a complete snapshot or exactly one validated revision page.
// On a cursor expiry it commits a gap marker before returning ErrResync.
// Replacement is explicit, clears factors, and never fills the missing past.
func (j *Journal) CaptureHTTP(ctx context.Context,c *Client,replace bool)(JournalFrame,error){
	j.mu.Lock()
	defer j.mu.Unlock()
	if c==nil||c.maxBars!=j.maxBars{return JournalFrame{},ErrInvalid}
	d,r,e:=j.load(ctx)
	if e!=nil{return JournalFrame{},e}
	if len(d.Records)>=MaxJournalRecords{return JournalFrame{},ErrLimit}
	if len(d.Records)==0||replace{
		p,e:=c.Load(ctx,j.dataset,j.interval)
		if e!=nil{return JournalFrame{},e}
		if d.Epoch==""{d.Epoch,e=newEpoch();if e!=nil{return JournalFrame{},e}}
		return j.append(ctx,d,r,journalRecord{Kind:"snapshot",Snapshot:&p})
	}
	if r.frame.State.NeedsResync{return JournalFrame{},ErrResync}
	p,e:=c.pollPage(ctx,r.frame.State.Checkpoint)
	if errors.Is(e,ErrResync){
		_,e=j.append(ctx,d,r,journalRecord{Kind:"resync_required"})
		if e!=nil{return JournalFrame{},errors.Join(ErrResync,e)}
		return JournalFrame{},ErrResync
	}
	if e!=nil{return JournalFrame{},e}
	return j.append(ctx,d,r,journalRecord{Kind:"revision_page",Page:&p})
}

// SelectFactor records explicit local admission of a pinned trusted record.
// No factor can be used in frames before this selection, even when its Hub
// registration timestamp is old.
func(j *Journal) SelectFactor(ctx context.Context,raw []byte,pin string)(JournalFrame,error){
	j.mu.Lock()
	defer j.mu.Unlock()
	d,r,e:=j.load(ctx)
	if e!=nil{return JournalFrame{},e}
	if len(d.Records)==0||r.frame.State.NeedsResync{return JournalFrame{},ErrJournal}
	if len(raw)==0||len(raw)>MaxFactorRecordBytes{return JournalFrame{},ErrFactors}
	return j.append(ctx,d,r,journalRecord{Kind:"factor_selected",Factor:append([]byte(nil),raw...),Pin:pin})
}

// Export returns exact validated bytes and their content digest. It never
// exposes a partial journal. An external trusted pin is required for replay;
// the digest is not a signature or proof that a capture was complete.
func(j *Journal) Export(ctx context.Context)([]byte,string,error){
	j.mu.Lock()
	defer j.mu.Unlock()
	d,_,e:=j.load(ctx)
	if e!=nil{return nil,"",e}
	if len(d.Records)==0{return nil,"",ErrJournal}
	raw,e:=readJournalFile(j.path)
	if e!=nil{return nil,"",e}
	return raw,digest(raw),ctx.Err()
}

// JournalSpec is the fixed capture identity; it cannot be widened on resume.
type JournalSpec struct {
	Dataset Dataset
	Interval Interval
	MaxBars int
}

// ResumeJournal validates an existing journal and recovers its fixed identity.
func ResumeJournal(ctx context.Context,dir string)(*Journal,JournalSpec,error){
	if dir==""{return nil,JournalSpec{},ErrInvalid}
	if e:=ctx.Err();e!=nil{return nil,JournalSpec{},e}
	raw,e:=readJournalFile(filepath.Join(dir,journalName))
	if e!=nil{return nil,JournalSpec{},e}
	d,e:=decodeJournal(raw)
	if e!=nil{return nil,JournalSpec{},e}
	j,e:=OpenJournal(dir,d.Dataset,d.Interval,d.MaxBars)
	if e!=nil{return nil,JournalSpec{},e}
	loaded,_,e:=j.load(ctx)
	if e!=nil{return nil,JournalSpec{},e}
	if len(loaded.Records)==0{return nil,JournalSpec{},ErrJournal}
	return j,JournalSpec{d.Dataset,d.Interval,d.MaxBars},nil
}

// JournalBoundary is timeline metadata, not a publishable analysis. FactorPin
// describes the last admitted factor; projection may still be unavailable.
type JournalBoundary struct {
	Sequence int
	ObservedAt int64
	Kind string
	Generation uint64
	Cursor string
	NeedsResync bool
	More bool
	RawBarCount int
	FactorPin string
}

// JournalTimeline verifies the entire exact pinned transcript, keeping only
// bounded metadata for navigation. It does not compute native geometry.
func JournalTimeline(ctx context.Context,raw []byte,pin string)([]JournalBoundary,error){
	if !hexID(pin,32)||digest(raw)!=pin{return nil,ErrJournal}
	d,e:=decodeJournal(raw)
	if e!=nil{return nil,e}
	var r journalReplay
	out:=make([]JournalBoundary,0,len(d.Records))
	for i,rec:=range d.Records{
		if e=ctx.Err();e!=nil{return nil,e}
		if e=r.apply(d,rec,i+1);e!=nil{return nil,e}
		f:=r.frame
		out=append(out,JournalBoundary{f.Sequence,f.ObservedAt,f.Kind,f.State.Generation,f.State.Checkpoint.Cursor,f.State.NeedsResync,f.More,len(f.State.Checkpoint.Bars),r.pin})
	}
	if e=ctx.Err();e!=nil{return nil,e}
	return out,nil
}

// ReadJournalSnapshot takes a single bounded read of a published file. It
// creates no lock/file and returns only validated exact bytes from that read.
// A concurrent writer may make this read fail on a particular filesystem;
// it never stitches together multiple reads or promises the latest sequence.
func ReadJournalSnapshot(ctx context.Context,dir string)(JournalSpec,JournalFrame,[]byte,string,error){
	if dir==""{return JournalSpec{},JournalFrame{},nil,"",ErrInvalid}
	if e:=ctx.Err();e!=nil{return JournalSpec{},JournalFrame{},nil,"",e}
	st,e:=os.Lstat(dir)
	if e!=nil{return JournalSpec{},JournalFrame{},nil,"",e}
	if !st.IsDir(){return JournalSpec{},JournalFrame{},nil,"",ErrJournal}
	raw,e:=readJournalFile(filepath.Join(dir,journalName))
	if e!=nil{return JournalSpec{},JournalFrame{},nil,"",e}
	d,e:=decodeJournal(raw)
	if e!=nil{return JournalSpec{},JournalFrame{},nil,"",e}
	if _,e=OpenJournal(dir,d.Dataset,d.Interval,d.MaxBars);e!=nil{return JournalSpec{},JournalFrame{},nil,"",e}
	pin:=digest(raw)
	f,e:=ReplayJournal(ctx,raw,pin,0)
	if e!=nil{return JournalSpec{},JournalFrame{},nil,"",e}
	return JournalSpec{d.Dataset,d.Interval,d.MaxBars},f,raw,pin,nil
}
