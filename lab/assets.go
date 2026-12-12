// Package assets holds the offline dashboard's static assets.
package assets

import _ "embed"

//go:embed live.html
var Dashboard []byte

//go:embed measurements.js
var Script []byte

//go:embed measurements.css
var Plots []byte

//go:embed desk.css
var Styles []byte

//go:embed desk.js
var Behavior []byte

//go:embed fonts/manrope.woff2
var Font []byte
