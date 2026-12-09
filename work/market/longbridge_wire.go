package market

import (
	"errors"
	"fmt"
	"strconv"
)

var errHubResync = errors.New("longbridge hub: resync required")

type hubWireEnvelope struct {
	Type         string `json:"type"`
	Action       string `json:"action"`
	Message      string `json:"message"`
	Code string `json:"code"`
	Protocol     string `json:"protocol"`
	ConnectionID string `json:"connectionId"`
	StreamEpoch  string `json:"streamEpoch"`
	Sequence     string `json:"sequence"`
	SequenceScope string `json:"sequenceScope"`
	Watermark     string `json:"watermark"`
}

type hubWireState struct {
	started bool
	reliable bool
	connection, epoch string
	sequence uint64
}

func (s *hubWireState) accept(e hubWireEnvelope) error {
	if e.Type == "ping" || e.Type == "pong" {
		return nil
	}
	if e.Type == "gap" {
		return fmt.Errorf("%w: %s", errHubResync, e.Message)
	}
	if !s.started {
		s.started = true
		if e.Type != "capabilities" {
			// Older, externally managed Hub and legacy test servers may
			// ignore the protocol query. Their explicit gaps still resync.
			if e.Sequence != "" || e.ConnectionID != "" || e.StreamEpoch != "" {
				return fmt.Errorf("%w: capabilities missing", errHubResync)
			}
			return nil
		}
		if e.Protocol != "reliable-v1" || e.SequenceScope != "connection" ||
			e.ConnectionID == "" || e.StreamEpoch == "" || e.Sequence != "1" {
			return fmt.Errorf("%w: invalid capabilities", errHubResync)
		}
		s.reliable = true
		s.connection, s.epoch, s.sequence = e.ConnectionID, e.StreamEpoch, 1
		return nil
	}
	if !s.reliable {
		if e.Type == "capabilities" || e.Sequence != "" {
			return fmt.Errorf("%w: unexpected protocol transition", errHubResync)
		}
		return nil
	}
	n, err := strconv.ParseUint(e.Sequence, 10, 64)
	if err != nil || n == 0 || n != s.sequence+1 ||
		e.ConnectionID != s.connection || e.StreamEpoch != s.epoch ||
		e.Type == "capabilities" {
		return fmt.Errorf("%w: sequence or epoch mismatch", errHubResync)
	}
	if e.Type == "candlesticks_snapshot" && e.Watermark != e.Sequence {
		return fmt.Errorf("%w: snapshot watermark mismatch", errHubResync)
	}
	s.sequence = n
	return nil
}

// Reliable snapshots wrap each candle with finality metadata. Legacy Hub
// versions send the flat row; both must decode to the same Feed contract.
type hubSnapshotCandle struct {
	hubCandle
	Candle *hubCandle `json:"candlestick"`
	Confirmed bool `json:"isConfirmed"`
}

func (r hubSnapshotCandle) barData() hubCandle {
	if r.Candle != nil {
		return *r.Candle
	}
	return r.hubCandle
}

// One request is issued per socket. Only the matching positive subscription
// acknowledgement stops the initial-data watchdog on a reliable connection.
func hubSubscriptionAcknowledged(request any, e hubWireEnvelope) bool {
	if e.Type != "ack" { return false }
	m,ok := request.(map[string]any)
	if !ok { return false }
	action,ok := m["action"].(string)
	return ok && (action=="subscribe" || action=="subscribe_candlesticks") && e.Action==action
}

type hubStreamError struct{code,message string}
func(e hubStreamError)Error()string{return fmt.Sprintf("longbridge hub: %s: %s",e.code,e.message)}

func hubCapacityError(err error)bool{
	var e hubStreamError
	if !errors.As(err,&e){return false}
	switch e.code{
	case "SUBSCRIPTION_LIMIT_REACHED","TOO_MANY_SYMBOLS","HUB_QUEUE_FULL","UPSTREAM_RATE_LIMITED","HISTORY_QUOTA_EXCEEDED":
		return true
	}
	return false
}

// An application-level rejection isn't evidence of a broken endpoint.
// Only recognized scope-limited errors are exempted; unknown codes retain
// the existing resolver failover behavior.
func hubScopedStreamError(err error)bool{
	if hubCapacityError(err){return true}
	var e hubStreamError
	return errors.As(err,&e)&&(e.code=="INVALID_SYMBOL"||e.code=="QUOTE_PERMISSION_DENIED")
}
