package main

import "candle/market"

// Application adapters own no data state or policy.
type marketCandleIntegrity struct{ market.CandleIntegrity }
func (s *marketCandleIntegrity) note(n market.CandleIntegrityNotice) bool { return s.Note(n) }
func (s *marketCandleIntegrity) version() uint64 { return s.Version() }
func (s *marketCandleIntegrity) uncertain() bool { return s.Uncertain() }
func (s *marketCandleIntegrity) verify(rows []market.Bar, cut uint64, requestedAt, period int64) { s.Verify(rows, cut, requestedAt, period) }

type marketBarWatermark struct{ market.BarWatermark }
func (w *marketBarWatermark) mark(t int64) { w.Mark(t) }
func (w *marketBarWatermark) version() uint64 { return w.Version() }
func (w *marketBarWatermark) safe(rows []market.Bar, cut uint64) []market.Bar { return w.Safe(rows, cut) }
