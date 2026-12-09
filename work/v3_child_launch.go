package main

import (
	"errors"
	"flag"
	"io"
	"path/filepath"
	"strings"

	"candle/market/v3child"
)

const v3ChildHubCommit = "1a8bd0a072b87c60f1af744b1a2bcb6184c0f6d8"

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
	if e:=fs.Parse(args[1:]);e!=nil||fs.NArg()!=0||!*stopped||!filepath.IsAbs(o.Binary)||!filepath.IsAbs(o.Config)||len(o.SHA256)!=64{
		return nil,errors.New("usage: OpenBar --v3-local-hub -binary ABS_PATH -sha256 TRUSTED_DIGEST -env-file ABS_PATH -confirm-owner-stopped")
	}
	return o,nil
}
