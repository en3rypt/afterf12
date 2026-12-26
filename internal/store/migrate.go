package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"

	"deck/internal/model"
)

// migrations changes a configuration from the version of its key to the next
// one.
var migrations = map[int]func(map[string]any) error{
	// Version 2 added Codex. The phone is asked unless the user says otherwise.
	1: func(doc map[string]any) error {
		settings, ok := doc["settings"].(map[string]any)
		if !ok {
			return errors.New("no settings")
		}
		settings["codex"] = map[string]any{"ask": true}
		return nil
	},
	// Version 3 added the look. The default is how the deck looked before.
	2: func(doc map[string]any) error {
		settings, ok := doc["settings"].(map[string]any)
		if !ok {
			return errors.New("no settings")
		}
		settings["look"] = map[string]any{"style": model.StyleMatte, "theme": model.ThemeGraphite}
		return nil
	},
	// Version 4 added Git. Its status stays on this computer and is shown;
	// GitHub is asked only once the user says so.
	3: func(doc map[string]any) error {
		settings, ok := doc["settings"].(map[string]any)
		if !ok {
			return errors.New("no settings")
		}
		settings["git"] = map[string]any{"show": true, "github": false}
		return nil
	},
}

// migrate brings data from the version from to the current one.
func migrate(data []byte, from int) ([]byte, error) {
	var doc map[string]any
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	if err := dec.Decode(&doc); err != nil {
		return nil, err
	}
	for v := from; ; v++ {
		step, ok := migrations[v]
		if !ok {
			return nil, fmt.Errorf("no migration from version %d", v)
		}
		if err := step(doc); err != nil {
			return nil, err
		}
		doc["version"] = v + 1
		if v+1 >= model.ConfigVersion {
			return json.Marshal(doc)
		}
	}
}
