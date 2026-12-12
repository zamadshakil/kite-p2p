// Package results contains the two archived dashboard datasets.
package results

import _ "embed"

//go:embed baseline/summary.json
var Report []byte

//go:embed v02/dashboard.json
var Measurements []byte
