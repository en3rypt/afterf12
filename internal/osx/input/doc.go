// Package input sends keys on macOS: a shortcut or a text, only after the checks
// that come before every key, and a media key, after the switch and the
// permission. It asks for macOS's permission only when Ask is called.
//
// In a test program nothing can be sent: the one function that reaches macOS's
// post refuses there.
package input
