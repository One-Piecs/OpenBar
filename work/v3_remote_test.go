package main

import (
	"path/filepath"
	"testing"
)

func TestRemoteChartRequiresExplicitCAAndToken(t *testing.T){
	t.Setenv("OPENBAR_V3_HUB_URL","https://192.168.4.5:44431")
	t.Setenv("LB_HUB_TOKEN","local-token-not-for-remote")
	t.Setenv("OPENBAR_V3_LAN_TOKEN","")
	t.Setenv("OPENBAR_V3_LAN_CA_FILE","")
	v:=newV3ChartFeed(false)
	if c,e:=v.client(1);e==nil{c.Close();t.Fatal("local token fell back to remote")}
	t.Setenv("OPENBAR_V3_LAN_TOKEN","remote-token-12345678901234567890")
	t.Setenv("OPENBAR_V3_LAN_CA_FILE",filepath.Join(t.TempDir(),"missing.pem"))
	v=newV3ChartFeed(false)
	if c,e:=v.client(1);e==nil{c.Close();t.Fatal("missing CA admitted")}
	v.base="http://127.0.0.1:44131"
	if c,e:=v.client(1);e!=nil||c.ReadOnlyRemote(){t.Fatal("loopback changed",e)}else{c.Close()}
}
