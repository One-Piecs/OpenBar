package main

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"candle/chanlun"
	"candle/lang"
	"github.com/egoist/mygo/ui"
)

func chanAdvancedWorkspaceTime(ms int64) string {
	if ms<=0 {return "—"}
	return time.UnixMilli(ms).UTC().Format("2006-01-02 15:04:05 UTC")
}

func chanAdvancedWorkspaceText(c *ui.Context,k palette,text string) {
	ui.Text(c,text).FontSize(11.5).TextColor(k.text).FillWidth()
}

func chanAdvancedWorkspaceTitle(c *ui.Context,k palette,text string) {
	ui.Text(c,text).FontSize(12).FontWeight(600).TextColor(k.text).FillWidth()
}

// Map diagnostics to bounded bilingual explanations rather than displaying
// raw provider errors or internal cancellation strings in the dock.
func chanAdvancedWorkspaceReason(reason string) string {
	switch reason {
	case "manual refresh required": return lang.T("CHAN等待手动刷新")
	case "no loaded peer feed","no trusted sealed peer window","no loaded peer snapshot": return lang.T("CHAN未加载可信联动行情")
	case "source has no verified row-level seal","unsupported peer period","unverified peer source or adjustment": return lang.T("CHAN数据源缺少逐行封口依据")
	case "insufficient verified continuous bars","insufficient historical prefix","insufficient historical peer prefix","historical gap","invalid or unsealed historical row","no raw closed prefix","unordered or duplicate bars": return lang.T("CHAN输入不足或不连续")
	case "market history not trusted","unknown adjustment","no trusted cutoff or seal": return lang.T("CHAN历史数据待核验")
	case "peer window limited": return lang.T("CHAN快照窗口受限")
	case "Advanced calculation failed or mismatched result": return lang.T("CHAN计算失败")
	case "primary changed","peer history or source changed","primary history revised","linked identity changed","linked cutoff changed","stale context","work cancelled","cancelled","indicator deleted","linked owner removed": return lang.T("CHAN来源或输入已变化")
	case "linked context unavailable","no trusted linked cutoff","no trusted current cutoff","Legacy or invalid Advanced configuration","template changed": return lang.T("CHAN配置或观察时刻不可用")
	default: return lang.T("CHAN等待可信已收盘行情")
	}
}

func chanAdvancedWorkspaceStatus(status,reason string)string{
	switch status {
	case "ready":return lang.T("CHAN结构已就绪")
	case "degraded":return lang.T("CHAN仅可信连续后缀")
	case "loading":return lang.T("CHAN正在计算Advanced")
	case "error":return lang.T("CHAN计算失败")
	default:return chanAdvancedWorkspaceReason(reason)
	}
}

// Use the ordinary existing indicator save path only on explicit changes.
// Display flags do not invalidate algorithm identity. Template edits only
// invalidate the linked sidecar; mode/config edits retire both sidecars.
func (a *application) changeChanWorkspaceParam(c *ui.Context,ind *indicator,s *series,j int,value float64)bool{
	if len(ind.Params)!=chanParamStorageCount||j<chanParamEngine||j>=len(ind.Params)||ind.Params[j]==value{return false}
	p:=slices.Clone(ind.Params)
	p[j]=value
	fitted:=slices.Clone(p)
	if !normalizeChanAdvancedParams(p,fitted){return false}
	ind.Params=fitted
	switch j{
	case chanParamEngine,chanParamZoneMode,chanParamMomentum,chanParamDivergenceThreshold:
		s.invalidateChanAdvanced("linked identity changed")
	case chanParamLinkedTemplate,chanParamLinkedHigh,chanParamLinkedMid,chanParamLinkedLow:
		if s.advancedLinked!=nil{s.advancedLinked.invalidate("template changed")}
	}
	a.save()
	c.Invalidate()
	return true
}

func (a *application) chanWorkspaceChoice(c *ui.Context,k palette,ind *indicator,s *series,j int,title string,opts []option){
	chanAdvancedWorkspaceText(c,k,title)
	key:=fmt.Sprintf("chan-advanced-%d-%d",ind.ID,j)
	a.dropdown(c,key,opts,strconv.Itoa(int(ind.Params[j])),func(v string){
		n,err:=strconv.ParseFloat(v,64)
		if err==nil{a.changeChanWorkspaceParam(c,ind,s,j,n)}
	}).FillWidth().MinWidth(0).Label(title)
}

func (a *application) watchChanAdvancedWorkspace(c *ui.Context,t *ui.Theme,k palette,ind *indicator,s *series){
	// Loaded settings are normally already fitted. Preserve the legacy
	// parameter array when inspecting an old fixture; fit only on a click.
	advanced:=len(ind.Params)>chanParamEngine&&ind.Params[chanParamEngine]==1
	chanCard(c,k,func(){
		chanAdvancedWorkspaceTitle(c,k,lang.T("CHAN算法模式"))
		ui.Row(c).FillWidth().Gap(4).Children(func(){
			for i,name:=range []string{"Legacy","Advanced"}{
				btn:=ui.ButtonBase(c.Key("chan-engine-"+name)).Grow(1).Basis(0).MinWidth(0).Height(26).Radius(4).Center().Cursor(ui.CursorPointer).Label(name).Border(1,k.line)
				if (i==1)==advanced{btn.Background(k.field).Border(1,k.accent)}
				btn.Children(func(){ui.Text(c,name).FontSize(11.5).TextColor(k.text)})
				if btn.Clicked(){
					if len(ind.Params)!=chanParamStorageCount{ind.fix()}
					a.changeChanWorkspaceParam(c,ind,s,chanParamEngine,float64(i))
				}
			}
		})
		if advanced {
			if ui.Button(c.Key("chan-advanced-settings"),lang.T("CHAN高级参数")).FillWidth().Clicked(){
				s.advancedSettingsOpen=!s.advancedSettingsOpen
				c.Invalidate()
			}
		}
	})
	if !advanced{return}
	if s.advancedSettingsOpen&&len(ind.Params)==chanParamStorageCount{
		a.watchChanAdvancedSettings(c,k,ind,s)
	}
	result,key,ok:=a.visibleChanAdvancedKey(ind,s)
	if !ok{
		var previous *chanAdvancedRequest
		if s.advanced!=nil{previous=s.advanced.request}
		r,reason:=a.currentChanAdvancedRequest(ind.ID,previous)
		status:="unavailable"
		if r!=nil{
			reason=""
			status="loading"
			if s.advanced!=nil&&s.advanced.hasDesired&&s.advanced.desired==r.key{
				status,reason=s.advanced.status,s.advanced.reason
			}
		}
		chanCard(c,k,func(){
			chanAdvancedWorkspaceTitle(c,k,lang.T("CHAN结构回退Legacy"))
			chanAdvancedWorkspaceText(c,k,chanAdvancedWorkspaceStatus(status,reason))
		})
	}else{
		chanCard(c,k,func(){
			chanAdvancedWorkspaceTitle(c,k,"Advanced · "+result.Identity.Version)
			status:="ready";if key.Scope.DegradedReason!=""{status="degraded"}
			chanAdvancedWorkspaceText(c,k,chanAdvancedWorkspaceStatus(status,key.Scope.DegradedReason))
			chanAdvancedWorkspaceText(c,k,lang.F("CHAN数据截至：%s",chanAdvancedWorkspaceTime(key.AsOf)))
			if key.Scope.DegradedReason!=""{
				chanAdvancedWorkspaceText(c,k,lang.F("CHAN后缀起点：%s",chanAdvancedWorkspaceTime(key.First)))
				chanAdvancedWorkspaceText(c,k,chanAdvancedWorkspaceReason(key.Scope.DegradedReason))
			}
		})
	}
	// Keep the manual action near the top of the scroll body, not below
	// the potentially long BSP evidence list.
	a.watchChanAdvancedLinkedCard(c,t,k,ind,s,ok)
	if ok{
		a.watchChanAdvancedCenter(c,k,result,key)
		a.watchChanAdvancedBSPCard(c,k,result,key,ind.Params)
	}
}

func (a *application) watchChanAdvancedSettings(c *ui.Context,k palette,ind *indicator,s *series){
	defs:=chanAdvancedParamDefs()
	chanCard(c,k,func(){
		chanAdvancedWorkspaceTitle(c,k,lang.T("CHAN高级参数"))
		a.chanWorkspaceChoice(c,k,ind,s,chanParamZoneMode,lang.T("CHAN中枢规则"),defs[chanParamZoneMode-chanLegacyParamCount].opts)
		a.chanWorkspaceChoice(c,k,ind,s,chanParamMomentum,lang.T("CHAN动量指标"),defs[chanParamMomentum-chanLegacyParamCount].opts)
		chanAdvancedWorkspaceText(c,k,lang.T("CHAN背驰阈值"))
		v:=ind.Params[chanParamDivergenceThreshold]
		ui.NumberInput(c.Key("chan-advanced-threshold"),&v,0.50,0.99,0.01).FillWidth().MinWidth(0).Label(lang.T("CHAN背驰阈值"))
		if v!=ind.Params[chanParamDivergenceThreshold]{
			a.changeChanWorkspaceParam(c,ind,s,chanParamDivergenceThreshold,math.Round(v*100)/100)
		}
		for _,j:=range []int{chanParamShowBSP,chanParamShowCandidate}{
			name:=lang.T("CHAN显示BSP")
			if j==chanParamShowCandidate{name=lang.T("CHAN显示候选")}
			on:=ind.Params[j]!=0
			ui.Checkbox(c.Key(fmt.Sprintf("chan-advanced-flag-%d",j)),&on,name).Label(name)
			value:=0.0;if on{value=1}
			if value!=ind.Params[j]{a.changeChanWorkspaceParam(c,ind,s,j,value)}
		}
		chanAdvancedWorkspaceText(c,k,lang.T("CHAN固定参数：MACD 12/26/9，预热35，B2最大回撤0.9999。"))
	})
}

// Choose by latest admitted zone endpoint, not by a live market quote.
func chanWorkspaceLatestZone(result *chanlun.AdvancedResult,key chanAdvancedKey)*chanlun.ZoneMeta{
	var latest *chanlun.ZoneMeta
	if result==nil{return nil}
	for i:=range result.Zones{
		z:=&result.Zones[i]
		if z.Level!="pen"||z.FirstLeg.From<0||z.LastLeg.To<z.FirstLeg.From||z.LastLeg.To>=key.Count||
			z.FormedKnown<z.FirstLeg.From||z.UpdatedKnown<z.LastLeg.To||z.UpdatedKnown<z.FormedKnown||z.UpdatedKnown>=key.Count||
			z.ClosedKnown!=nil&&(*z.ClosedKnown<z.UpdatedKnown||*z.ClosedKnown>=key.Count)||
			!chanAdvancedDrawPrice(z.GG)||!chanAdvancedDrawPrice(z.ZG)||!chanAdvancedDrawPrice(z.ZD)||!chanAdvancedDrawPrice(z.DD)||
			z.DD>z.ZD||z.ZD>=z.ZG||z.ZG>z.GG{continue}
		if latest==nil||z.LastLeg.To>latest.LastLeg.To||z.LastLeg.To==latest.LastLeg.To&&z.ID<latest.ID{latest=z}
	}
	return latest
}

// Caller must have just consumed the keyed visibility gate. The admitted
// last row is identified by Count/offset AND timestamp, not chart last.
func (a *application) chanWorkspaceLastClose(key chanAdvancedKey)(float64,bool){
	owner:=key.Scope.Cell
	if key.Scope.PeerCell!=nil{owner=key.Scope.PeerCell}
	if owner==nil||key.Count<=0||key.Scope.Offset<0{return 0,false}
	rows:=owner.bars
	if owner.replay.active{rows=owner.replay.full}
	if key.Scope.Offset>=len(rows)||key.Count>len(rows)-key.Scope.Offset{return 0,false}
	b:=rows[key.Scope.Offset+key.Count-1]
	return b.C,b.T==key.Last&&chanAdvancedDrawPrice(b.C)
}

func (a *application) chanWorkspaceZonePosition(z *chanlun.ZoneMeta,key chanAdvancedKey)string{
	if z==nil{return "—"}
	price,ok:=a.chanWorkspaceLastClose(key)
	if !ok{return "—"}
	if price>z.ZG{return lang.T("CHAN中枢上方")}
	if price<z.ZD{return lang.T("CHAN中枢下方")}
	return lang.T("CHAN中枢内部")
}

func (a *application) watchChanAdvancedCenter(c *ui.Context,k palette,result *chanlun.AdvancedResult,key chanAdvancedKey){
	chanCard(c,k,func(){
		chanAdvancedWorkspaceTitle(c,k,lang.T("CHAN高级中枢"))
		z:=chanWorkspaceLatestZone(result,key)
		if z==nil{chanAdvancedWorkspaceText(c,k,lang.T("CHAN暂无可确认中枢"));return}
		state:="—"
		switch z.State{
		case "formed":state=lang.T("CHAN已形成")
		case "extending":state=lang.T("CHAN延伸中")
		case "closed":state=lang.T("CHAN已退出")
		case "closed_no_exit":state=lang.T("CHAN结束无有效退出")
		case "pending":state=lang.T("CHAN等待边界确认")
		}
		chanAdvancedWorkspaceText(c,k,lang.T("CHAN笔中枢")+" · "+z.Mode+" · "+state)
		chanAdvancedWorkspaceText(c,k,lang.F("CHAN可见截至：%s",chanAdvancedWorkspaceTime(key.AsOf)))
		// Vertical, wrapping values keep all digits at the minimum dock width.
		for _,item:=range []struct{label string;value float64}{{"GG",z.GG},{"ZG",z.ZG},{"ZD",z.ZD},{"DD",z.DD}}{
			chanAdvancedWorkspaceTitle(c,k,item.label+" "+a.priceText(key.Scope.Symbol,item.value))
		}
		leg:=func(ref *chanlun.LegRef)string{
			if ref==nil{return "—"}
			for _,l:=range result.Chart.Pens{
				if l.From.Index==ref.From&&l.To.Index==ref.To&&l.Known==ref.Known{
					dir:="↑";if l.To.Price<l.From.Price{dir="↓"}
					return dir+" "+a.priceText(key.Scope.Symbol,l.From.Price)+" → "+a.priceText(key.Scope.Symbol,l.To.Price)
				}
			}
			return "—"
		}
		chanAdvancedWorkspaceText(c,k,lang.T("CHAN入笔")+" · "+leg(z.Enter))
		chanAdvancedWorkspaceText(c,k,lang.T("CHAN出笔")+" · "+leg(z.Exit))
		chanAdvancedWorkspaceText(c,k,a.chanWorkspaceZonePosition(z,key))
	})
}

func chanWorkspaceRecentBSP(result *chanlun.AdvancedResult,key chanAdvancedKey,confirmed bool)[]chanlun.BSP{
	var rows []chanlun.BSP
	if result==nil{return rows}
	for _,p:=range result.BSPs{
		switch p.Type{case "B1","B2","B3","S1","S2","S3":default:continue}
		if (strings.HasPrefix(p.Type,"B")&&p.Side!="buy")||(strings.HasPrefix(p.Type,"S")&&p.Side!="sell")||
			p.EndIndex<0||p.EndIndex>=key.Count||p.KnownIndex<p.EndIndex||p.KnownIndex>=key.Count||
			p.EndAt<key.First||p.EndAt>key.Last||p.KnownAt<=p.EndAt||p.KnownAt>key.AsOf||!chanAdvancedDrawPrice(p.Price){continue}
		if confirmed{
			if p.Status!="confirmed"||p.ConfirmedIndex<p.KnownIndex||p.ConfirmedIndex>=key.Count||p.ConfirmedAt<p.KnownAt||p.ConfirmedAt>key.AsOf{continue}
		}else if p.Status!="candidate"||p.ConfirmedIndex!=-1||p.ConfirmedAt!=0{continue}
		rows=append(rows,p)
	}
	slices.SortStableFunc(rows,func(a,b chanlun.BSP)int{
		x,y:=a.ConfirmedAt,b.ConfirmedAt
		if !confirmed{x,y=a.KnownAt,b.KnownAt}
		if x>y{return -1};if x<y{return 1};return strings.Compare(a.ID,b.ID)
	})
	return rows[:min(6,len(rows))]
}

func (a *application) watchChanAdvancedBSPCard(c *ui.Context,k palette,result *chanlun.AdvancedResult,key chanAdvancedKey,params []float64){
	chanCard(c,k,func(){
		chanAdvancedWorkspaceTitle(c,k,lang.T("CHAN最近BSP"))
		chanAdvancedWorkspaceText(c,k,lang.F("CHAN数据截至：%s",chanAdvancedWorkspaceTime(key.AsOf)))
		chanAdvancedWorkspaceText(c,k,lang.T("CHAN当前快照，非交易指令或持久化信号日志。"))
		render:=func(rows []chanlun.BSP,confirmed bool){
			for _,p:=range rows{
				chanDivider(c,k)
				chanAdvancedWorkspaceTitle(c,k,p.Type+" · "+a.priceText(key.Scope.Symbol,p.Price))
				for _,line:=range chanBSPTooltip(chanBSPGroup{confirmed:confirmed,points:[]chanlun.BSP{p}},result.Identity)[1:]{
					chanAdvancedWorkspaceText(c,k,line)
				}
				if p.Variant!=""{chanAdvancedWorkspaceText(c,k,lang.F("CHAN变体：%s",p.Variant))}
				chanAdvancedWorkspaceText(c,k,lang.T("CHAN依赖证据"))
				for _,ref:=range append([]string{p.LegID,p.ZoneID,p.RelatedBSP,p.OwnerID,p.EvidenceHash},append(slices.Clone(p.EvidenceLegIDs),p.ZoneSeedIDs...)...){
					if ref==""{continue}
					// Split long identifiers explicitly, not by truncating
					// evidence. Tooltip provides the original full reference.
					for start:=0;start<len(ref);start+=16{
						ui.Text(c,ref[start:min(start+16,len(ref))]).FontSize(10).TextColor(k.text).FillWidth().Tooltip(ref)
					}
				}
			}
		}
		rows:=chanWorkspaceRecentBSP(result,key,true)
		if len(rows)==0{chanAdvancedWorkspaceText(c,k,lang.T("CHAN暂无确认BSP"))}
		render(rows,true)
		if len(params)>chanParamShowCandidate&&params[chanParamShowCandidate]!=0{
			chanAdvancedWorkspaceTitle(c,k,lang.T("CHAN候选观察"))
			render(chanWorkspaceRecentBSP(result,key,false),false)
		}
	})
}

func (a *application) watchChanAdvancedLinkedCard(c *ui.Context,t *ui.Theme,k palette,ind *indicator,s *series,primaryReady bool){
	chanCard(c,k,func(){
		chanAdvancedWorkspaceTitle(c,k,lang.T("CHAN高级联动"))
		if len(ind.Params)==chanParamStorageCount{
			defs:=chanAdvancedLinkedParamDefs()
			a.chanWorkspaceChoice(c,k,ind,s,chanParamLinkedTemplate,lang.T("CHAN联动模板"),[]option{{"0","CHAN超短线"},{"1","CHAN日内"},{"2","CHAN短线"},{"3","CHAN自定义"}})
			if ind.Params[chanParamLinkedTemplate]==3{
				for i,title:=range []string{lang.T("CHAN大周期"),lang.T("CHAN中周期"),lang.T("CHAN小周期")}{
					j:=chanParamLinkedHigh+i
					var opts []option
					for n,o:=range defs[i+1].opts{
						v:=float64(n)
						if i>0&&v>=ind.Params[j-1]||i<2&&v<=ind.Params[j+1]{continue}
						opts=append(opts,o)
					}
					a.chanWorkspaceChoice(c,k,ind,s,j,title,opts)
				}
				chanAdvancedWorkspaceText(c,k,lang.T("CHAN周期须互异且降序"))
			}
		}
		periods,valid:=chanAdvancedLinkedTemplate(ind.Params)
		if !valid{chanAdvancedWorkspaceText(c,k,lang.T("CHAN周期须互异且降序"));return}
		var views [3]chanAdvancedLinkedView
		busy:=false
		for i,period:=range periods{
			views[i]=a.visibleChanAdvancedLinked(ind,s,period)
			if views[i].status=="loading" {busy=true}
		}
		if busy{
			chanAdvancedWorkspaceText(c,k,lang.T("CHAN高级联动计算中"))
		}else if primaryReady{
			if ui.Button(c.Key("chan-advanced-linked-refresh"),lang.T("CHAN刷新高级联动")).FillWidth().Clicked(){
				a.refreshChanAdvancedLinked(ind,s)
				c.Invalidate()
			}
		}else{
			chanAdvancedWorkspaceText(c,k,lang.T("CHAN当前结果不可用"))
		}
		chanAdvancedWorkspaceText(c,k,lang.T("CHAN联动仅使用已加载的可信收盘数据。"))
		if primary:=a.chanAdvancedLinkedPrimary(s,ind.ID);primary!=nil{
			chanAdvancedWorkspaceText(c,k,lang.F("CHAN观察截止：%s",chanAdvancedWorkspaceTime(a.currentChanAdvancedLinkedCutoff(primary))))
		}
		for i,period:=range periods{
			row:=views[i]
			chanDivider(c,k)
			chanAdvancedWorkspaceTitle(c,k,period+" · "+chanAdvancedWorkspaceStatus(row.status,row.reason))
			if row.result==nil{continue}
			chanAdvancedWorkspaceText(c,k,lang.F("CHAN数据截至：%s",chanAdvancedWorkspaceTime(row.key.AsOf)))
			if row.key.Scope.LoadedAt>0{
				chanAdvancedWorkspaceText(c,k,lang.T("数据读取截至")+" · "+chanAdvancedWorkspaceTime(row.key.Scope.LoadedAt))
			}
			if row.stale{chanAdvancedWorkspaceText(c,k,lang.F("CHAN快照非实时：%s",chanAdvancedWorkspaceTime(row.key.Scope.LoadedAt)))}
			if row.key.Scope.DegradedReason!=""{chanAdvancedWorkspaceText(c,k,lang.F("CHAN后缀起点：%s",chanAdvancedWorkspaceTime(row.key.First)))}
			dir:="—"
			for n:=len(row.result.Chart.Pens)-1;n>=0;n--{
				p:=row.result.Chart.Pens[n]
				if !p.Confirmed{continue}
				dir="↑";if p.To.Price<p.From.Price{dir="↓"};break
			}
			chanAdvancedWorkspaceText(c,k,lang.F("CHAN确认笔方向：%s",dir))
			chanAdvancedWorkspaceText(c,k,lang.T("中枢位置")+" · "+a.chanWorkspaceZonePosition(chanWorkspaceLatestZone(row.result,row.key),row.key))
			bsp:=chanWorkspaceRecentBSP(row.result,row.key,true)
			label:="—";if len(bsp)>0{label=bsp[0].Type+" · "+chanAdvancedWorkspaceTime(bsp[0].ConfirmedAt)}
			chanAdvancedWorkspaceText(c,k,lang.F("CHAN最近确认：%s",label))
		}
	})
}
