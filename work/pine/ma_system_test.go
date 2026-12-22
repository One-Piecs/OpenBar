package pine

import (
	"fmt"
	"os"
	"slices"
	"testing"
)

func TestMASystemCombinedSignalsAndBacktest(t *testing.T) {
	src, err := os.ReadFile("../indicators/ma_system.pine")
	if err != nil {
		t.Fatal(err)
	}
	s, err := Compile(string(src))
	if err != nil {
		t.Fatal(err)
	}
	if !s.IsStrategy || len(s.Alerts) != 8 {
		t.Fatalf("strategy=%v alerts=%d", s.IsStrategy, len(s.Alerts))
	}
	prices := make([]float64, 403)
	for i := range prices {
		prices[i] = 100
	}
	for i := 399; i < len(prices); i++ {
		prices[i] = 110
	}
	bars := closes(prices...)
	bars[401].L = 80
	m := s.Run(nil, bars, nil, 0, Env{IntervalMs: 60000, Period: "1", Tick: 0.01, LastClosed: true})
	if m.Err != nil {
		t.Fatal(m.Err)
	}
	if m.ShapeVals[0][399] != 1 || m.AlertVals[0][399] != 1 {
		t.Fatalf("missing candidate and alert at signal close")
	}
	if m.Strategy == nil || len(m.Strategy.Trades) == 0 {
		t.Fatalf("missing simulated trade: %+v", m.Strategy)
	}
	trade := m.Strategy.Trades[0]
	if trade.EntryBar != 400 || trade.ExitBar != 401 {
		t.Fatalf("unexpected fill bars: %+v", trade)
	}
	oldTitles := []string{"均线组合", "均线类型", "自定义快线", "自定义慢线", "自定义趋势线", "第三条均线趋势过滤", "慢线方向过滤", "慢线斜率回看", "入场模式", "交易方向", "回踩确认有效K线数", "回踩确认要求同向实体", "ATR周期", "快慢线最小间距/ATR（0关闭）", "回踩确认距快线最大ATR（0关闭）", "启用已收盘高周期确认", "高周期（须大于图表周期）", "限制美东入场时段", "美东时段末强平/禁新仓（仅策略执行平仓）", "显示第三条趋势线", "趋势背景", "信号标记", "状态面板", "状态面板位置"}
	titles := make([]string, len(oldTitles))
	for i := range titles {
		titles[i] = s.Inputs[i].Title
	}
	if !slices.Equal(titles, oldTitles) {
		t.Fatalf("old input order changed: %v", titles)
	}
}

func TestMASystemIndicatorAndStrategyPlotsAgree(t *testing.T) {
	var scripts [2]*Script
	for i, name := range []string{"ma_system", "strat_ma_system"} {
		src, err := os.ReadFile("../indicators/" + name + ".pine")
		if err != nil {
			t.Fatal(err)
		}
		scripts[i], err = Compile(string(src))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	bars := testBars(600)
	for preset := 0; preset < 6; preset++ {
		var runs [2]*Machine
		for i, script := range scripts {
			params := make([]float64, len(script.Inputs))
			for j, input := range script.Inputs {
				params[j] = input.Def
			}
			params[0] = float64(preset)
			runs[i] = script.Run(nil, bars, params, 0, Env{IntervalMs: 60000, Period: "1", Tick: 0.01, LastClosed: true})
			if runs[i].Err != nil {
				t.Fatalf("preset %d script %d: %v", preset, i, runs[i].Err)
			}
		}
		for plot := 0; plot < 3; plot++ {
			for bar := range bars {
				if a, b := runs[0].Plots[plot][bar], runs[1].Plots[plot][bar]; !near(a, b) {
					t.Fatalf("preset %d plot %d bar %d: %g != %g", preset, plot, bar, a, b)
				}
			}
		}
	}
}

func TestMASystemSignalsRequireClosedBar(t *testing.T) {
	src, err := os.ReadFile("../indicators/ma_system.pine")
	if err != nil {
		t.Fatal(err)
	}
	s, err := Compile(string(src))
	if err != nil {
		t.Fatal(err)
	}
	prices := make([]float64, 400)
	for i := range prices {
		prices[i] = 100
	}
	prices[len(prices)-1] = 200
	for _, closed := range []bool{false, true} {
		m := s.Run(nil, closes(prices...), nil, 0, Env{IntervalMs: 60000, Period: "1", Tick: 0.01, LastClosed: closed})
		if m.Err != nil {
			t.Fatal(m.Err)
		}
		want := 0.0
		if closed {
			want = 1
		}
		last := len(prices) - 1
		if got := m.ShapeVals[0][last]; got != want {
			t.Fatalf("closed=%v: long start marker %g, want %g", closed, got, want)
		}
		if got := m.AlertVals[0][last]; got != want {
			t.Fatalf("closed=%v: long start alert %g, want %g", closed, got, want)
		}
	}
}

func TestMASystemPanelPosition(t *testing.T) {
	for _, tc := range []struct {
		name       string
		defaultPos int
	}{
		{"ma_system", PosBottomRight},
		{"strat_ma_system", PosBottomLeft},
	} {
		src, err := os.ReadFile("../indicators/" + tc.name + ".pine")
		if err != nil {
			t.Fatal(err)
		}
		s, err := Compile(string(src))
		if err != nil {
			t.Fatal(err)
		}
		params := make([]float64, len(s.Inputs))
		index := -1
		for i, input := range s.Inputs {
			params[i] = input.Def
			if input.Title == "状态面板位置" {
				index = i
			}
		}
		if index < 0 {
			t.Fatalf("%s: panel position input missing", tc.name)
		}
		for option, want := range []int{PosBottomRight, PosMiddleRight, PosBottomLeft, PosMiddleLeft, PosTopRight, PosTopLeft} {
			params[index] = float64(option)
			m := s.Run(nil, testBars(400), params, 0, Env{IntervalMs: 60000, Period: "1", Tick: .01, LastClosed: true})
			if m.Err != nil {
				t.Fatal(m.Err)
			}
			if tables := m.Tables(); len(tables) != 1 || tables[0].Position != want {
				t.Fatalf("%s option %d: tables %+v", tc.name, option, tables)
			}
		}
		params[index] = s.Inputs[index].Def
		m := s.Run(nil, testBars(400), params, 0, Env{IntervalMs: 60000, Period: "1", Tick: .01, LastClosed: true})
		if tables := m.Tables(); len(tables) != 1 || tables[0].Position != tc.defaultPos {
			t.Fatalf("%s default: %+v", tc.name, tables)
		}
	}
}

func TestMASystemMarkerModeAndExitLabels(t *testing.T) {
	src, err := os.ReadFile("../indicators/ma_system.pine")
	if err != nil {
		t.Fatal(err)
	}
	s, err := Compile(string(src))
	if err != nil {
		t.Fatal(err)
	}
	inputIdx := func(title string) int {
		for i, in := range s.Inputs {
			if in.Title == title {
				return i
			}
		}
		t.Fatalf("missing input %q", title)
		return -1
	}
	defParams := func() []float64 {
		p := make([]float64, len(s.Inputs))
		for i, in := range s.Inputs {
			p[i] = in.Def
		}
		return p
	}
	markModeIdx := inputIdx("标记显示")
	useTPIdx := inputIdx("启用固定止盈")
	if s.Inputs[markModeIdx].Def != 0 {
		t.Fatalf("default marker mode = %g, want 0 (候选信号)", s.Inputs[markModeIdx].Def)
	}
	if len(s.Shapes) != 7 || s.Shapes[4].Text != "SL" || s.Shapes[5].Text != "TP" || s.Shapes[6].Text != "Exit" {
		t.Fatalf("unexpected exit shapes: %+v", s.Shapes)
	}

	// SL exit on bar 401.
	prices := make([]float64, 405)
	for i := range prices {
		prices[i] = 100
	}
	for i := 399; i < len(prices); i++ {
		prices[i] = 110
	}
	slBars := closes(prices...)
	slBars[401].L = 80
	mSL := s.Run(nil, slBars, defParams(), 0, Env{IntervalMs: 60000, Period: "1", Tick: 0.01, LastClosed: true})
	if mSL.Err != nil {
		t.Fatal(mSL.Err)
	}
	if mSL.ShapeVals[4][401] != 1 || mSL.ShapeVals[5][401] != 0 || mSL.ShapeVals[6][401] != 0 {
		t.Fatalf("expected SL at bar 401: SL=%g TP=%g Exit=%g", mSL.ShapeVals[4][401], mSL.ShapeVals[5][401], mSL.ShapeVals[6][401])
	}

	// TP exit on bar 401 when fixed take-profit is enabled.
	tpBars := closes(prices...)
	tpBars[401].H = 200
	tpParams := defParams()
	tpParams[useTPIdx] = 1
	mTP := s.Run(nil, tpBars, tpParams, 0, Env{IntervalMs: 60000, Period: "1", Tick: 0.01, LastClosed: true})
	if mTP.Err != nil {
		t.Fatal(mTP.Err)
	}
	if mTP.ShapeVals[5][401] != 1 || mTP.ShapeVals[4][401] != 0 || mTP.ShapeVals[6][401] != 0 {
		t.Fatalf("expected TP at bar 401: SL=%g TP=%g Exit=%g", mTP.ShapeVals[4][401], mTP.ShapeVals[5][401], mTP.ShapeVals[6][401])
	}

	// Compare candidate vs submitted-only entry markers on a series with repeated pullbacks while in position.
	wave := testBars(650)
	cand := s.Run(nil, wave, defParams(), 0, Env{IntervalMs: 60000, Period: "1", Tick: 0.01, LastClosed: true})
	filledParams := defParams()
	filledParams[markModeIdx] = 1
	filled := s.Run(nil, wave, filledParams, 0, Env{IntervalMs: 60000, Period: "1", Tick: 0.01, LastClosed: true})
	if cand.Err != nil || filled.Err != nil {
		t.Fatalf("errs: cand=%v filled=%v", cand.Err, filled.Err)
	}
	count := func(vals []float64) int {
		n := 0
		for _, v := range vals {
			if v == 1 {
				n++
			}
		}
		return n
	}
	candEntries := count(cand.ShapeVals[0]) + count(cand.ShapeVals[1])
	filledEntries := count(filled.ShapeVals[0]) + count(filled.ShapeVals[1])
	if filledEntries == 0 || filledEntries >= candEntries {
		t.Fatalf("expected submitted-only entries (%d) strictly between 0 and candidate entries (%d)", filledEntries, candEntries)
	}
	exitSum := count(filled.ShapeVals[4]) + count(filled.ShapeVals[5]) + count(filled.ShapeVals[6])
	if exitSum != len(filled.Strategy.Trades) {
		t.Fatalf("exit marks (%d) != closed trades (%d)", exitSum, len(filled.Strategy.Trades))
	}
	// Verify active close (Exit) fires at least once on a sharp reversal.
	revPrices := make([]float64, 460)
	for i := range revPrices {
		revPrices[i] = 100
	}
	for i := 399; i < 420; i++ {
		revPrices[i] = 110
	}
	for i := 420; i < len(revPrices); i++ {
		revPrices[i] = 108
	}
	revParams := defParams()
	revParams[inputIdx("初始止损ATR倍数")] = 1.5
	revParams[inputIdx("启用ATR跟踪保护")] = 0
	rev := s.Run(nil, closes(revPrices...), revParams, 0, Env{IntervalMs: 60000, Period: "1", Tick: 0.01, LastClosed: true})
	if rev.Err != nil {
		t.Fatal(rev.Err)
	}
	if len(rev.Strategy.Trades) != 1 {
		t.Fatalf("expected one active close trade: %+v", rev.Strategy.Trades)
	}
	trade := rev.Strategy.Trades[0]
	if trade.ExitID != "均线退出" || rev.ShapeVals[6][trade.ExitBar] != 1 || count(rev.ShapeVals[6]) != 1 {
		t.Fatalf("active close marker does not match trade: %+v", trade)
	}
}

func TestMASystemExitLabelsFollowActualFills(t *testing.T) {
	src, err := os.ReadFile("../indicators/ma_system.pine")
	if err != nil {
		t.Fatal(err)
	}
	s, err := Compile(string(src))
	if err != nil {
		t.Fatal(err)
	}
	for _, side := range []int{1, -1} {
		for _, scenario := range []string{"stop", "target", "both"} {
			t.Run(fmt.Sprintf("side_%d_%s", side, scenario), func(t *testing.T) {
				prices := make([]float64, 405)
				for i := range prices {
					prices[i] = 100
				}
				for i := 399; i < len(prices); i++ {
					prices[i] = 100 + float64(side)*10
				}
				bars := closes(prices...)
				params := make([]float64, len(s.Inputs))
				for i, in := range s.Inputs {
					params[i] = in.Def
					if in.Title == "交易方向" && side < 0 {
						params[i] = 1
					}
					if in.Title == "启用固定止盈" && scenario != "stop" {
						params[i] = 1
					}
				}
				if scenario != "target" {
					if side > 0 {
						bars[401].L = 80
					} else {
						bars[401].H = 120
					}
				}
				if scenario != "stop" {
					if side > 0 {
						bars[401].H = 200
					} else {
						bars[401].L = 1
					}
				}
				m := s.Run(nil, bars, params, 0, Env{IntervalMs: 60000, Period: "1", Tick: 0.01, LastClosed: true})
				if m.Err != nil {
					t.Fatal(m.Err)
				}
				if len(m.Strategy.Trades) != 1 {
					t.Fatalf("trades=%+v", m.Strategy.Trades)
				}
				tr := m.Strategy.Trades[0]
				want := 4
				reason := "ATR保护"
				if scenario == "target" {
					want = 5
					reason = "固定目标"
				}
				if tr.Side != side || tr.EntryBar != 400 || tr.ExitBar != 401 || tr.ExitID != reason {
					t.Fatalf("unexpected trade: %+v", tr)
				}
				for i := 4; i <= 6; i++ {
					expected := 0.0
					if i == want {
						expected = 1
					}
					if got := m.ShapeVals[i][tr.ExitBar]; got != expected {
						t.Fatalf("shape %d = %v, want %v; trade=%+v", i, got, expected, tr)
					}
				}
			})
		}
	}
}
