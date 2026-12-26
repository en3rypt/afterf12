package claudecli

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"time"
)

// The managed settings sources. They are variables so that tests can move them.
var (
	managedSettingsPath = "/Library/Application Support/ClaudeCode/managed-settings.json"
	managedPlistPath    = "/Library/Managed Preferences/com.anthropic.claudecode.plist"
)

const plutilLimit = 5 * time.Second

// Policy says whether hooks in settingsPath can run: "blocked", "managed" or
// "ok". It only reads.
func Policy(ctx context.Context, settingsPath string) string {
	managed := false

	data, err := os.ReadFile(managedSettingsPath)
	if !errors.Is(err, fs.ErrNotExist) {
		managed = true
		if err == nil && blocksHooks(data) {
			return "blocked"
		}
	}

	if _, err := os.Stat(managedPlistPath); !errors.Is(err, fs.ErrNotExist) {
		managed = true
		// A plist that cannot be converted only counts as managed.
		if data, err := convertPlist(ctx, managedPlistPath); err == nil && blocksHooks(data) {
			return "blocked"
		}
	}

	if data, err := os.ReadFile(settingsPath); err == nil && isTrue(data, "disableAllHooks") {
		return "blocked"
	}
	if managed {
		return "managed"
	}
	return "ok"
}

// blocksHooks reports whether managed settings stop our hooks from running.
func blocksHooks(data []byte) bool {
	return isTrue(data, "allowManagedHooksOnly") || isTrue(data, "disableAllHooks")
}

// isTrue reports whether data is an object whose member key is true.
func isTrue(data []byte, key string) bool {
	var members map[string]json.RawMessage
	if json.Unmarshal(data, &members) != nil {
		return false
	}
	return string(members[key]) == "true"
}

func convertPlist(ctx context.Context, path string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, plutilLimit)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/usr/bin/plutil", "-convert", "json", "-o", "-", path)
	cmd.WaitDelay = pipeDelay
	return cmd.Output()
}
