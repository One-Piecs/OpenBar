package pine

import (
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
