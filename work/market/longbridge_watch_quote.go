package market

import (
	"strings"
	"time"

	json "encoding/json/v2"
)

type hubWatchQuoteFrame struct {
	Type   string   `json:"type"`
	Symbol string   `json:"symbol"`
	Data   hubQuote `json:"data"`
}

func decodeHubWatchQuote(msg []byte) (hubWatchQuoteFrame, error) {
	var frame hubWatchQuoteFrame
	err := json.Unmarshal(msg, &frame)
	return frame, err
}

// One state per local ticker. The exchange watermark survives reconnects;
// session-specific reference and extended-quote state do not.
type hubWatchQuoteState struct {
	lastAt                                          int64
	prev, reference, regularClose, regularPrevClose float64
	day                                             string
	regularDay                                      string
	last                                            Ticker
	lastKind                                        string
	lastData                                        hubQuote
}

func (s *hubWatchQuoteState) reset() {
	at := s.lastAt
	*s = hubWatchQuoteState{lastAt: at}
}

func (s *hubWatchQuoteState) accept(id, kind string, q hubQuote, reference func(string) float64) (Ticker, bool) {
	latest, _ := q.latest()
	if latest.Time > 0 && latest.Time < s.lastAt {
		return Ticker{}, false
	}
	if latest.Last != nil && *latest.Last > 0 && latest.Time > s.lastAt {
		s.lastAt = latest.Time
	}
	if kind == "quote_snapshot" {
		s.prev = 0
	}
	_, extended := parseHubExtSession(q.Session)
	regular := !extended && (kind == "quote_snapshot" || strings.EqualFold(q.Session, "intraday")) && q.Last != nil && *q.Last > 0 && q.Time > 0
	if regular {
		day := time.Unix(q.Time, 0).In(newYork).Format("2006-01-02")
		if day != s.regularDay {
			s.regularDay, s.regularPrevClose = day, 0
		}
		if q.Prev != nil && *q.Prev > 0 {
			s.regularPrevClose = *q.Prev
		}
		s.regularClose = *q.Last
	} else if kind == "quote_snapshot" {
		s.regularDay, s.regularClose, s.regularPrevClose = "", 0, 0
	}
	if q.Prev != nil && *q.Prev > 0 {
		s.prev = *q.Prev
	}
	if q.Prev == nil && s.prev > 0 {
		// Use a copy, not a pointer to mutable decoder state.
		prev := s.prev
		q.Prev = &prev
	}
	t, ok := q.ticker(id)
	if !ok {
		return Ticker{}, false
	}
	day := usQuoteDay(q)
	if day == "" {
		day = s.day
	}
	if day != s.day {
		s.reference, s.day = 0, day
	}
	if IsUSStock(id) {
		if day != "" && s.reference == 0 && reference != nil {
			s.reference = reference(day)
		}
		t.Open = s.reference
		if regular && day == s.regularDay && t.Open > 0 {
			s.regularPrevClose = t.Open
		}
		s.extended(&t, kind, q)
	}
	s.last, s.lastKind, s.lastData = t, kind, q
	return t, true
}

func (s *hubWatchQuoteState) extended(t *Ticker, kind string, q hubQuote) {
	if kind == "quote_snapshot" {
		if ext, ok := q.extended(); ok {
			if ext.Base == s.regularClose && s.regularPrevClose > 0 {
				ext.RegularPrevClose = s.regularPrevClose
			}
			t.Ext = &ext
		}
		t.ExtKnown = true
		return
	}
	if strings.EqualFold(q.Session, "intraday") {
		t.ExtKnown = true
		return
	}
	if sess, ok := parseHubExtSession(q.Session); ok && q.Last != nil && *q.Last > 0 {
		base := s.regularClose
		if base <= 0 {
			base = s.reference
		}
		if base <= 0 && q.Prev != nil {
			base = *q.Prev
		}
		if base > 0 {
			t.Ext = &ExtQuote{Session: sess, Price: *q.Last, Base: base, RegularPrevClose: s.regularPrevClose, At: q.Time * 1000}
			t.ExtKnown = true
		}
	}
}

func (s *hubWatchQuoteState) enrich(day string, close float64) (Ticker, bool) {
	if day == "" || day != s.day || close <= 0 || s.last.Symbol == "" || s.last.Open == close {
		return Ticker{}, false
	}
	s.reference = close
	if day == s.regularDay {
		s.regularPrevClose = close
	}
	t := s.last
	t.Open = close
	s.extended(&t, s.lastKind, s.lastData)
	s.last = t
	return t, true
}
