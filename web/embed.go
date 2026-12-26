// Package web holds the pages built into the program.
package web

import "embed"

// FS holds the shared files, the phone page and the editor.
//
//go:embed shared phone admin
var FS embed.FS
