package market

import (
	"errors"
	"fmt"
	"strconv"
)

var errHubResync = errors.New("longbridge hub: resync required")

type hubWireEnvelope struct {
	Type         string `json:"type"`
	Message      string `json:"message"`
	Protocol     string `json:"protocol"`
	ConnectionID string `json:"connectionId"`
	StreamEpoch  string `json:"streamEpoch"`
	Sequence     string `json:"sequence"`
	SequenceScope string `json:"sequenceScope"`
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
	s.sequence = n
	return nil
}
