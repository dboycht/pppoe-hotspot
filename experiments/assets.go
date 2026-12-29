// Package experiments embeds the read-only Windows preflight scripts.
package experiments

import "embed"

//go:embed *.ps1
var Files embed.FS
