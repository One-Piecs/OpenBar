package v3feed

import (
	"context"
	"net/url"
	"strconv"
	"time"
)

// MinuteIntegrity is a bounded diagnostic, not a completeness claim. Quality
// counters cover the Hub repository/process, task counts cover one dataset page.
type MinuteIntegrity struct {
	StaleRejected uint64 `json:"candle_stale_update_rejected"`
	FinalityDowngradeRejected uint64 `json:"candle_finality_downgrade_rejected"`
	OHLCVRegression uint64 `json:"candle_ohlcv_regression_detected"`
	Revisions uint64 `json:"candle_revision_committed"`
	ConfirmedRevisions uint64 `json:"candle_confirmed_revision_committed"`
	RepairTasks int `json:"repair_tasks_on_page"`
	UnresolvedTasks int `json:"unresolved_tasks_on_page"`
	MoreTasks bool `json:"more_tasks"`
	CoverageCertified bool `json:"coverage_certified"`
}

type repairTask struct {
	ID int64 `json:"id"`
	Dataset Dataset `json:"dataset"`
	Interval Interval `json:"interval"`
	Reason string `json:"reason"`
	Generation int64 `json:"generation"`
	RaisedAt int64 `json:"raised_at"`
	Attempts int64 `json:"attempts"`
	AttemptedAt int64 `json:"attempted_at"`
	Status string `json:"status"`
}

func (c *Client) MinuteIntegrity(ctx context.Context,d Dataset)(MinuteIntegrity,error){
	var out MinuteIntegrity
	if !d.valid()||d.Period!="1m"||d.Session!="regular"||d.Basis!="date-v1"{return out,ErrInvalid}
	var q struct{
		Mode string `json:"mode"`
		Certified *bool `json:"coverage_certified"`
		Stale *uint64 `json:"candle_stale_update_rejected"`
		Downgrade *uint64 `json:"candle_finality_downgrade_rejected"`
		Regression *uint64 `json:"candle_ohlcv_regression_detected"`
		Revisions *uint64 `json:"candle_revision_committed"`
		Confirmed *uint64 `json:"candle_confirmed_revision_committed"`
	}
	if e:=c.get(ctx,"/v3/candle-quality",url.Values{},&q);e!=nil{return out,e}
	if q.Mode!="process_local_repository_diagnostic"||q.Certified==nil||*q.Certified||q.Stale==nil||q.Downgrade==nil||q.Regression==nil||q.Revisions==nil||q.Confirmed==nil||*q.Regression>*q.Revisions||*q.Confirmed>*q.Revisions{return out,ErrInvalid}
	const limit=100
	var p struct{
		Dataset Dataset `json:"dataset"`
		Tasks []repairTask `json:"tasks"`
		NextAfter *int64 `json:"next_after"`
	}
	if e:=c.get(ctx,"/v3/repairs",url.Values{"symbol":{d.Symbol},"limit":{strconv.Itoa(limit)}},&p);e!=nil{return out,e}
	if p.Dataset!=d||p.Tasks==nil||len(p.Tasks)>limit{return out,ErrInvalid}
	var prev int64
	unresolved:=0
	for _,t:=range p.Tasks{
		if t.Dataset!=d||t.ID<=prev||!t.Interval.valid()||t.Interval.Start<=0||t.Interval.Start%60000!=0||t.Interval.End%60000!=0||t.RaisedAt<t.Interval.End||t.RaisedAt>time.Now().UnixMilli()||t.Generation<1||t.Attempts<0||t.AttemptedAt<0||(t.Attempts==0)!=(t.AttemptedAt==0){return out,ErrInvalid}
		switch t.Reason{case "disconnect","late_trade","capacity","conflict","epoch_changed","explicit_gap":default:return out,ErrInvalid}
		switch t.Status{
		case "pending","running","interrupted","failed","unverified":unresolved++
		case "reference_verified":
		default:return out,ErrInvalid
		}
		if t.Status!="pending"&&t.Attempts==0{return out,ErrInvalid}
		prev=t.ID
	}
	if p.NextAfter!=nil&&(len(p.Tasks)!=limit||*p.NextAfter!=prev){return out,ErrInvalid}
	return MinuteIntegrity{StaleRejected:*q.Stale,FinalityDowngradeRejected:*q.Downgrade,OHLCVRegression:*q.Regression,Revisions:*q.Revisions,ConfirmedRevisions:*q.Confirmed,RepairTasks:len(p.Tasks),UnresolvedTasks:unresolved,MoreTasks:p.NextAfter!=nil},ctx.Err()
}
