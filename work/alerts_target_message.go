package main

import (
	"strconv"
	"strings"
)

func (a *application) alertTargetMessage(target string) string {
	tag, rest, ok := strings.Cut(target, ":")
	if !ok || tag != "cond" {
		return ""
	}
	id, item, ok := strings.Cut(rest, ":")
	if !ok {
		return ""
	}
	indID, err := strconv.ParseInt(id, 10, 64)
	if err != nil {
		return ""
	}
	index, err := strconv.Atoi(item)
	if err != nil || index < 0 {
		return ""
	}
	ind := a.indicatorByID(indID)
	if ind == nil {
		return ""
	}
	kind, ok := kindOf(ind.Kind)
	if !ok || kind.script == nil || index >= len(kind.script.Alerts) {
		return ""
	}
	return kind.script.Alerts[index].Message
}
