package v3feed

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/coder/websocket"
)

const revisionProtocol = "lbh.revisions.v1"
const wsPageLimit = 128

var ErrSessionBudget = errors.New("V3 revision session budget exhausted")
var ErrUninitialized = errors.New("V3 checkpoint requires initial snapshot")
var errReconnect = errors.New("V3 revision transport interrupted")

type revisionMessage struct {
	Type string `json:"type"`
	Page *eventPage `json:"page,omitempty"`
	Error string `json:"error,omitempty"`
}

type revisionConnection interface {
	receive(context.Context) (eventPage, error)
	ack(context.Context, string) error
	close()
}

type revisionDial func(context.Context, Checkpoint) (revisionConnection, error)

type socketRevision struct {
	conn *websocket.Conn
}

func (c *Client) dialRevision(ctx context.Context, p Checkpoint) (revisionConnection, error) {
	q := query(p.Dataset)
	q.Del("limit")
	q.Set("cursor", p.Cursor)
	address := "ws" + strings.TrimPrefix(c.base, "http") + "/v3/revision-ws?" + q.Encode()
	handshake, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	conn, resp, err := websocket.Dial(handshake, address, &websocket.DialOptions{
		HTTPClient: c.http,
		HTTPHeader: http.Header{"Authorization": {"Bearer " + c.token}},
		Subprotocols: []string{revisionProtocol},
	})
	if err != nil {
		if resp != nil {
			if resp.Body != nil {
				_ = resp.Body.Close()
			}
			switch resp.StatusCode {
			case 409:
				return nil, ErrResync
			case 429, 503:
				return nil, errReconnect
			default:
				return nil, fmt.Errorf("V3 revision WebSocket HTTP status %d", resp.StatusCode)
			}
		}
		return nil, errReconnect
	}
	if conn.Subprotocol() != revisionProtocol {
		_ = conn.CloseNow()
		return nil, ErrInvalid
	}
	conn.SetReadLimit(maxBody)
	return &socketRevision{conn}, nil
}

func (s *socketRevision) receive(ctx context.Context) (eventPage, error) {
	read, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	kind, raw, err := s.conn.Read(read)
	if err != nil {
		if websocket.CloseStatus(err) == websocket.StatusMessageTooBig {
			return eventPage{}, ErrLimit
		}
		return eventPage{}, errReconnect
	}
	if kind != websocket.MessageText || len(raw) > maxBody {
		return eventPage{}, ErrInvalid
	}
	var m revisionMessage
	if !decodeWire(raw, &m) {
		return eventPage{}, ErrInvalid
	}
	switch m.Type {
	case "revisions":
		if m.Page != nil && m.Error == "" {
			return *m.Page, nil
		}
	case "error":
		if m.Page == nil {
			switch m.Error {
			case "resync_required", "cursor_unavailable":
				return eventPage{}, ErrResync
			case "cursor_read_failed":
				return eventPage{}, errReconnect
			}
		}
	}
	return eventPage{}, ErrInvalid
}

func (s *socketRevision) ack(ctx context.Context, cursor string) error {
	write, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if err := s.conn.Write(write, websocket.MessageText, []byte(cursor)); err != nil {
		return errReconnect
	}
	return nil
}

func (s *socketRevision) close() { _ = s.conn.CloseNow() }

type WSStats struct {
	Sessions int
	CommittedPages int // changed-cursor pages successfully saved, including ACK failures
	AcknowledgedPages int // successful local ACK writes, not server durable receipt
}

// ConsumeWS runs a bounded batch on an already initialized Store. It uses the
// same mutex as Step and publication; no analysis is published mid-batch.
// On error no publishable state is returned, although some pages may already
// be saved. A later invocation resumes the saved cursor. Only transport
// interruptions are retried. Cursor expiry requires explicit Step replacement.
func (s *Store) ConsumeWS(ctx context.Context, c *Client, maxSessions, maxPages int) (StepResult, WSStats, error) {
	if c == nil {
		s.mu.Lock()
		s.ready = false
		s.mu.Unlock()
		return StepResult{}, WSStats{}, ErrInvalid
	}
	return s.consumeWS(ctx,c,maxSessions,maxPages,250*time.Millisecond,c.dialRevision)
}

func (s *Store) consumeWS(ctx context.Context,c *Client,maxSessions,maxPages int,delay time.Duration,dial revisionDial) (StepResult,WSStats,error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ready = false
	var stats WSStats
	if c == nil || c.maxBars != s.maxBars || maxSessions < 1 || maxSessions > 8 ||
		maxPages < 1 || maxPages > 16 || delay <= 0 || dial == nil {
		return StepResult{},stats,ErrInvalid
	}
	prior,exists,err := s.load(ctx)
	if err != nil { return StepResult{},stats,err }
	if !exists { return StepResult{},stats,ErrUninitialized }
	if prior.NeedsResync { return StepResult{},stats,ErrResync }
	changed := false
	more := false
	for stats.Sessions < maxSessions {
		if err = ctx.Err(); err != nil { return StepResult{},stats,err }
		stats.Sessions++
		session,cancel := context.WithTimeout(ctx,25*time.Second)
		saveFailed := false
		err = func() error {
			conn,e := dial(session,prior.Checkpoint)
			if e != nil { return e }
			defer conn.close()
			for stats.AcknowledgedPages < maxPages {
				if session.Err()!=nil { return errReconnect }
				page,e := conn.receive(session)
				if e != nil { return e }
				u,e := c.applyLimit(prior.Checkpoint,page,wsPageLimit)
				if e != nil { return e }
				next := prior
				next.Checkpoint = u.Checkpoint
				if u.Invalidate {
					if e = advance(&next); e != nil { return e }
				}
				if next.Checkpoint.Cursor != prior.Checkpoint.Cursor {
					if e = s.save(session,next); e != nil {
						saveFailed = true
						return e
					}
					stats.CommittedPages++
				}
				// Adopt immediately after save, even if the ACK later fails.
				prior = next
				changed = changed || u.Invalidate
				more = u.More
				if session.Err()!=nil { return errReconnect }
				if e = conn.ack(session,prior.Checkpoint.Cursor); e != nil { return e }
				stats.AcknowledgedPages++
			}
			return nil
		}()
		cancel()
		if saveFailed { return StepResult{},stats,err }
		if errors.Is(err,ErrResync) {
			return StepResult{},stats,s.markResync(ctx,prior)
		}
		if ctx.Err()!=nil { return StepResult{},stats,ctx.Err() }
		if err == nil {
			s.ready = true
			return StepResult{State:prior,More:more,Invalidated:changed},stats,nil
		}
		if !errors.Is(err,errReconnect) { return StepResult{},stats,err }
		if stats.Sessions == maxSessions { break }
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return StepResult{},stats,ctx.Err()
		case <-timer.C:
		}
		delay = min(2*time.Second,delay*2)
	}
	return StepResult{},stats,ErrSessionBudget
}

// DrainRevisionWS reads one bounded cache-only WebSocket drain into temporary
// memory. ACK means validated local in-memory adoption, not durable receipt.
// Any error returns no replacement. The caller must retain the original
// checkpoint or explicitly reopen a fresh snapshot; no implicit HTTP fallback.
func (c *Client) DrainRevisionWS(ctx context.Context,prior Checkpoint,maxPages int)(Update,error){
	return c.drainRevisionWS(ctx,prior,maxPages,c.dialRevision)
}

func (c *Client) drainRevisionWS(ctx context.Context,prior Checkpoint,maxPages int,dial revisionDial)(Update,error){
	if maxPages<1||maxPages>16||dial==nil||prior.validate(c.maxBars)!=nil{return Update{},ErrInvalid}
	ctx,cancel:=context.WithTimeout(ctx,25*time.Second)
	defer cancel()
	conn,e:=dial(ctx,prior)
	if e!=nil{return Update{},e}
	defer conn.close()
	next:=prior
	changed:=false
	for k:=0;k<maxPages;k++{
		if e=ctx.Err();e!=nil{return Update{},e}
		p,e:=conn.receive(ctx)
		if e!=nil{return Update{},e}
		u,e:=c.applyLimit(next,p,wsPageLimit)
		if e!=nil{return Update{},e}
		next=u.Checkpoint
		changed=changed||u.Invalidate
		if e=ctx.Err();e!=nil{return Update{},e}
		if e=conn.ack(ctx,next.Cursor);e!=nil{return Update{},e}
		if e=ctx.Err();e!=nil{return Update{},e}
		if !u.More{return Update{Checkpoint:next,Invalidate:changed},nil}
	}
	return Update{},ErrSessionBudget
}
