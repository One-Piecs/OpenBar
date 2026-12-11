#!/usr/bin/env python3
"""Actual pinned raw BSP reference replay of M2 native synthetic witnesses.

Go trace supplies observations, never reference expected. The pinned CChan
is run independently step/fresh on the same raw input. MIT reference
Copyright (c) 2022 Memos. Diagnostic rows are not automatic waivers.
"""
import json
import os
import pathlib
import subprocess
import sys
import time
from chanpy_reference import PIN, load_profile, validate_bars, smoke, digest, require

def main():
    require(len(sys.argv)==4,"usage: chanpy_m2_bsp_raw.py pinned-reference go-evidence.json output.json")
    root=pathlib.Path(sys.argv[1]).resolve()
    require(subprocess.check_output(["git","-C",str(root),"rev-parse","HEAD"],text=True).strip()==PIN,"wrong reference")
    require(not subprocess.check_output(["git","-C",str(root),"status","--porcelain"],text=True).strip(),"dirty reference")
    os.environ["TZ"]="UTC"
    time.tzset()
    sys.dont_write_bytecode=True
    sys.path.insert(0,str(root))
    p=load_profile()
    raw=pathlib.Path(sys.argv[2]).read_bytes()
    cases=json.loads(raw)
    require(isinstance(cases,list) and len(cases)>=14,"missing native witness traces")
    output=[]
    for c in cases:
        cfg=c["Config"]
        # Existing native test data only. Each actual bar/availability
        # preserved in the conversion. No sorting or normalization.
        bars=[dict(t=b["T"],o=b["O"],h=b["H"],l=b["L"],c=b["C"],v=b["V"],availableAt=t)
              for b,t in zip(c["Bars"],c["At"],strict=True)]
        validate_bars(bars)
        trace=c["Trace"]
        require(len(trace)==len(bars)==c["Prefixes"],"incomplete native trace")
        mode=cfg["ZoneMode"]
        metric={"directional_area":"full_area","peak":"peak","full_area":"full_area","slope":"slope"}[cfg["Momentum"]]
        ref=smoke(p,bars,mode,metric)
        differences=[]
        matched=0
        first={}
        for i,(g,r) in enumerate(zip(trace,ref["prefixes"],strict=True)):
            require(g["Prefix"]==r["n"]==i+1,"prefix mismatch")
            # Endpoint, side, main type + variant, and related endpoint.
            # Python has observed records, not MVP historical ConfirmedAt.
            gp=g["Points"] or []
            anchors={b["ID"]:b["EndIndex"] for b in gp if b["Type"] in ("B1","S1")}
            refrows=[]
            for b in r["fresh"]["bsps"]:
                for typ in b["types"]:
                    refrows.append([b["index"],"buy" if b["isBuy"] else "sell",typ,b["related"]])
            gorows=[]
            for b in gp:
                if b["Status"]!="confirmed":continue
                typ=b["Variant"] or b["Type"][1:]
                gorows.append([b["EndIndex"],b["Side"],typ,anchors.get(b["RelatedBSP"])])
            key=lambda row: tuple(-1 if x is None else x for x in row)
            rs={tuple(x) for x in refrows}
            gs={tuple(x) for x in gorows}
            if rs==gs:matched+=1
            else:
                missing=sorted(rs-gs,key=key)
                extra=sorted(gs-rs,key=key)
                for side,rows in (("reference_only",missing),("go_only",extra)):
                    for row in rows:
                        signature=(side,row)
                        first.setdefault(signature,i+1)
                        differences.append(dict(fixture=c["Name"],config=ref["configSHA256"],rule="BSP raw endpoint/type/related",
                            prefix=i+1,firstDifferingPrefix=first[signature],category="REVIEW_REQUIRED",allowed=False,
                            impact=side,reference=list(row) if side=="reference_only" else None,
                            go=list(row) if side=="go_only" else None,test="TestChanAdvancedBSPCausalRawOracle"))
        output.append(dict(fixture=c["Name"],kind="synthetic",inputSHA256=digest(bars),goConfig=cfg,
            comparedPrefixes=len(bars),exactBSPPrefixMatches=matched,
            referenceMetric=metric,reference=ref,discrepancies=differences))
        print("M2 raw BSP",c["Name"],"prefixes",len(bars),"exact BSP sets",matched,
              "discrepancy records",len(differences),"step/fresh differences",len(ref["differentPrefixes"]),flush=True)
    import hashlib
    payload=dict(schemaVersion=1,referenceCommit=PIN,algorithmVersion="advanced-mvp/1.0.0",
                 nativeEvidenceSHA256=hashlib.sha256(raw).hexdigest(),cases=output,
                 purpose="raw reference diagnostics, unresolved differences require review")
    pathlib.Path(sys.argv[3]).write_text(json.dumps(payload,sort_keys=True,separators=(",",":"),allow_nan=False)+"\n",encoding="utf-8")

if __name__=="__main__":main()
