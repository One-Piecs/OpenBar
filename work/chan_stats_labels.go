package main

import (
	"strings"

	"candle/lang"
)

// Presentation only. Never replace the stored version/cohort key.
func chanLegacyJournalVersion(version string) bool {
	parts:=strings.Split(version," / ")
	return len(parts)>0&&parts[len(parts)-1]=="legacy-partial"
}

// Group number distinguishes two cohorts sharing a model release but
// differing in an analysis rule, regime, or journal protocol.
func chanStatsGroupLabel(version string,group int,direction bool)string{
	parts:=strings.Split(version," / ")
	index:=0
	if direction{index=1}
	model:=""
	if index<len(parts)&&strings.HasPrefix(parts[index],"forecast-"){
		model=strings.TrimPrefix(parts[index],"forecast-")
		for _,c:=range model{
			if !(c>='0'&&c<='9'||c=='.'){model="";break}
		}
	}
	if !direction&&chanLegacyJournalVersion(version){
		if model!=""{return lang.F("旧版记录 · V%s · 组%d",model,group)}
		return lang.F("旧版记录 · 组%d",group)
	}
	if model!=""{return lang.F("预判模型 V%s · 组%d",model,group)}
	return lang.F("预判模型 · 组%d",group)
}
