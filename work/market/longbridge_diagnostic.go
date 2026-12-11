package market

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
)

func safeHubDiagnosticCode(code string)string{
	if len(code)>64{return ""}
	for _,r:=range code{if !(r>='A'&&r<='Z'||r>='0'&&r<='9'||r=='_'){return ""}}
	return code
}

// HubDiagnostic intentionally excludes raw server messages, URLs and tokens.
func HubDiagnostic(err error)string{
	if err==nil{return ""}
	var status hubStatusError
	if errors.As(err,&status){
		s:=fmt.Sprintf("HTTP %d",status.status)
		if status.code!=""{s+=" "+status.code}
		if status.upstreamCode!=0{s+=fmt.Sprintf(" (%d)",status.upstreamCode)}
		return s
	}
	if errors.Is(err,errHubResync){return "ENDPOINT_RESYNC"}
	if errors.Is(err,errHubUnverifiedCandles){return "UNVERIFIED_CANDLES"}
	if errors.Is(err,context.DeadlineExceeded){return "TIMEOUT"}
	if errors.Is(err,context.Canceled){return "CANCELLED"}
	var ne net.Error
	if errors.As(err,&ne)&&ne.Timeout(){return "TIMEOUT"}
	if strings.Contains(err.Error(),"empty"){return "EMPTY_CANDLES"}
	return "HUB_REQUEST_FAILED"
}
