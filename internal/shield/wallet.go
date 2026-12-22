package shield

import _ "embed"

//go:embed risk.js
var Risk []byte

//go:embed watch.js
var watch string

//go:embed status.js
var status []byte

//go:embed popup.js
var popup []byte

//go:embed popup.html
var popupHTML []byte
