//go:build !packed

// Package web holds the pages built into the program.
package web

import "embed"

// FS holds the shared files, the phone page, what it and the editor load only
// when needed, the editor and the setup page.
//
//go:embed shared phone extra admin setup
var FS embed.FS
