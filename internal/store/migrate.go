package store

import (
	"bytes"
	"encoding/json"
	"fmt"

	"deck/internal/model"
)

// migrations changes a configuration from the version of its key to the next
// one.
var migrations = map[int]func(map[string]any) error{}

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
