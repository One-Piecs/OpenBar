package market

import (
	"errors"
	"testing"

	json "encoding/json/v2"
)

func TestMarketHubReliableWire(t *testing.T) {
	capabilities := hubWireEnvelope{Type: "capabilities", Protocol: "reliable-v1",
		ConnectionID: "c", StreamEpoch: "e", Sequence: "1", SequenceScope: "connection"}
	for _, tc := range []struct{
		name string
		frame hubWireEnvelope
		bad bool
	}{
		{"next", hubWireEnvelope{Type:"quote", ConnectionID:"c", StreamEpoch:"e", Sequence:"2"}, false},
		{"skip", hubWireEnvelope{Type:"quote", ConnectionID:"c", StreamEpoch:"e", Sequence:"3"}, true},
		{"duplicate", hubWireEnvelope{Type:"quote", ConnectionID:"c", StreamEpoch:"e", Sequence:"1"}, true},
		{"epoch", hubWireEnvelope{Type:"quote", ConnectionID:"c", StreamEpoch:"new", Sequence:"2"}, true},
		{"connection", hubWireEnvelope{Type:"quote", ConnectionID:"new", StreamEpoch:"e", Sequence:"2"}, true},
		{"gap", hubWireEnvelope{Type:"gap"}, true},
		{"ping", hubWireEnvelope{Type:"ping"}, false},
	}{
		t.Run(tc.name, func(t *testing.T) {
			var s hubWireState
			if err := s.accept(capabilities); err != nil { t.Fatal(err) }
			if err := s.accept(tc.frame); errors.Is(err, errHubResync) != tc.bad {
				t.Fatalf("err=%v want resync=%v", err, tc.bad)
			}
		})
	}
	var legacy hubWireState
	if err := legacy.accept(hubWireEnvelope{Type:"quote_snapshot"}); err != nil { t.Fatal(err) }
	if err := legacy.accept(hubWireEnvelope{Type:"gap"}); !errors.Is(err, errHubResync) { t.Fatal(err) }
}

func TestMarketHubSnapshotFormats(t *testing.T) {
	for _, payload := range []string{
		`{"time":1796282940,"open":10,"high":12,"low":9,"close":11,"volume":5}`,
		`{"candlestick":{"time":1796282940,"open":10,"high":12,"low":9,"close":11,"volume":5},"isConfirmed":true,"quality":"CONFIRMED"}`,
	} {
		var row hubSnapshotCandle
		if err := json.Unmarshal([]byte(payload), &row); err != nil {
			t.Fatal(err)
		}
		if b := row.barData(); b.Time != 1796282940 || b.Close != 11 || b.Volume != 5 {
			t.Fatalf("decoded candle=%+v", b)
		}
	}
}
