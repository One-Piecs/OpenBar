package main

import (
	"errors"
	"flag"
	"io"
	"path/filepath"
	"strings"

	"candle/market/v3child"
)

const v3ChildHubCommit = "3f63c278378b4d9a76d3eef37e9180a0c442b85c"

// Only the exact first argument can activate the child. No ordinary
// startup, diagnostic or research command implicitly creates an owner.
func parseV3ChildLaunch(args []string)(*v3child.Options,error){
	if len(args)==0{return nil,nil}
	if args[0]!="--v3-local-hub"{
		for _,a:=range args{if strings.HasPrefix(a,"--v3-local-hub"){return nil,errors.New("misplaced V3 local Hub mode")}}
		return nil,nil
	}
	fs:=flag.NewFlagSet("v3-local-hub",flag.ContinueOnError);fs.SetOutput(io.Discard)
	o:=&v3child.Options{Commit:v3ChildHubCommit}
	fs.StringVar(&o.Binary,"binary","","trusted V3 binary")
	fs.StringVar(&o.SHA256,"sha256","","trusted digest")
	fs.StringVar(&o.Config,"env-file","","existing managed configuration")
	stopped:=fs.Bool("confirm-owner-stopped",false,"all other Hub owners stopped and disabled")
	if e:=fs.Parse(args[1:]);e!=nil||fs.NArg()!=0||!*stopped||!filepath.IsAbs(o.Config)||(o.Binary!=""&&(!filepath.IsAbs(o.Binary)||len(o.SHA256)!=64))||(o.Binary==""&&o.SHA256!=""){
		return nil,errors.New("usage: OpenBar --v3-local-hub [-binary ABS_PATH -sha256 TRUSTED_DIGEST] -env-file ABS_PATH -confirm-owner-stopped")
	}
	if o.Binary==""{if _,ok:=v3child.BundleDigest();!ok{return nil,errors.New("no verified embedded Hub; supply the pinned binary and trusted digest")}}
	return o,nil
}
