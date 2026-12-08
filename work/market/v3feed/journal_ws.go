package v3feed

import (
	"context"
	"errors"
	"time"
)

type JournalWSStats struct {
	Sessions int
	CommittedRecords int // includes empty pages; a lost ACK does not undo a record
	AcknowledgedPages int // local writes, not proof of server receipt
}

// CaptureWS consumes a bounded batch on an initialized journal, using the
// same transport constraints as Store. All pages, including empty pages,
// are recorded before ACK. No separate mutable checkpoint is updated.
func(j *Journal) CaptureWS(ctx context.Context,c *Client,maxSessions,maxPages int)(JournalFrame,JournalWSStats,error){
	if c==nil{return JournalFrame{},JournalWSStats{},ErrInvalid}
	return j.captureWS(ctx,c,maxSessions,maxPages,250*time.Millisecond,c.dialRevision)
}

func(j *Journal) captureWS(ctx context.Context,c *Client,maxSessions,maxPages int,delay time.Duration,dial revisionDial)(JournalFrame,JournalWSStats,error){
	j.mu.Lock()
	defer j.mu.Unlock()
	var stats JournalWSStats
	if c==nil||c.maxBars!=j.maxBars||maxSessions<1||maxSessions>8||maxPages<1||maxPages>16||delay<=0||dial==nil{return JournalFrame{},stats,ErrInvalid}
	d,r,e:=j.load(ctx)
	if e!=nil{return JournalFrame{},stats,e}
	if len(d.Records)==0{return JournalFrame{},stats,ErrUninitialized}
	if r.frame.State.NeedsResync{return JournalFrame{},stats,ErrResync}
	for stats.Sessions<maxSessions{
		if e=ctx.Err();e!=nil{return JournalFrame{},stats,e}
		if len(d.Records)>=MaxJournalRecords{return JournalFrame{},stats,ErrLimit}
		stats.Sessions++
		session,cancel:=context.WithTimeout(ctx,25*time.Second)
		saveFailed:=false
		e=func()error{
			conn,e:=dial(session,r.frame.State.Checkpoint)
			if e!=nil{return e}
			defer conn.close()
			for stats.AcknowledgedPages<maxPages{
				if session.Err()!=nil{return errReconnect}
				if len(d.Records)>=MaxJournalRecords{return ErrLimit}
				p,e:=conn.receive(session)
				if e!=nil{return e}
				if e=j.commit(session,&d,&r,journalRecord{Kind:"ws_revision_page",Page:&p});e!=nil{
					saveFailed=true
					return e
				}
				stats.CommittedRecords++
				// Reconnect uses the newly committed cursor even on ACK loss.
				if session.Err()!=nil{return errReconnect}
				if e=conn.ack(session,r.frame.State.Checkpoint.Cursor);e!=nil{return e}
				stats.AcknowledgedPages++
			}
			return nil
		}()
		cancel()
		if saveFailed{return JournalFrame{},stats,e}
		if errors.Is(e,ErrResync){
			if err:=j.commit(ctx,&d,&r,journalRecord{Kind:"resync_required"});err!=nil{return JournalFrame{},stats,errors.Join(ErrResync,err)}
			return JournalFrame{},stats,ErrResync
		}
		if ctx.Err()!=nil{return JournalFrame{},stats,ctx.Err()}
		if e==nil{return r.view(),stats,nil}
		if !errors.Is(e,errReconnect){return JournalFrame{},stats,e}
		if stats.Sessions==maxSessions{break}
		timer:=time.NewTimer(delay)
		select{case <-ctx.Done():timer.Stop();return JournalFrame{},stats,ctx.Err();case <-timer.C:}
		delay=min(2*time.Second,delay*2)
	}
	return JournalFrame{},stats,ErrSessionBudget
}
