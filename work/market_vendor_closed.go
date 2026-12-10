package main

import "candle/market"

const marketVendorClosedLimit = market.VendorClosedLimit

type marketVendorClosed struct{ market.VendorClosed }
func validVendorClosed(b market.Bar) bool { return market.ValidVendorClosed(b) }
func (v *marketVendorClosed) verify(rows []market.Bar, requestedAt, period int64) { v.Verify(rows, requestedAt, period) }
func (v *marketVendorClosed) correct(rows []market.Bar) { v.Correct(rows) }
func (v *marketVendorClosed) check(b market.Bar) (bool, bool) { return v.Check(b) }
