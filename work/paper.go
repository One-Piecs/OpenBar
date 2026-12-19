package main

import (
	"math"
	"slices"

	"candle/market"
)

// Paper trading, shared by the bar replay and the live chart: an account of
// play money with leverage, its open positions, orders waiting for a price,
// and its record. Prices come to it as bars, in the replay each bar it steps
// to and live each price heard, a bar of one price.
//
// The replay opens a position of its own on each 买入 or 卖出, longs and
// shorts side by side, each with its own stops; the live bar nets, as
// TradingView's paper account does: an order against what is open closes
// it, one the same way adds to it, so it holds one position at most.

const (
	paperDefaultCapital = 10000.0
	paperFeeRate        = 0.0004 // 0.04% of what changes hands, each side
	// paperMaintenance is the equity the positions must keep, of their value:
	// below it they are closed, liquidated, at the price it reached.
	paperMaintenance = 0.005
)

// paperLeverages are the leverages to choose from; paperSizes the parts of
// the buying power an order takes.
var (
	paperLeverages = []float64{1, 2, 3, 5, 10, 20, 50, 100}
	paperSizes     = []float64{0.1, 0.25, 0.5, 1}
)

// A paperExit is why a position closed.
type paperExit int8

const (
	exitManual paperExit = iota
	exitStop             // its stop-loss
	exitTarget           // its take-profit
	exitLiquidated
)

// An orderKind is how a waiting order fills: a limit at its price or better,
// a stop once the price reaches it, at the price then.
type orderKind int8

const (
	orderLimit orderKind = iota
	orderStop
)

// paperPosition is one of the account's open positions. Side is +1 long,
// -1 short. Fee is what opening it cost, for the trade's net; SL and TP its
// stop-loss and take-profit prices, 0 for none.
type paperPosition struct {
	ID     int     `json:",omitempty"`
	Side   int     `json:",omitempty"`
	Qty    float64 `json:",omitempty"`
	Entry  float64 `json:",omitempty"`
	Fee    float64 `json:",omitempty"`
	Time   int64   `json:",omitempty"` // opened, Unix ms
	SL, TP float64 `json:",omitempty"`
}

// gain is the position's gain at price, its fees aside.
func (p paperPosition) gain(price float64) float64 {
	return float64(p.Side) * p.Qty * (price - p.Entry)
}

// movePct is the price's move from the entry to price, in the position's
// favor, in percent.
func (p paperPosition) movePct(price float64) float64 {
	if p.Entry <= 0 {
		return 0
	}
	return float64(p.Side) * (price/p.Entry - 1) * 100
}

// paperOrder is an order waiting for its price.
type paperOrder struct {
	ID     int
	Kind   orderKind
	Side   int
	Qty    float64
	Price  float64
	Placed int64 // Unix ms
}

// paperTrade is a position opened and closed.
type paperTrade struct {
	ID        int
	Symbol    string `json:",omitempty"` // the live account's market; the replay's is the chart's
	Side      int
	Qty       float64
	Entry     float64
	Exit      float64
	Fee       float64 // both sides'
	PnL       float64 // net of the fees
	ReturnPct float64 // the price's move, in the position's favor
	EntryTime int64
	ExitTime  int64
	Why       paperExit `json:",omitempty"`
}

// market is the symbol the trade was in: a replay's is the chart's, a live
// account's its own, "" for one from before trades kept theirs.
func (tr paperTrade) market(live bool, chart string) string {
	if !live {
		return chart
	}
	return tr.Symbol
}

// paperAccount is an account of play money. Cash is its balance: the
// initial money, less every fee paid, with every closed trade's gain or
// loss; its equity at a price adds the open positions'.
type paperAccount struct {
	Initial   float64
	Leverage  float64
	Cash      float64
	Positions []paperPosition `json:",omitempty"`
	// LegacyPos is the one position of a file written before there were
	// many; fix moves it into Positions.
	LegacyPos  paperPosition `json:"Pos,omitzero"`
	Orders     []paperOrder  `json:",omitempty"`
	Trades     []paperTrade  `json:",omitempty"`
	PeakEquity float64
	MaxDDPct   float64 `json:",omitempty"`
	Curve      []float64
	Last       float64 `json:",omitempty"` // the last price it heard
	Seq        int     `json:",omitempty"` // the last order's or position's ID
	// Symbol is the market a live account trades, while it has a position
	// or an order there; the replay's leaves it empty.
	Symbol     string `json:",omitempty"`
	ReportOpen bool   `json:"-"`
}

func newPaperAccount(initial, leverage float64) paperAccount {
	if !(initial > 0) {
		initial = paperDefaultCapital
	}
	if !slices.Contains(paperLeverages, leverage) {
		leverage = 1
	}
	return paperAccount{Initial: initial, Leverage: leverage, Cash: initial, PeakEquity: initial, Curve: []float64{initial}}
}

// reset starts the account over with its money and leverage, its report
// left as it is.
func (a *paperAccount) reset() {
	open := a.ReportOpen
	*a = newPaperAccount(a.Initial, a.Leverage)
	a.ReportOpen = open
}

// fix makes an account read from a file one to trade with.
func (a *paperAccount) fix() {
	if !(a.Initial > 0) || !slices.Contains(paperLeverages, a.Leverage) || len(a.Curve) == 0 {
		*a = newPaperAccount(a.Initial, a.Leverage)
		return
	}
	if p := a.LegacyPos; p.Side != 0 {
		a.Seq++
		p.ID = a.Seq
		a.Positions = append(a.Positions, p)
	}
	a.LegacyPos = paperPosition{}
}

func validPrice(p float64) bool { return p > 0 && !math.IsInf(p, 0) }

// busy is whether the account has a position or an order.
func (a *paperAccount) busy() bool { return len(a.Positions) > 0 || len(a.Orders) > 0 }

// position is the open position id, nil for none.
func (a *paperAccount) position(id int) *paperPosition {
	for i := range a.Positions {
		if a.Positions[i].ID == id {
			return &a.Positions[i]
		}
	}
	return nil
}

// side is the side every open position is on, 0 with none or both.
func (a *paperAccount) side() int {
	side := 0
	for _, p := range a.Positions {
		if side != 0 && p.Side != side {
			return 0
		}
		side = p.Side
	}
	return side
}

// qtyOn is how much the account holds on side.
func (a *paperAccount) qtyOn(side int) (qty float64) {
	for _, p := range a.Positions {
		if p.Side == side {
			qty += p.Qty
		}
	}
	return qty
}

// unrealized is the open positions' gain at price, their fees aside.
func (a *paperAccount) unrealized(price float64) (sum float64) {
	if !validPrice(price) {
		return 0
	}
	for _, p := range a.Positions {
		sum += p.gain(price)
	}
	return sum
}

func (a *paperAccount) equity(price float64) float64 { return a.Cash + a.unrealized(price) }

// buyingPower is how much more, in money's worth at price, the account can
// open with its leverage: its equity times the leverage, less what the open
// positions are worth, longs and shorts alike.
func (a *paperAccount) buyingPower(price float64) float64 {
	if !validPrice(price) {
		return 0
	}
	held := 0.0
	for _, p := range a.Positions {
		held += p.Qty * price
	}
	return max(a.equity(price)*a.Leverage-held, 0)
}

// liquidation is the price at which the account's equity falls to the
// maintenance margin of what it holds, and whether the price gets there
// falling; 0 with nothing open, or never (a long without leverage). The
// equity is linear in the price, Cash - Σ side·qty·entry + price·Σ side·qty,
// and the margin price·m·Σ qty: they meet at one price.
func (a *paperAccount) liquidation() (at float64, falling bool) {
	var net, gross, basis float64
	for _, p := range a.Positions {
		s := float64(p.Side)
		net, gross, basis = net+s*p.Qty, gross+p.Qty, basis+s*p.Qty*p.Entry
	}
	slope := net - paperMaintenance*gross
	if gross <= 0 || slope == 0 {
		return 0, false
	}
	if at = (basis - a.Cash) / slope; at <= 0 {
		return 0, false
	}
	return at, slope > 0
}

// add opens a position of qty on side at price, the fee paid.
func (a *paperAccount) add(side int, qty, price float64, t int64) {
	fee := qty * price * paperFeeRate
	a.Cash -= fee
	a.Seq++
	a.Positions = append(a.Positions, paperPosition{ID: a.Seq, Side: side, Qty: qty, Entry: price, Fee: fee, Time: t})
}

// open opens a position of its own on side for size of the buying power at
// price, beside those open: the replay's 买入 and 卖出. False when there is
// no buying power left for it.
func (a *paperAccount) open(side int, size, price float64, t int64) bool {
	qty := a.sizeAt(size, price)
	if side != 1 && side != -1 || !validPrice(price) || qty*price < 1e-6 {
		return false
	}
	a.add(side, qty, price, t)
	a.mark(price)
	return true
}

// close closes position id at price, for why, and records the trade.
func (a *paperAccount) close(id int, price float64, t int64, why paperExit) bool {
	p := a.position(id)
	if p == nil || !validPrice(price) {
		return false
	}
	gross := p.gain(price)
	fee := p.Qty * price * paperFeeRate
	a.Cash += gross - fee
	a.Trades = append(a.Trades, paperTrade{
		ID: len(a.Trades) + 1, Symbol: a.Symbol, Side: p.Side, Qty: p.Qty, Entry: p.Entry, Exit: price,
		Fee: p.Fee + fee, PnL: gross - p.Fee - fee, ReturnPct: p.movePct(price),
		EntryTime: p.Time, ExitTime: t, Why: why,
	})
	a.Positions = slices.DeleteFunc(a.Positions, func(q paperPosition) bool { return q.ID == id })
	a.Curve = append(a.Curve, a.Cash)
	a.mark(price)
	return true
}

// closeAll closes the positions on side at price, every one for side 0.
func (a *paperAccount) closeAll(side int, price float64, t int64, why paperExit) (closed bool) {
	for _, p := range slices.Clone(a.Positions) {
		if side == 0 || p.Side == side {
			closed = a.close(p.ID, price, t, why) || closed
		}
	}
	return closed
}

// fill is an order of side filling at price, netting: against what is open
// it closes it, as TradingView's do without a size to flip; otherwise it
// opens or adds qty, no more than the buying power takes. False for none.
func (a *paperAccount) fill(side int, qty, price float64, t int64) bool {
	if side != 1 && side != -1 || !validPrice(price) {
		return false
	}
	if a.qtyOn(-side) > 0 {
		return a.closeAll(-side, price, t, exitManual)
	}
	qty = min(qty, a.buyingPower(price)/(price*(1+paperFeeRate)))
	if qty*price < 1e-6 {
		return false
	}
	if i := slices.IndexFunc(a.Positions, func(p paperPosition) bool { return p.Side == side }); i >= 0 {
		p := &a.Positions[i]
		fee := qty * price * paperFeeRate
		a.Cash -= fee
		total := p.Qty + qty
		p.Entry = (p.Entry*p.Qty + price*qty) / total
		p.Qty, p.Fee = total, p.Fee+fee
	} else {
		a.add(side, qty, price, t)
	}
	a.mark(price)
	return true
}

// sizeAt is the quantity size, a part of the buying power, buys at price.
func (a *paperAccount) sizeAt(size, price float64) float64 {
	if !validPrice(price) {
		return 0
	}
	return size * a.buyingPower(price) / (price * (1 + paperFeeRate))
}

// market fills an order of side for size of the buying power at price now.
func (a *paperAccount) market(side int, size, price float64, t int64) bool {
	return a.fill(side, a.sizeAt(size, price), price, t)
}

// reverse closes what is open and opens the other way, as much as the
// buying power then takes, up to the same quantity.
func (a *paperAccount) reverse(price float64, t int64) bool {
	side := a.side()
	qty := a.qtyOn(side)
	if side == 0 || !a.closeAll(side, price, t, exitManual) {
		return false
	}
	a.fill(-side, qty, price, t)
	return true
}

// place has an order of kind wait for price, sized at mark now; against
// what is open it is sized to close it, as fill closes it whole.
func (a *paperAccount) place(kind orderKind, side int, size, price, mark float64, t int64) bool {
	if side != 1 && side != -1 || !validPrice(price) {
		return false
	}
	qty := a.sizeAt(size, mark)
	if held := a.qtyOn(-side); held > 0 {
		qty = held
	}
	if qty <= 0 {
		return false
	}
	a.Seq++
	a.Orders = append(a.Orders, paperOrder{ID: a.Seq, Kind: kind, Side: side, Qty: qty, Price: price, Placed: t})
	return true
}

func (a *paperAccount) cancel(id int) {
	a.Orders = slices.DeleteFunc(a.Orders, func(o paperOrder) bool { return o.ID == id })
}

// stopFits is whether at may be a stop-loss (loss) or take-profit of a
// position of side with the price at now: a stop on the side it loses on,
// a target on the side it gains on, so that neither fills the moment it is
// set.
func stopFits(side int, loss bool, at, now float64) bool {
	sign := 1.0
	if loss {
		sign = -1
	}
	return validPrice(at) && (at-now)*float64(side)*sign > 0
}

// setStop sets position id's stop-loss (loss) or take-profit at price, 0
// clearing it, with the price at now; false where it does not fit.
func (a *paperAccount) setStop(id int, loss bool, at, now float64) bool {
	p := a.position(id)
	if p == nil || at != 0 && !stopFits(p.Side, loss, at, now) {
		return false
	}
	if loss {
		p.SL = at
	} else {
		p.TP = at
	}
	return true
}

// mark keeps the peak equity and the deepest drawdown from it at price.
func (a *paperAccount) mark(price float64) {
	if !validPrice(price) {
		return
	}
	a.Last = price
	eq := a.equity(price)
	a.PeakEquity = max(a.PeakEquity, eq)
	if a.PeakEquity > 0 {
		a.MaxDDPct = max(a.MaxDDPct, (a.PeakEquity-eq)/a.PeakEquity*100)
	}
}

// onBar is the market moving through b: each position's stop-loss, the
// liquidation of what is left, each position's take-profit, then the orders
// waiting, each at its price or, where b opened past it, at b's open.
// Within a bar the worse comes first: what closes a position at a loss
// before what takes its profit. It reports whether anything filled.
func (a *paperAccount) onBar(b market.Bar) (filled bool) {
	if !validPrice(b.C) {
		return false
	}
	// down is the price the bar reached falling to p, or opened at below it;
	// up the same rising.
	down := func(p float64) (float64, bool) { return min(b.O, p), b.L <= p }
	up := func(p float64) (float64, bool) { return max(b.O, p), b.H >= p }
	against := func(side int) func(float64) (float64, bool) {
		if side > 0 {
			return down
		}
		return up
	}
	liq, falling := a.liquidation()
	for _, p := range slices.Clone(a.Positions) {
		// A stop past the liquidation price, on the way there, is never
		// reached: the liquidation comes first.
		past := liq > 0 && falling == (p.Side > 0) && (p.SL-liq)*float64(p.Side) < 0
		if at, hit := against(p.Side)(p.SL); p.SL > 0 && !past && hit {
			filled = a.close(p.ID, at, b.T, exitStop) || filled
		}
	}
	if liq, falling := a.liquidation(); liq > 0 {
		reach := up
		if falling {
			reach = down
		}
		if at, hit := reach(liq); hit {
			filled = a.closeAll(0, at, b.T, exitLiquidated) || filled
		}
	}
	for _, p := range slices.Clone(a.Positions) {
		if at, hit := against(-p.Side)(p.TP); p.TP > 0 && hit {
			filled = a.close(p.ID, at, b.T, exitTarget) || filled
		}
	}
	for _, o := range slices.Clone(a.Orders) {
		reach := down
		if o.Side > 0 == (o.Kind == orderStop) {
			reach = up
		}
		at, hit := reach(o.Price)
		if !hit {
			continue
		}
		a.cancel(o.ID)
		if a.fill(o.Side, o.Qty, at, b.T) {
			filled = true
		}
	}
	a.mark(b.C)
	return filled
}

// lockedAt is the newest time the account acted at: a replay steps back no
// further than to it, or what was done would not have happened yet.
func (a *paperAccount) lockedAt() (at int64) {
	for _, p := range a.Positions {
		at = max(at, p.Time)
	}
	for _, tr := range a.Trades {
		at = max(at, tr.ExitTime)
	}
	for _, o := range a.Orders {
		at = max(at, o.Placed)
	}
	return at
}

// paperStats is the account's performance at a price.
type paperStats struct {
	Initial      float64
	Equity       float64
	Cash         float64
	RealizedPnL  float64
	Unrealized   float64
	NetPnL       float64
	NetPct       float64
	TotalTrades  int
	Wins         int
	Losses       int
	WinRate      float64
	ProfitFactor float64
	MaxDrawdown  float64
	EquityCurve  []float64
}

func (a *paperAccount) stats(price float64) paperStats {
	unr := a.unrealized(price)
	equity := a.Cash + unr
	st := paperStats{Initial: a.Initial, Equity: equity, Cash: a.Cash, RealizedPnL: a.Cash - a.Initial, Unrealized: unr,
		NetPnL: equity - a.Initial, TotalTrades: len(a.Trades), MaxDrawdown: a.MaxDDPct}
	if a.Initial > 0 {
		st.NetPct = st.NetPnL / a.Initial * 100
	}
	var won, lost float64
	for _, tr := range a.Trades {
		switch {
		case tr.PnL > 0:
			st.Wins++
			won += tr.PnL
		case tr.PnL < 0:
			st.Losses++
			lost -= tr.PnL
		}
	}
	if st.TotalTrades > 0 {
		st.WinRate = float64(st.Wins) / float64(st.TotalTrades) * 100
	}
	switch {
	case won <= 0:
	case lost <= 0:
		st.ProfitFactor = won
	default:
		st.ProfitFactor = won / lost
	}
	if peak := max(a.PeakEquity, equity); peak > 0 {
		st.MaxDrawdown = max(st.MaxDrawdown, (peak-equity)/peak*100)
	}
	st.EquityCurve = slices.Clone(a.Curve)
	if len(a.Positions) > 0 && validPrice(price) {
		st.EquityCurve = append(st.EquityCurve, equity)
	}
	return st
}
