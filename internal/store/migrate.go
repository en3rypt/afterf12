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
	// Version 5 added the sizes of keys. Every key was one cell.
	4: func(doc map[string]any) error {
		for _, profile := range objects(doc["profiles"]) {
			for _, page := range objects(profile["pages"]) {
				for _, key := range objects(page["keys"]) {
					key["w"], key["h"] = 1, 1
				}
			}
		}
		return nil
	},
	// Version 6 added the conversation view and the usage limits. Both are off.
	5: func(doc map[string]any) error {
		settings, ok := doc["settings"].(map[string]any)
		if !ok {
			return errors.New("no settings")
		}
		settings["talk"] = map[string]any{"keep": false}
		settings["usage"] = map[string]any{"codex": false}
		return nil
	},
	// Version 7 added the reasons for a denial. There are none yet.
	6: func(doc map[string]any) error {
		doc["reasons"] = []any{}
		return nil
	},
	// Version 8 added script keys. An older file has none, so nothing changes;
	// the number makes an older program refuse the file.
	7: func(map[string]any) error {
		return nil
	},
	// Version 9 added switching off a key, a macro or a prompt. In an older file
	// nothing is off, so nothing changes; the number makes an older program, which
	// would run what is switched off, refuse the file.
	8: func(map[string]any) error {
		return nil
	},
	// Version 10 added notifications on a locked phone. They are off.
	9: func(doc map[string]any) error {
		settings, ok := doc["settings"].(map[string]any)
		if !ok {
			return errors.New("no settings")
		}
		settings["push"] = map[string]any{"on": false}
		return nil
	},
	// Version 11 added keys that type and press shortcuts. They are off.
	10: func(doc map[string]any) error {
		settings, ok := doc["settings"].(map[string]any)
		if !ok {
			return errors.New("no settings")
		}
		settings["input"] = map[string]any{"on": false}
		return nil
	},
	// Version 12 added unfinished keys. An older file has none, so nothing
	// changes; the number makes an older program, which would refuse such a key
	// or worse, refuse the file.
	11: func(map[string]any) error {
		return nil
	},
	// Version 13 made a page 18 places, four of them kept for requests.
	12: toEighteen,
	// Version 14 added styles of one's own and the clock. There are none, no
	// style is worn, and the clock is the phone's.
	13: func(doc map[string]any) error {
		settings, ok := doc["settings"].(map[string]any)
		if !ok {
			return errors.New("no settings")
		}
		// A file without a look is not one to complete: Validate refuses it.
		if look, ok := settings["look"].(map[string]any); ok {
			look["wear"] = ""
		}
		doc["styles"] = []any{}
		settings["clock"] = ""
		return nil
	},
}

// objects returns the objects in the list v. Anything else is left for the
// decoding that follows to judge.
func objects(v any) []map[string]any {
	list, _ := v.([]any)
	var out []map[string]any
	for _, item := range list {
		if object, ok := item.(map[string]any); ok {
			out = append(out, object)
		}
	}
	return out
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
