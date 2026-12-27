//go:build !darwin

package input

import "deck/internal/platform"

// Elsewhere nothing can be sent, and every check says so.

func post(Event) error { return platform.ErrUnsupported }

// Ask does nothing on this system.
func Ask() {}

// Allowed reports false on this system.
func Allowed() bool { return false }

func held() bool { return false }

func passwordField() bool { return true }

func readLayout() (Layout, error) { return Layout{}, platform.ErrUnsupported }

// Info returns the empty value on this system.
func Info() platform.InputInfo { return platform.InputInfo{} }
