//go:build !darwin

package repo

// There is no sandbox to run Git in here, so there is no Git status.
const sandboxPath = ""
