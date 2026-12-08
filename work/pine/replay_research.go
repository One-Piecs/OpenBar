package pine

import (
	"errors"
	"strings"

	"candle/market"
	"candle/market/v3feed"
	"candle/research"
)

// ReplayResearchContext admits one recomputed geometry diagnostic at a
// pinned recorded observation. The owner validates the journal and computes
// the legs; this constructor is not independent journal authentication.
type ReplayResearchContext struct{
	journalSHA256 string
	sequence int
	identity v3feed.ProjectionIdentity
	ticker string
	last market.Bar
	comparison research.Comparison
}

func NewReplayResearchContext(pin string,sequence int,id v3feed.ProjectionIdentity,ticker string,interval v3feed.Interval,last market.Bar,at int64,a,b *research.Leg)(*ReplayResearchContext,error){
	if !researchHex(pin,32)||sequence<1||sequence>v3feed.MaxJournalRecords||
		!researchHex(id.Analysis.Epoch,16)||id.Analysis.Generation==0||
		!strings.HasPrefix(id.Basis,"forward-factor-v1:")||!researchHex(strings.TrimPrefix(id.Basis,"forward-factor-v1:"),32)||
		!researchHex(id.FactorRecordSHA256,32)||!researchHex(id.InputSHA256,32)||ticker==""||
		interval.Start<0||interval.End<=interval.Start||last.T<interval.Start||last.T>=interval.End||last.T>at||
		last.Finality!=market.FinalityUnknown{return nil,errors.New("invalid recorded research context")}
	c:=research.Compare(a,b)
	for _,v:=range []research.Component{c.Chan,c.Wave}{
		if v.Leg!=nil&&(v.Leg.From.OpenAt<interval.Start||v.Leg.To.OpenAt>last.T){return nil,errors.New("recorded geometry outside input")}
	}
	return &ReplayResearchContext{pin,sequence,id,ticker,last,c},nil
}

func replayResearchAt(m *Machine)*ReplayResearchContext{
	c:=m.env.Replay
	if c==nil||m.env.Archive!=nil||m.env.Current!=nil||m.parent!=nil||m.s==nil||m.s.IsStrategy||
		len(m.bars)!=1||m.i!=0||m.bars[0]!=c.last||m.env.Ticker!=c.ticker||
		m.env.Period!="1"||m.env.IntervalMs!=60000||m.env.WaveMode!="unavailable"||m.env.LastClosed{return nil}
	return c
}

func initReplayResearchBuiltins(){
	number:=func(get func(research.Comparison)*int)*bfn{
		return &bfn{compile:func(_ *compiler,_ []cx,_ *callX)(cx,error){
			eval:=func(m *Machine)float64{
				c:=replayResearchAt(m)
				if c==nil{return nan}
				v:=get(c.comparison)
				if v==nil{return nan}
				return float64(*v)
			}
			out:=numX(eval)
			out.hist=func(m *Machine,back int)float64{if back!=0{return nan};return eval(m)}
			return out,nil
		}}
	}
	builtinFuncs["chan.replay_direction"]=number(func(c research.Comparison)*int{return c.Chan.Direction})
	builtinFuncs["wave.replay_direction"]=number(func(c research.Comparison)*int{return c.Wave.Direction})
	builtinFuncs["fusion.replay_relation"]=number(func(c research.Comparison)*int{return c.Code})
}
