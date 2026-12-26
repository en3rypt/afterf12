package claudecli

import (
	"os"
	"path/filepath"
	"testing"
)

func plist(key string) string {
	return `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict><key>` + key + `</key><true/></dict></plist>
`
}

func TestPolicy(t *testing.T) {
	oldSettings, oldPlist := managedSettingsPath, managedPlistPath
	t.Cleanup(func() { managedSettingsPath, managedPlistPath = oldSettings, oldPlist })

	// An empty string means that there is no such file.
	for _, c := range []struct {
		name, managed, plist, settings, want string
	}{
		{"nothing", "", "", "", "ok"},
		{"plain file", "", "", `{"disableAllHooks":false,"allowManagedHooksOnly":true}`, "ok"},
		{"disabled in the file", "", "", `{"disableAllHooks":true}`, "blocked"},
		{"invalid file", "", "", `{`, "ok"},
		{"managed", `{"model":"opus"}`, "", "", "managed"},
		{"managed hooks only", `{"allowManagedHooksOnly":true}`, "", "", "blocked"},
		{"managed disables", `{"disableAllHooks":true}`, "", "", "blocked"},
		{"managed says false", `{"disableAllHooks":false,"allowManagedHooksOnly":"true"}`, "", "", "managed"},
		{"managed invalid", `{`, "", "", "managed"},
		{"managed and disabled in the file", `{}`, "", `{"disableAllHooks":true}`, "blocked"},
		{"plist", "", plist("other"), "", "managed"},
		{"plist hooks only", "", plist("allowManagedHooksOnly"), "", "blocked"},
		{"plist disables", `{}`, plist("disableAllHooks"), "", "blocked"},
		{"plist unreadable", "", "not a plist {", "", "managed"},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			write := func(name, content string) string {
				path := filepath.Join(dir, name)
				if content != "" {
					if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
						t.Fatal(err)
					}
				}
				return path
			}
			managedSettingsPath = write("managed.json", c.managed)
			managedPlistPath = write("managed.plist", c.plist)
			settings := write("settings.json", c.settings)
			if got := Policy(t.Context(), settings); got != c.want {
				t.Errorf("Policy = %q, want %q", got, c.want)
			}
			if c.settings != "" {
				if data, err := os.ReadFile(settings); err != nil || string(data) != c.settings {
					t.Error("the file changed")
				}
			}
		})
	}
}
