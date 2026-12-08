package v3feed

import (
	"bytes"
	"encoding/json"
	"io"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Wire responses are bounded by the caller before decoding. Unlike Go's
// default JSON decoder, reject duplicate object keys (including case-folded
// aliases), invalid UTF-8, multiple top-level values and deep nesting.
// Keep disk format validation separate for backwards compatibility.
func decodeWire(raw []byte,out any)bool{
	if !utf8.Valid(raw){return false}
	d:=json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if !walkWire(d,0){return false}
	if _,e:=d.Token();e!=io.EOF{return false}
	return decodeExact(raw,out)
}

// Match Unicode simple-fold equivalence used by encoding/json for
// case-insensitive struct fields, including escaped key spellings.
func foldWireKey(s string)string{
	return strings.Map(func(r rune)rune{
		best:=r
		for n:=unicode.SimpleFold(r);n!=r;n=unicode.SimpleFold(n){if n<best{best=n}}
		return best
	},s)
}
func walkWire(d *json.Decoder,depth int)bool{
	if depth>32{return false}
	t,e:=d.Token()
	if e!=nil{return false}
	delim,ok:=t.(json.Delim)
	if !ok{return true}
	switch delim{
	case '{':
		seen:=make(map[string]struct{})
		for d.More(){
			key,e:=d.Token()
			s,ok:=key.(string)
			if e!=nil||!ok{return false}
			s=foldWireKey(s)
			if _,ok=seen[s];ok{return false}
			seen[s]=struct{}{}
			if !walkWire(d,depth+1){return false}
		}
		end,e:=d.Token()
		return e==nil&&end==json.Delim('}')
	case '[':
		for d.More(){if !walkWire(d,depth+1){return false}}
		end,e:=d.Token()
		return e==nil&&end==json.Delim(']')
	default:return false
	}
}
