// Package web holds the pages built into the program.
package web

import "embed"

// FS holds the shared files, the phone page, the editor and the setup page.
//
//go:embed shared phone admin setup
var FS embed.FS
