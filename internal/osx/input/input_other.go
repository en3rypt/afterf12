//go:build !darwin

package input

import "errors"

var errUnsupported = errors.New("unsupported on this system")

// Elsewhere nothing can be sent, and every check says so.

func post(Event) error { return errUnsupported }

// Ask does nothing on this system.
func Ask() {}

// Allowed reports false on this system.
func Allowed() bool { return false }

func held() bool { return false }

func passwordField() bool { return true }

func readLayout() (Layout, error) { return Layout{}, errUnsupported }
