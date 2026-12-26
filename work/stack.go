package main

import (
	"slices"

	"github.com/egoist/mygo/ui"

	"candle/lang"
)

// A chart's drawings stack as TradingView's: one over another in the order
// they are kept, the candles among them. Those kept Behind are under the
// candles, the others over them; 视觉顺序 in a drawing's menu moves it a
// step up or down that stack, crossing the candles too, or to its top or
// bottom. Each indicator's pane is a stack of its own, the indicator in the
// candles' place.

// stackMove is a move of 视觉顺序's.
type stackMove int

const (
	toFront stackMove = iota
	forward
	backward
	toBack
)

var stackMoves = []struct {
	move  stackMove
	label string
}{{toFront, "置于顶层"}, {forward, "上移一层"}, {backward, "下移一层"}, {toBack, "置于底层"}}

// candlesID stands for the candles in a stack of drawings' IDs.
const candlesID = 0

// stackOf is ds bottom up by ID, the candles among them.
func stackOf(ds []drawing) []int64 {
	out := make([]int64, 0, len(ds)+1)
	for _, d := range ds {
		if d.Behind {
			out = append(out, d.ID)
		}
	}
	out = append(out, candlesID)
	for _, d := range ds {
		if !d.Behind {
			out = append(out, d.ID)
		}
	}
	return out
}

// restacked is the stack with id moved, and whether it moves.
func restacked(stack []int64, id int64, move stackMove) ([]int64, bool) {
	i := slices.Index(stack, id)
	to := i
	switch move {
	case toFront:
		to = len(stack) - 1
	case forward:
		to = min(i+1, len(stack)-1)
	case backward:
		to = max(i-1, 0)
	case toBack:
		to = 0
	}
	if i < 0 || to == i {
		return stack, false
	}
	out := slices.Delete(slices.Clone(stack), i, i+1)
	return slices.Insert(out, to, id), true
}

// restack moves drawing id of the market shown as move says.
func (a *application) restack(id int64, move stackMove) {
	ds, peers := a.set.Drawings[a.symbol], a.stackPeers(id)
	stack, ok := restacked(stackOf(peers), id, move)
	if !ok {
		return
	}
	a.remember("")
	byID := make(map[int64]drawing, len(peers))
	for _, d := range peers {
		byID[d.ID] = d
	}
	moved := make([]drawing, 0, len(peers))
	behind := true
	for _, sid := range stack {
		if sid == candlesID {
			behind = false
			continue
		}
		d := byID[sid]
		d.Behind = behind
		moved = append(moved, d)
	}
	out := slices.Clone(ds) // the other panes' keep their places
	for i := range out {
		if _, ok := byID[out[i].ID]; ok {
			out[i], moved = moved[0], moved[1:]
		}
	}
	a.set.Drawings[a.symbol] = out
	a.save()
}

// stackPeers are the drawings in the pane of drawing id, bottom up.
func (a *application) stackPeers(id int64) (peers []drawing) {
	d := a.drawingByID(id)
	if d == nil {
		return nil
	}
	pane, shown := a.paneOf(d)
	for _, x := range a.set.Drawings[a.symbol] {
		if p, ok := a.paneOf(&x); p == pane && ok == shown {
			peers = append(peers, x)
		}
	}
	return peers
}

// stackMenu is 视觉顺序 for drawing id: the moves it can make.
func (a *application) stackMenu(m *ui.Menu, id int64) {
	owner := a.cell
	stack := stackOf(a.stackPeers(id))
	m.Submenu(lang.T("视觉顺序"), func(m *ui.Menu) {
		for _, mv := range stackMoves {
			_, moves := restacked(stack, id, mv.move)
			m.Item(lang.T(mv.label)).ID("stack-" + mv.label).Disabled(!moves).OnClick(func() {
				a.on(owner, func() { a.restack(id, mv.move) })
			})
		}
	})
}
