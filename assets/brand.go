// Package assets embeds OmniMail's native icon and the small web mark.
package assets

import _ "embed"

//go:embed app-icon.png
var AppIcon []byte

//go:embed mark.png
var Mark []byte
