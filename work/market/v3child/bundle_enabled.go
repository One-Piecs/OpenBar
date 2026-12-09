//go:build v3bundled

package v3child

import _ "embed"

//go:embed bundle/hub.bin
var bundledBinary []byte
