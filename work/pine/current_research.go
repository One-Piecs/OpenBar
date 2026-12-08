package pine

import (
	"encoding/hex"
	"errors"
	"strings"

	"candle/market"
	"candle/market/v3feed"
	"candle/research"
)

// CurrentResearchContext is a single diagnostic evaluation on the last
// admitted projected bar. It does not attest to historical availability,
// and the owner must guard publication against projection changes.
type CurrentResearchContext struct {
	identity v3feed.ProjectionIdentity
	ticker string
	last market.Bar
	comparison research.Comparison
}

func researchHex(s string,n int)bool{
	b,e:=hex.DecodeString(s)
	return e==nil&&len(b)==n&&hex.EncodeToString(b)==s
}

func NewCurrentResearchContext(id v3feed.ProjectionIdentity,ticker string,interval v3feed.Interval,last market.Bar,at int64,chanLeg,waveLeg *research.Leg)(*CurrentResearchContext,error){
	if !researchHex(id.Analysis.Epoch,16)||id.Analysis.Generation==0||
		!strings.HasPrefix(id.Basis,"forward-factor-v1:")||!researchHex(strings.TrimPrefix(id.Basis,"forward-factor-v1:"),32)||
		!researchHex(id.FactorRecordSHA256,32)||!researchHex(id.InputSHA256,32)||ticker==""||
		interval.Start<0||interval.End<=interval.Start||last.T<interval.Start||last.T>=interval.End||
		last.T>at||last.Finality!=market.FinalityUnknown{
		return nil,errors.New("invalid current research context")
	}
	c:=research.Compare(chanLeg,waveLeg)
	for _,v:=range []research.Component{c.Chan,c.Wave}{
		if v.Leg!=nil&&(v.Leg.From.OpenAt<interval.Start||v.Leg.To.OpenAt>last.T){
			return nil,errors.New("current research geometry outside input")
		}
	}
	return &CurrentResearchContext{id,ticker,last,c},nil
}

func currentResearchAt(m *Machine)*CurrentResearchContext{
	c:=m.env.Current
	if c==nil||m.env.Archive!=nil||m.env.Replay!=nil||m.parent!=nil||m.s==nil||m.s.IsStrategy||
		len(m.bars)!=1||m.i!=0||m.bars[0]!=c.last||m.env.Ticker!=c.ticker||
		m.env.Period!="1"||m.env.IntervalMs!=60000||m.env.WaveMode!="unavailable"||m.env.LastClosed{
		return nil
	}
	return c
}

func initCurrentResearchBuiltins(){
	number:=func(get func(research.Comparison)*int)*bfn{
		return &bfn{compile:func(_ *compiler,_ []cx,_ *callX)(cx,error){
			eval:=func(m *Machine)float64{
				c:=currentResearchAt(m)
				if c==nil{return nan}
				v:=get(c.comparison)
				if v==nil{return nan}
				return float64(*v)
			}
			out:=numX(eval)
			out.hist=func(m *Machine,back int)float64{
				if back!=0{return nan}
				return eval(m)
			}
			return out,nil
		}}
	}
	builtinFuncs["chan.current_direction"]=number(func(c research.Comparison)*int{return c.Chan.Direction})
	builtinFuncs["wave.current_direction"]=number(func(c research.Comparison)*int{return c.Wave.Direction})
	builtinFuncs["fusion.current_relation"]=number(func(c research.Comparison)*int{return c.Code})
}
