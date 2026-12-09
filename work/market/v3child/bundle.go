package v3child

import (
	"crypto/sha256"
	"encoding/hex"
)

// Set only by the audited bundled candidate build. A digest by itself
// cannot authorize a payload; require actual embedded bytes and hash them.
var bundledSHA256 string

func BundleDigest()(string,bool){
	if len(bundledBinary)==0||len(bundledBinary)>MaxBinary||!hex64.MatchString(bundledSHA256){return "",false}
	h:=sha256.Sum256(bundledBinary)
	if hex.EncodeToString(h[:])!=bundledSHA256{return "",false}
	return bundledSHA256,true
}
