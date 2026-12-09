package market

import (
	"context"
	"fmt"
	"testing"
)

func TestMarketRecoveryRequiresOverlappingHistoryPages(t *testing.T){
	for _,tc:=range []struct{name string;pages [][]Bar;budget int;want bool}{
		{"overlap",[][]Bar{{{T:300},{T:400}},{{T:100},{T:200},{T:300}}},2,true},
		{"exclusive",[][]Bar{{{T:300},{T:400}},{{T:100},{T:200}}},2,false},
		{"missing_anchor",[][]Bar{{{T:300},{T:400}},{{T:50},{T:200},{T:300}}},2,false},
		{"budget",[][]Bar{{{T:300},{T:400}}},1,false},
		{"duplicates",[][]Bar{{{T:300},{T:400}},{{T:100},{T:100},{T:300}}},2,false},
	}{
		t.Run(tc.name,func(t *testing.T){
			n:=0
			rows,err:=coverRecoveryAnchor(t.Context(),100,tc.budget,func(_ context.Context,end int64)([]Bar,error){
				if n>=len(tc.pages){return nil,fmt.Errorf("unexpected page")}
				if n>0 && end!=300 {t.Errorf("cursor=%d want exact overlapping boundary",end)}
				p:=tc.pages[n];n++;return p,nil
			})
			if tc.want {
				if err!=nil || len(rows)!=4 || rows[0].T!=100 || rows[3].T!=400 {t.Fatalf("rows=%+v err=%v",rows,err)}
			} else if err==nil || len(rows)!=0 {t.Fatalf("unverified rows accepted: %+v err=%v",rows,err)}
		})
	}
}
