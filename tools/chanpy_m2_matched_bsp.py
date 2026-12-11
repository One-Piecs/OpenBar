#!/usr/bin/env python3
"""Independent same-structure BSP reference via pinned public CZS/CBSPointList APIs.

MIT reference: chan.py (c) 2022 Memos. Synthetic legal pen/owner/member
inputs and raw histogram are authored here, not generated from Go.
This adapter does not construct private CBi/CSeg fields or claim raw OHLCV
confirmation. CZSList formation is tested separately in M1.
"""
import copy
import json
import pathlib
import subprocess
import sys
from types import SimpleNamespace
from chanpy_reference import PIN, load_profile, verify_profile, digest, require

OFFSET = 40
BASE = [90,120,95,110,100,123,102,135,130,140]
SECOND = [90,120,95,110,100,123,102,135,115,125,105,120]
THIRD_B = [90,120,95,110,100,123,102,135,95,100,90,98]
THIRD_A = [90,120,95,110,100,123,102,135,110,125,115,122,105,115,95,108]

def fixtures():
    # All cases specify actual membership and owner endpoints independently
    # of Go. In normal the first seed is 1/3, members 1..5, exit6.
    # Over_seg first three seed members and next-confirmed nonoverlap
    # produce the same core and exit for the selected first-point paths.
    for mode in ("normal","over_seg"):
        for name,ratio in (("weak",.7),("equal",.85),("strong",.86)):
            yield dict(name=mode+"-1-"+name,mode=mode,prices=BASE,ends=[6],ratio=ratio,target="1",
                       positive=ratio<=.85,scope="METRIC_MAP" if name=="equal" else "")
    p=BASE.copy();p[7]=123;p[8]=115
    yield dict(name="equal-extreme",mode="normal",prices=p,ends=[6],ratio=.7,target="1",positive=False,scope="B1_SCOPE")
    p=BASE.copy();p[7]=122;p[8]=115
    yield dict(name="no-new-extreme",mode="normal",prices=p,ends=[6],ratio=.7,target="1",positive=False,scope="")
    for name,price,positive in (("valid",125,True),("valid-deep",130,True),("anchor-touch",135,False),("cap",134.999,False)):
        p=SECOND.copy();p[9]=price
        yield dict(name="2-"+name,mode="normal",prices=p,ends=[6,9],ratio=.7,target="2",positive=positive,scope="")
    for name,price,tail,positive in (("touch",100,98,True),("outside",99,98,True),("failed-first",100.01,98,False),("inside",101,102,False)):
        p=THIRD_B.copy();p[9]=price;p[11]=tail
        yield dict(name="3b-"+name,mode="normal",prices=p,ends=[6,9],ratio=.7,target="3b",positive=positive,
                   scope="B3_SCOPE" if name=="failed-first" else "")
    for name,price,positive in (("touch",115,True),("outside",114,True),("inside",115.01,False),("inside-deep",116,False)):
        p=THIRD_A.copy();p[13]=price
        yield dict(name="3a-"+name,mode="normal",prices=p,ends=[6,11],ratio=.7,target="3a",positive=positive,scope="")

def main():
    require(len(sys.argv)==3,"usage: chanpy_m2_matched_bsp.py reference output")
    root=pathlib.Path(sys.argv[1]).resolve()
    require(subprocess.check_output(["git","-C",str(root),"rev-parse","HEAD"],text=True).strip()==PIN,"wrong reference")
    require(not subprocess.check_output(["git","-C",str(root),"status","--porcelain"],text=True).strip(),"dirty reference")
    sys.dont_write_bytecode=True
    sys.path.insert(0,str(root))
    from ChanConfig import CChanConfig
    from Common.CEnum import BI_DIR, BSP_TYPE
    from ZS.ZS import CZS
    from BuySellPoint.BSPointList import CBSPointList, bsp3_back2zs

    class Pen:
        def __init__(self,i,a,b,hist):
            self.idx=i;self.a=a;self.b=b;self.hist=hist
            self.dir=BI_DIR.UP if b>a else BI_DIR.DOWN
            self.is_sure=True;self.parent_seg=None;self.seg_idx=None;self.bsp=None
        def is_down(self): return self.b<self.a
        def is_up(self): return self.b>self.a
        def _low(self): return min(self.a,self.b)
        def _high(self): return max(self.a,self.b)
        def amp(self): return abs(self.b-self.a)
        def get_end_val(self): return self.b
        def get_begin_klu(self): return SimpleNamespace(idx=OFFSET+self.idx*5)
        def get_end_klu(self): return SimpleNamespace(idx=OFFSET+(self.idx+1)*5)
        def cal_macd_metric(self,algo,is_reverse=False):
            require(algo.name.lower()=="full_area","wrong metric mapping")
            direction=1 if self.is_up() else -1
            a,b=self.get_begin_klu().idx,self.get_end_klu().idx
            return 1e-7+sum(abs(x) for x in self.hist[a:b+1] if direction*x>0)

    class Owner:
        def __init__(self,idx,pens):
            self.idx=idx;self.bi_list=pens;self.start_bi=pens[0];self.end_bi=pens[-1]
            self.dir=pens[0].dir;self.is_sure=True;self.zs_lst=[];self.next=None
            for p in pens: p.parent_seg=self;p.seg_idx=idx
        def is_down(self): return self.dir==BI_DIR.DOWN
        def is_up(self): return self.dir==BI_DIR.UP
        def get_multi_bi_zs_cnt(self): return len(self.zs_lst)
        def get_first_multi_bi_zs(self): return self.zs_lst[0] if self.zs_lst else None
        def get_final_multi_bi_zs(self): return self.zs_lst[-1] if self.zs_lst else None
        def get_multi_bi_zs_lst(self): return self.zs_lst

    def make_zone(pens,first,last,mode):
        seed=[pens[first],pens[first+2]] if mode=="normal" else pens[first:first+3]
        z=CZS(seed,is_sure=True)
        for p in pens[first:last+1]:z.update_zs_end(p)
        z.set_bi_in(pens[first-1]);z.set_bi_out(pens[last+1]);z.set_bi_lst(pens[first:last+1])
        return z

    def shape(z):
        return dict(first=z.begin_bi.get_begin_klu().idx,last=z.end_bi.get_end_klu().idx,
                    entry=z.bi_in.idx,exit=z.bi_out.idx,ZD=z.low,ZG=z.high,DD=z.peak_low,GG=z.peak_high)

    result=[]
    for case in fixtures():
        for mirror in (False,True):
            prices=[260-x for x in case["prices"]] if mirror else case["prices"].copy()
            require(all((prices[i+1]-prices[i])*(prices[i+2]-prices[i+1])<0 for i in range(len(prices)-2)),"nonalternating fixture")
            hist=[0.0]*(len(prices)*5+10+OFFSET)
            sign=-1 if mirror else 1
            hist[OFFSET:OFFSET+6]=[100.0*sign]*6
            hist[OFFSET+30:OFFSET+36]=[100.0*case["ratio"]*sign]*6
            pens=[Pen(i,a,b,hist) for i,(a,b) in enumerate(zip(prices,prices[1:]))]
            owners=[];start=0
            for last in case["ends"]:
                owners.append(Owner(len(owners),pens[start:last+1]));start=last+1
            for i in range(len(owners)-1):owners[i].next=owners[i+1]
            for pen in pens[start:]:pen.seg_idx=len(owners)
            z=make_zone(pens,1,5,case["mode"]);owners[0].zs_lst=[z]
            zones=[z]
            if case["target"]=="3a":
                z2=make_zone(pens,8,10,"normal");owners[1].zs_lst=[z2];zones.append(z2)
            cfg_input=load_profile();cfg_input["zs_algo"]=case["mode"]
            cfg=CChanConfig(copy.deepcopy(cfg_input));verify_profile(cfg_input,cfg)
            ref=CBSPointList(cfg.bs_point_conf)
            conf=cfg.bs_point_conf.GetBSConfig(mirror)
            # Actual public reference first-point structural path, using
            # actual CZS divergence and peak methods (not reimplemented).
            ref.treat_bsp1(owners[0],conf,True)
            anchor=next((x for x in ref.getSortedBspList() if BSP_TYPE.T1 in x.type),None)
            target=case["target"]
            if target!="1":
                require(anchor is not None,"fixture anchor rejected by pinned reference")
                if target=="2":
                    ref.treat_bsp2(owners[0],owners,pens)
                elif target=="3b":
                    ref.treat_bsp3_before(owners,owners[0],owners[1],pens[6],conf,pens,anchor,1)
                    # Actual helper at the immediate retest separately
                    # validates why later search is outside MVP scope.
                    require(bsp3_back2zs(pens[8],z)==(not case["positive"]),"3b boundary disagreement")
                else:
                    ref.treat_bsp3_after(owners,owners[1],conf,pens,anchor,6,1)
                    require(bsp3_back2zs(pens[12],zones[1])==(not case["positive"]),"3a boundary disagreement")
            reference=[dict(end=x.klu.idx,related=x.relate_bsp1.klu.idx if x.relate_bsp1 else None)
                       for x in ref.getSortedBspList() if target in [v.value for v in x.type]]
            expected_end=OFFSET+{"1":7,"2":9,"3b":9,"3a":13}[target]*5
            expected=[dict(end=expected_end,related=None if target=="1" else OFFSET+35)] if case["positive"] else []
            # Expected from frozen explicit boundary fixtures, never Go.
            # Require pinned reference exact endpoint and related agreement
            # except three explicitly named, actually observable deviations.
            if reference!=expected:
                scope=case["scope"]
                if scope=="METRIC_MAP":
                    require(target=="1" and case["ratio"]==.85 and not reference and
                            pens[6].cal_macd_metric(conf.macd_algo)>conf.divergence_rate*pens[0].cal_macd_metric(conf.macd_algo),"unexpected floor difference")
                elif scope=="B1_SCOPE":
                    require(target=="1" and pens[6].b==z.peak_low if mirror else target=="1" and pens[6].b==z.peak_high,"not equal extreme")
                    require(reference==[dict(end=expected_end,related=None)] and not expected,"unexpected equal peak difference")
                elif scope=="B3_SCOPE":
                    require(target=="3b" and not expected and reference==[dict(end=OFFSET+55,related=OFFSET+35)] and
                            bsp3_back2zs(pens[8],z) and not bsp3_back2zs(pens[10],z),"unexpected skipped retest difference")
                else:
                    raise ValueError((case["name"],mirror,reference,expected))
            else:scope=""
            row=dict(case,prices=prices,name=case["name"]+("-buy" if mirror else "-sell"),side="buy" if mirror else "sell",
                     histogram=hist,zones=[shape(x) for x in zones],reference=reference,expected=expected,
                     configSHA256=digest(cfg_input),difference=scope,offset=OFFSET)
            row["inputSHA256"]=digest({k:row[k] for k in ("prices","ends","histogram","zones","offset","mode")})
            result.append(row)
            print("M2 matched BSP",row["name"],"reference",reference,"MVP",expected,"difference",scope,flush=True)
    payload=dict(schemaVersion=1,referenceCommit=PIN,algorithmVersion="advanced-mvp/1.0.0",
                 kind="synthetic matched structural public BSP adapter",cases=result)
    pathlib.Path(sys.argv[2]).write_text(json.dumps(payload,sort_keys=True,indent=2,allow_nan=False)+"\n",encoding="utf-8")
    print("M2 matched BSP actual cases",len(result),flush=True)

if __name__=="__main__":main()
