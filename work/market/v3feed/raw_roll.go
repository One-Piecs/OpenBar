package v3feed

import (
	"context"
	"sort"
	"strconv"
)

const maxRollingRevisionPages=4

// RollRawMinute loads only the newly admitted right-hand interval at a
// pinned snapshot cursor, then replays the old range up to precisely that
// cursor. A prior poll may have consumed events outside its fixed interval;
// the independently pinned tail recovers those rows too. Nothing is adopted
// until both halves agree on the same dataset and event boundary.
//
// The provider cache's outbox is append-only within an epoch, and pinned
// snapshot reads are consistent with the last event of their commit. This
// method relies on that existing Hub contract; it does not prove completeness.
func(c *Client) RollRawMinute(ctx context.Context,prior Checkpoint,want Interval)(Checkpoint,error){
	if e:=prior.validate(c.maxBars);e!=nil{return Checkpoint{},e}
	d:=prior.Dataset
	if d.Period!="1m"||d.Basis!="date-v1"||d.Adjustment!="none"||!want.validFor(d)||want.Start<prior.Interval.Start||want.Start>=prior.Interval.End||want.End<=prior.Interval.End{return Checkpoint{},ErrInvalid}
	tail,e:=c.Load(ctx,d,Interval{Start:prior.Interval.End,End:want.End})
	if e!=nil{return Checkpoint{},e}
	old,_:=parseCursor(d,prior.Cursor,false)
	target,_:=parseCursor(d,tail.Cursor,false)
	if old.db!=target.db||target.event<old.event{return Checkpoint{},ErrResync}

	// Own one private map for all revision pages. The original rows were
	// validated once at entry; every incoming event is validated at the
	// page boundary before application. No intermediate checkpoint escapes.
	rows:=make(map[int64]Observation,len(prior.Bars))
	for _,o:=range prior.Bars{
		if o.Bar.OpenAt>=want.Start{rows[o.Bar.OpenAt]=o}
	}
	work:=Checkpoint{Dataset:d,Interval:Interval{Start:want.Start,End:prior.Interval.End},Cursor:prior.Cursor}
	var lastCommit int64
	for n:=0;work.Cursor!=tail.Cursor;n++{
		if n>=maxRollingRevisionPages{return Checkpoint{},ErrLimit}
		page,e:=c.readRevisionPage(ctx,d,work.Cursor)
		if e!=nil{return Checkpoint{},e}
		page,e=rollingPagePrefix(work,page,tail.Cursor)
		if e!=nil{return Checkpoint{},e}
		for _,ev:=range page.Events{
			o:=ev.Observation
			commit,_:=number(o.CommitID)
			if commit<lastCommit{return Checkpoint{},ErrInvalid}
			lastCommit=commit
			at:=o.Bar.OpenAt
			if at<work.Interval.Start||at>=work.Interval.End{continue}
			if before,exists:=rows[at];!validObservationSuccessor(before,exists,o){return Checkpoint{},ErrInvalid}
			rows[at]=o
			if len(rows)>c.maxBars{return Checkpoint{},ErrLimit}
		}
		work.Cursor=page.Cursor
	}
	if len(rows)+len(tail.Bars)>c.maxBars{return Checkpoint{},ErrLimit}
	work.Interval=want
	work.Bars=make([]Observation,0,len(rows)+len(tail.Bars))
	for _,o:=range rows{work.Bars=append(work.Bars,clone(o))}
	sort.Slice(work.Bars,func(i,j int)bool{return work.Bars[i].Bar.OpenAt<work.Bars[j].Bar.OpenAt})
	for _,o:=range tail.Bars{work.Bars=append(work.Bars,clone(o))}
	if e=work.validate(c.maxBars);e!=nil{return Checkpoint{},e}
	if e=validateRollingOverlap(prior,work);e!=nil{return Checkpoint{},e}
	if e=ctx.Err();e!=nil{return Checkpoint{},e}
	return work,nil
}

// A revision page may include writes after the tail's pinned cursor.
// Validate the complete page's envelope and event ordering, then take
// only a prefix ending at an actually delivered target ID. Never synthesize
// an advancement across an absent ID, or consume a suffix prematurely.
func rollingPagePrefix(prior Checkpoint,p eventPage,targetToken string)(eventPage,error){
	d:=prior.Dataset
	old,ok:=parseCursor(d,prior.Cursor,false)
	target,tok:=parseCursor(d,targetToken,false)
	end,eok:=parseCursor(d,p.Cursor,false)
	if !ok||!tok||!eok||target.db!=old.db||end.db!=old.db||target.event<=old.event||p.Dataset!=d||p.Events==nil||len(p.Events)>pageLimit||(p.More&&len(p.Events)!=pageLimit){return eventPage{},ErrInvalid}
	id:=old.event
	var commit int64
	for _,ev:=range p.Events{
		n,nok:=number(ev.ID)
		r,_:=number(ev.Observation.Revision)
		c,_:=number(ev.Observation.CommitID)
		if !nok||n<=id||!ev.Observation.valid()||c<commit||(ev.Type!="bar.observed"&&ev.Type!="bar.revised")||(ev.Type=="bar.observed")!=(r==1){return eventPage{},ErrInvalid}
		id,commit=n,c
	}
	if end.event!=id||id<=old.event{return eventPage{},ErrResync}
	if end.event<target.event{
		if !p.More{return eventPage{},ErrResync}
		return p,nil
	}
	i:=sort.Search(len(p.Events),func(i int)bool{
		n,_:=number(p.Events[i].ID);return n>=target.event
	})
	if i==len(p.Events)||p.Events[i].ID!=strconv.FormatInt(target.event,10){return eventPage{},ErrResync}
	p.Events=p.Events[:i+1]
	p.Cursor=targetToken
	p.More=false
	return p,nil
}
