package main

import (
	"fmt"
	"net/http"
	"strings"

	"deck/internal/model"
)

// The right each session operation needs.
var sessionNeeds = map[string]string{
	"jump": model.MayKeys, "pr": model.MayKeys, "stop": model.MaySessions, "prompt": model.MaySessions, "ack": model.MaySessions,
	"follow": model.MaySessions,
}

var notAllowed = fail(model.ErrForbidden, "Not allowed on this phone")

// parseMay reads the -may flag.
func parseMay(value string) (model.List[string], error) {
	switch value {
	case "full":
		return model.FullControl(), nil
	case "view":
		return model.List[string]{}, nil
	}
	may := model.List[string](strings.Split(value, ","))
	if !model.ValidMay(may) {
		return nil, fmt.Errorf("-may must be full, view or some of %s with commas, not %q",
			strings.Join(model.Rights(), ", "), value)
	}
	return may, nil
}

// mayOf returns the rights of a phone. The mock lets every device ID in, so one
// that is not in the list has those of -may. The caller holds the lock.
func (m *mock) mayOf(device string) model.List[string] {
	if i := m.findDevice(device); i >= 0 {
		return m.devices[i].May
	}
	return m.mayStart
}

// allows reports whether the phone that sent r has the right.
func (m *mock) allows(r *http.Request, need string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return model.Allows(m.mayOf(deviceOf(r)), need)
}
