package v3feed

import "testing"

func TestDesktopCandleOrderReconnectFence(t *testing.T) {
	var o DesktopCandleOrder
	for _, step := range []struct {
		event DesktopCandleEvent
		ok    bool
	}{
		{DesktopCandleEvent{Kind: "bar", Generation: 1, Bar: &Bar{}}, false},
		{DesktopCandleEvent{Kind: "snapshot", Generation: 1, Bars: []Bar{{}}}, true},
		{DesktopCandleEvent{Kind: "bar", Generation: 1, Bar: &Bar{}}, true},
		{DesktopCandleEvent{Kind: "reconnecting", Generation: 1}, true},
		{DesktopCandleEvent{Kind: "bar", Generation: 1, Bar: &Bar{}}, false},
		{DesktopCandleEvent{Kind: "snapshot", Generation: 1, Bars: []Bar{{}}}, false},
		{DesktopCandleEvent{Kind: "reconnecting", Generation: 2}, true},
		{DesktopCandleEvent{Kind: "snapshot", Generation: 3, Bars: []Bar{{}}}, true},
		{DesktopCandleEvent{Kind: "bar", Generation: 2, Bar: &Bar{}}, false},
		{DesktopCandleEvent{Kind: "bar", Generation: 3, Bar: &Bar{}}, true},
		{DesktopCandleEvent{Kind: "snapshot", Generation: 4, Bars: []Bar{{}}}, false},
	} {
		if err := o.Accept(step.event); (err == nil) != step.ok {
			t.Fatal(step, err)
		}
	}
}
