// Package input sends keys on macOS: a shortcut, a text or a media key, each
// only after the checks that come before every key. It asks for macOS's
// permission only when Ask is called.
//
// In a test program nothing can be sent: the one function that reaches macOS's
// post refuses there.
package input
