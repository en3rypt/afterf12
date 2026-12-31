package main

// The script keys, spec 68.3: what the program gives the runner of their
// commands, and the runs of the editor's test.

import (
	"context"
	"slices"
	"sync"
	"time"

	"deck/internal/macro"
	"deck/internal/model"
	"deck/internal/script"
)

// scriptOptions returns what the runner is made of.
func (a *app) scriptOptions() script.Options {
	return script.Options{
		Run:      a.macros.RunScript,
		Active:   a.macrosConnected,
		OnChange: a.publishWidgets,
		Log:      a.log,
	}
}

// macrosConnected reports whether a phone that may run macros is connected.
// Without one no script starts by itself.
func (a *app) macrosConnected() bool {
	return slices.ContainsFunc(a.hub.Devices(), func(id string) bool {
		return model.Allows(a.store.May(id), model.MayMacros)
	})
}

// publishWidgets sends what the script keys show to the hub. The runner calls it
// one call at a time.
func (a *app) publishWidgets() {
	views := a.scripts.Views()
	items := make(map[string]model.WidgetView, len(views))
	for id, v := range views {
		items[id] = model.WidgetView(v)
	}
	a.hub.SetWidgets(items)
}

// scriptKeys are the script keys of a configuration that can run: an unfinished
// one has no command yet, or none that was meant to run.
func scriptKeys(c model.Config) []script.Key {
	var keys []script.Key
	for _, profile := range c.Profiles {
		for _, page := range profile.Pages {
			for _, key := range page.Keys {
				if key.Action.Type != model.ActWidgetScript || key.Draft {
					continue
				}
				k := script.Key{ID: key.ID, Text: key.Action.Script,
					Every: time.Duration(key.Action.Every) * time.Second, Off: key.Off}
				i := slices.IndexFunc(c.Projects, func(p model.Project) bool { return p.ID == key.Action.Project })
				if i >= 0 {
					k.Project = &c.Projects[i]
				}
				keys = append(keys, k)
			}
		}
	}
	return keys
}

// scriptTests are the runs of the editor's test, which quitting waits for. The
// runner knows nothing of them, and Stop of the macros does not end them.
type scriptTests struct {
	mu   sync.Mutex // held to add a run and to wait for the runs
	runs sync.WaitGroup
}

// testScript runs s for the editor. The run ends with ctx, which is the editor's
// request, and with the program.
func (a *app) testScript(ctx context.Context, s macro.Script) (macro.Output, error) {
	a.tests.mu.Lock()
	// Under the lock: a run that is added is one that wait sees.
	if err := a.ctx.Err(); err != nil {
		a.tests.mu.Unlock()
		return macro.Output{}, err
	}
	a.tests.runs.Add(1)
	a.tests.mu.Unlock()
	defer a.tests.runs.Done()

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer context.AfterFunc(a.ctx, cancel)()
	return a.macros.RunScript(ctx, s)
}

// wait returns when no test runs any more. The program's context has ended, so
// that no further one starts.
func (t *scriptTests) wait() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.runs.Wait()
}
