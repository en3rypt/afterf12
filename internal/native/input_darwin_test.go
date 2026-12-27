package native

// The name of an app for "Only in …", spec 92.4. The lists of apps are read, and
// the sender has a stand-in for every call of the system: nothing is sent.

import (
	"slices"
	"testing"

	"deck/internal/osx/apps"
	"deck/internal/osx/input"
	"deck/internal/platform"
)

// pressElsewhere presses a shortcut and a text key that name the app with the ID,
// with another app in front, and returns why nothing was sent.
func pressElsewhere(t *testing.T, id string) (keys, text error) {
	t.Helper()
	no := func() bool { return false }
	yes := func() bool { return true }
	sender := input.New(input.Options{
		On:       yes,
		Front:    func() (platform.App, bool) { return platform.App{ID: "com.example.in-front"}, true },
		Name:     appName,
		Allowed:  yes,
		Password: no,
		Held:     no,
		Layout:   func() (input.Layout, error) { return input.Layout{}, nil },
		Post: func(input.Event) error {
			t.Error("something was sent")
			return nil
		},
	})
	return sender.Keys(t.Context(), "cmd+p", id), sender.Text(t.Context(), "x", false, id)
}

// An app that neither runs nor is installed is not found, and its ID is not
// told.
func TestNameOfNoApp(t *testing.T) {
	const id = "com.example.MARK-no-app"
	if name := appName(id); name != "" {
		t.Errorf("name %q", name)
	}
	keys, text := pressElsewhere(t, id)
	for _, err := range []error{keys, text} {
		if err == nil || err.Error() != "App not found" {
			t.Errorf("%v, want App not found", err)
		}
	}
}

// An app that is installed and does not run is named.
func TestNameOfInstalledApp(t *testing.T) {
	installed, err := apps.Installed()
	if err != nil {
		t.Fatal(err)
	}
	running := apps.Running()
	i := slices.IndexFunc(installed, func(a platform.App) bool {
		return a.Name != "" && !slices.ContainsFunc(running, func(r platform.App) bool { return r.ID == a.ID })
	})
	if i < 0 {
		t.Skip("every installed app runs")
	}
	app := installed[i]
	keys, text := pressElsewhere(t, app.ID)
	for _, err := range []error{keys, text} {
		if err == nil || err.Error() != "Only in "+app.Name {
			t.Errorf("%v, want Only in %s", err, app.Name)
		}
	}
}
