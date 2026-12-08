package main

import (
	"context"
	"math"
	"reflect"
	"time"

	"candle/market"
	"candle/pine"
	"candle/research"
)

type researchArchivePine struct {
	Mode          string `json:"mode"`
	AvailableAt   int64  `json:"available_at"`
	ChanDirection *int   `json:"chan_direction"`
	WaveDirection *int   `json:"wave_direction"`
	FusionCode    *int   `json:"fusion_code"`
}

// This fixed diagnostic is the only script executed by the archive bridge.
// It is evaluated on one actual observed bar, but reported at SavedAt, not
// plotted at its historical label. No arbitrary strategy or alert execution.
const archiveDiagnostic = "//@version=6\nindicator(\"Archived geometry diagnostic\")\nplot(research.mode() == \"archived_geometry\" ? 1 : 0)\nplot(chan.archive_direction())\nplot(wave.archive_direction())\nplot(fusion.archive_relation())\nplot(wave.mode() == \"unavailable\" ? 1 : 0)"

func attachResearchFusion(ctx context.Context, out *researchReport, frame market.ResearchFrame) error {
	if out.Identity != frame.Identity {
		return market.ErrResearchUnavailable
	}
	var chanLeg, waveLeg *research.Leg
	if n := len(out.Pens); n > 0 {
		l := out.Pens[n-1]
		chanLeg = &research.Leg{From: research.Point{OpenAt: l.From.OpenAt, Price: l.From.Price}, To: research.Point{OpenAt: l.To.OpenAt, Price: l.To.Price}}
	}
	if n := len(out.Wave); n >= 2 && out.WaveStatus == "reconstructed" {
		a, b := out.Wave[n-2], out.Wave[n-1]
		waveLeg = &research.Leg{From: research.Point{OpenAt: a.OpenAt, Price: a.Price}, To: research.Point{OpenAt: b.OpenAt, Price: b.Price}}
	}
	out.Fusion = research.Compare(chanLeg, waveLeg)
	if len(frame.Bars) == 0 {
		return ctx.Err()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	last := frame.Bars[len(frame.Bars)-1]
	a, err := pine.NewArchiveContext(frame.Identity, last, chanLeg, waveLeg, time.UnixMilli(frame.Identity.SavedAt))
	if err != nil {
		return err
	}
	s, err := pine.Compile(archiveDiagnostic)
	if err != nil {
		return err
	}
	m := s.Run(nil, []market.Bar{last}, nil, 0, pine.Env{Ticker: frame.Identity.Pin.Symbol, Period: "1", IntervalMs: 60000, WaveMode: "unavailable", Archive: a})
	if m.Err != nil {
		return m.Err
	}
	if len(m.Plots) != 5 {
		return market.ErrResearchUnavailable
	}
	for _, v := range m.Plots {
		if len(v) != 1 {
			return market.ErrResearchUnavailable
		}
	}
	if m.Plots[0][0] != 1 || m.Plots[4][0] != 1 {
		return market.ErrResearchUnavailable
	}
	for _, v := range m.Plots[1:4] {
		if !math.IsNaN(v[0]) && v[0] != -1 && v[0] != 0 && v[0] != 1 {
			return market.ErrResearchUnavailable
		}
	}
	nullable := func(v float64) *int {
		if math.IsNaN(v) {
			return nil
		}
		n := int(v)
		return &n
	}
	p := &researchArchivePine{Mode: "archived_geometry", AvailableAt: frame.Identity.SavedAt, ChanDirection: nullable(m.Plots[1][0]), WaveDirection: nullable(m.Plots[2][0]), FusionCode: nullable(m.Plots[3][0])}
	if !reflect.DeepEqual(p.ChanDirection, out.Fusion.Chan.Direction) || !reflect.DeepEqual(p.WaveDirection, out.Fusion.Wave.Direction) || !reflect.DeepEqual(p.FusionCode, out.Fusion.Code) {
		return market.ErrResearchUnavailable
	}
	out.PineArchive = p
	return ctx.Err()
}
