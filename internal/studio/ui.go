package studio

import (
	"embed"
)

//go:embed index.html
var IndexHTML string

//go:embed assets/*.js assets/*.mjs assets/*.css
var browserAssets embed.FS
