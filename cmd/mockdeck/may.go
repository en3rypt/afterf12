package main

import (
	"fmt"
	"net/http"
	"slices"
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

// told is the rights a phone is told: those it has, but typing only over an
// encrypted connection. The caller holds the lock.
func (m *mock) told(device string) model.List[string] {
	may := m.mayOf(device)
	if m.encrypted() {
		return may
	}
	return slices.DeleteFunc(slices.Clone(may), func(right string) bool { return right == model.MayType })
}

// isEncrypted is encrypted for a caller that does not hold the lock.
func (m *mock) isEncrypted() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.encrypted()
}

// allows reports whether the phone that sent r has the right.
func (m *mock) allows(r *http.Request, need string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return model.Allows(m.mayOf(deviceOf(r)), need)
}
