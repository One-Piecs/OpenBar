package market

import (
	"errors"
	"fmt"
	"slices"
	"strconv"

	json "encoding/json/v2"
)

// ErrHubStreamUncertain means the connection cannot establish continuous data.
// Consumers must reconcile history before using subsequent stream data.
var ErrHubStreamUncertain = errors.New("longbridge hub: reliable stream uncertain")

type hubReliableState struct {
	connection, epoch string
	sequence          uint64
}

func (s *hubReliableState) accept(msg []byte) error {
	var frame struct {
		Type       string   `json:"type"`
		Protocol   string   `json:"protocol"`
		Connection string   `json:"connectionId"`
		Epoch      string   `json:"streamEpoch"`
		Sequence   string   `json:"sequence"`
		Scope      string   `json:"sequenceScope"`
		Features   []string `json:"features"`
		Watermark  string   `json:"watermark"`
		Gap        any      `json:"gap"`
	}
	if err := json.Unmarshal(msg, &frame); err != nil {
		return fmt.Errorf("%w: invalid frame: %v", ErrHubStreamUncertain, err)
	}
	if frame.Type == "pong" && frame.Sequence == "" && s.sequence > 0 {
		return nil
	}
	seq, err := strconv.ParseUint(frame.Sequence, 10, 64)
	if err != nil || seq == 0 || strconv.FormatUint(seq, 10) != frame.Sequence || s.sequence == ^uint64(0) || seq != s.sequence+1 || frame.Connection == "" || frame.Epoch == "" {
		return fmt.Errorf("%w: invalid sequence or identity: type=%s sequence=%q previous=%d connectionPresent=%t epochPresent=%t", ErrHubStreamUncertain, frame.Type, frame.Sequence, s.sequence, frame.Connection != "", frame.Epoch != "")
	}
	if s.sequence == 0 {
		if frame.Type != "capabilities" || frame.Protocol != "reliable-v1" || frame.Scope != "connection" {
			return fmt.Errorf("%w: invalid capabilities", ErrHubStreamUncertain)
		}
		for _, f := range []string{"epoch", "scoped_sequence", "revision", "observed_at", "gap", "session_filter", "snapshot_watermark", "recovery_state"} {
			if !slices.Contains(frame.Features, f) {
				return fmt.Errorf("%w: missing capability %s", ErrHubStreamUncertain, f)
			}
		}
		s.connection, s.epoch = frame.Connection, frame.Epoch
	} else if frame.Connection != s.connection || frame.Epoch != s.epoch {
		return fmt.Errorf("%w: connection identity changed", ErrHubStreamUncertain)
	}
	s.sequence = seq
	if frame.Gap != nil {
		return fmt.Errorf("%w: inline gap", ErrHubStreamUncertain)
	}
	switch frame.Type {
	case "capabilities":
		if seq != 1 {
			return fmt.Errorf("%w: repeated capabilities", ErrHubStreamUncertain)
		}
	case "ack", "quote", "quote_snapshot", "candlestick", "subscription_recovered":
	case "candlesticks_snapshot":
		if frame.Watermark != frame.Sequence {
			return fmt.Errorf("%w: invalid watermark", ErrHubStreamUncertain)
		}
	case "gap", "upstream_reconnected":
		return fmt.Errorf("%w: %s", ErrHubStreamUncertain, frame.Type)
	case "error":
		return fmt.Errorf("%w: server error", ErrHubStreamUncertain)
	default:
		return fmt.Errorf("%w: unexpected frame %s", ErrHubStreamUncertain, frame.Type)
	}
	return nil
}
