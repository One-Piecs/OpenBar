#!/usr/bin/env python3
"""M1 raw OHLCV reference — actual pinned chan.py step/fresh, no copied engine.
Synthetic inputs only, no user OHLCV. MIT reference Copyright (c) 2022 Memos.
"""
import json
import math
import os
import pathlib
import subprocess
import sys
import time
from chanpy_reference import PIN, load_profile, validate_bars, smoke, digest, require

def fixtures():
    for name,n in (("waves",320),("trend_dense",360),("flat",48)):
        rows=[]
        for i in range(n):
            if name=="waves":
                c=100+i*.03+9*math.sin(i/7)+14*math.sin(i/29)
            elif name=="trend_dense":
                c=100+i*.025+(12-abs(i%24-12))*.9+(45-abs(i%90-45))*.34
            else:
                c=100
            t=1704067200000+i*60000
            rows.append(dict(t=t,availableAt=t+60000,o=c,h=c+.5,l=c-.5,c=c,v=1000+i))
        validate_bars(rows)
        yield name,rows
    for name in ("long_owner_up","long_owner_down"):
        prices=[105,90,120,95,110,100,123,102,135,130,140,110,120,90,112,83,101,76,111,94]
        if name=="long_owner_down": prices=[240-c for c in prices]
        rows=[]
        for i in range((len(prices)-1)*8+1):
            j=min(i//8,len(prices)-2)
            c=prices[j]+(prices[j+1]-prices[j])*(i-j*8)/8
            t=1704067200000+i*60000
            rows.append(dict(t=t,availableAt=t+60000,o=c,h=c+.1,l=c-.1,c=c,v=1000))
        validate_bars(rows)
        yield name,rows

def main():
    if len(sys.argv)!=3: raise SystemExit("usage: chanpy_m1_raw.py pinned-reference output.json")
    root=pathlib.Path(sys.argv[1]).resolve()
    require(subprocess.check_output(["git","-C",str(root),"rev-parse","HEAD"],text=True).strip()==PIN,"wrong reference")
    require(not subprocess.check_output(["git","-C",str(root),"status","--porcelain"],text=True).strip(),"dirty reference")
    os.environ["TZ"]="UTC"
    time.tzset()
    sys.dont_write_bytecode=True
    sys.path.insert(0,str(root))
    profile=load_profile()
    cases=[]
    for name,bars in fixtures():
        for mode in ("normal","over_seg"):
            result=smoke(profile,bars,mode,"full_area")
            cases.append(dict(name=name+"-"+mode,kind="synthetic",symbol="TEST",interval="1m",
                              session="synthetic",inputSHA256=digest(bars),bars=bars,**result))
            print("Raw Python",name,mode,"prefixes",len(bars),"step/fresh differences",len(result["differentPrefixes"]),flush=True)
    out=dict(schemaVersion=1,referenceCommit=PIN,algorithmVersion="advanced-mvp/1.0.0",cases=cases)
    pathlib.Path(sys.argv[2]).write_text(json.dumps(out,sort_keys=True,separators=(",",":"),allow_nan=False)+"\n",encoding="utf-8")
if __name__=="__main__":main()
