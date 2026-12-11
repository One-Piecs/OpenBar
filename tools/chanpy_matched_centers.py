#!/usr/bin/env python3
"""M1 same-structure reference; actual public CZSList/CZS methods.
MIT reference: chan.py (c) 2022 Memos, pinned SHA. Adapter only, no copied engine.
"""
import argparse
import copy
import hashlib
import json
import pathlib
import subprocess
import sys
from types import SimpleNamespace
from chanpy_reference import PIN, load_profile, verify_profile

CASES = [
  {
    "name": "normal-extend-exit",
    "mode": "normal",
    "prices": [
      90,
      120,
      95,
      110,
      100,
      123,
      102,
      135,
      130,
      140
    ],
    "ends": [
      8
    ]
  },
  {
    "name": "normal-touch",
    "mode": "normal",
    "prices": [
      80,
      100,
      90,
      110,
      100,
      120
    ],
    "ends": [
      4
    ]
  },
  {
    "name": "normal-owner-boundary",
    "mode": "normal",
    "prices": [
      90,
      110,
      95,
      125,
      100,
      115,
      85
    ],
    "ends": [
      2,
      5
    ]
  },
  {
    "name": "over-seg-pending",
    "mode": "over_seg",
    "prices": [
      90,
      110,
      95,
      125,
      100,
      115,
      85
    ],
    "ends": [
      2,
      5
    ]
  },
  {
    "name": "over-seg-mirror",
    "mode": "over_seg",
    "prices": [
      110,
      90,
      105,
      75,
      100,
      85,
      115
    ],
    "ends": [
      2,
      5
    ]
  },
  {
    "name": "normal-mirror",
    "mode": "normal",
    "prices": [
      110,
      80,
      105,
      90,
      100,
      77,
      98,
      65,
      70,
      60
    ],
    "ends": [
      8
    ]
  }
]

def main():
    p=argparse.ArgumentParser()
    p.add_argument("reference",type=pathlib.Path)
    p.add_argument("output",type=pathlib.Path)
    args=p.parse_args()
    root=args.reference.resolve()
    assert subprocess.check_output(["git","-C",str(root),"rev-parse","HEAD"],text=True).strip()==PIN
    assert not subprocess.check_output(["git","-C",str(root),"status","--porcelain"],text=True).strip()
    sys.dont_write_bytecode=True
    sys.path.insert(0,str(root))
    from ChanConfig import CChanConfig
    from Common.CEnum import BI_DIR
    from ZS.ZSList import CZSList

    class Pen:
        def __init__(self,i,a,b):
            self.idx=i
            self.a,self.b=a,b
            self.dir=BI_DIR.UP if b>a else BI_DIR.DOWN
            self.is_sure=True
            self.next=None
            self.parent_seg=None
        def _low(self): return min(self.a,self.b)
        def _high(self): return max(self.a,self.b)
        def get_begin_klu(self): return SimpleNamespace(idx=self.idx*5)
        def get_end_klu(self): return SimpleNamespace(idx=(self.idx+1)*5)

    profile=load_profile()
    result=[]
    for case in CASES:
        cfg_input=copy.deepcopy(profile)
        cfg_input["zs_algo"]=case["mode"]
        config=CChanConfig(copy.deepcopy(cfg_input))
        verify_profile(cfg_input,config)
        vals=case["prices"]
        pens=[Pen(i,a,b) for i,(a,b) in enumerate(zip(vals,vals[1:]))]
        for i in range(len(pens)-1): pens[i].next=pens[i+1]
        owners=[]
        first=0
        for last in case["ends"]:
            owner=SimpleNamespace(dir=pens[first].dir,is_sure=True)
            for pen in pens[first:last+1]: pen.parent_seg=owner
            owners.append((owner,first,last))
            first=last+1
        assert first==len(pens)
        zs=CZSList(config.zs_conf)
        if case["mode"]=="normal":
            for owner,first,last in owners:
                zs.clear_free_lst()
                zs.add_zs_from_bi_range(pens[first:last+1],owner.dir,True)
        else:
            for pen in pens: zs.update_overseg_zs(pen)
        expected=[]
        for z in zs:
            a,b=z.begin_bi.idx,z.end_bi.idx
            expected.append({"first":a*5,"last":(b+1)*5,"ZD":z.low,"ZG":z.high,
                             "DD":z.peak_low,"GG":z.peak_high,"sure":z.is_sure})
        result.append(dict(case,expected=expected,
                           configSHA256=hashlib.sha256(json.dumps(cfg_input,sort_keys=True,separators=(",",":")).encode()).hexdigest()))
    out={"schemaVersion":1,"referenceCommit":PIN,"algorithmVersion":"advanced-mvp/1.0.0",
         "kind":"synthetic matched structural adapter","cases":result}
    args.output.write_text(json.dumps(out,indent=2,sort_keys=True,allow_nan=False)+"\n")
    print("Generated actual CZSList structural cases:",len(result))
    for c in result: print(c["name"],c["expected"])
if __name__=="__main__":main()
