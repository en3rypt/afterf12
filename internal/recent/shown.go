package recent

// Shown is what a phone says it shows.
type Shown struct {
	Profile string // its ID
	Pinned  bool   // the phone stays on it, whatever app is in front
}

// Showing notes what device shows now, in place of what it showed before.
func (l *Log) Showing(device string, s Shown) {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.shown == nil {
		l.shown = map[string]Shown{}
	}
	l.shown[device] = s
}

// Gone notes that device is not connected any more, from the present time. What
// it showed is forgotten.
func (l *Log) Gone(device string) {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.left == nil {
		l.left = map[string]int64{}
	}
	l.left[device] = l.now().UnixMilli()
	delete(l.shown, device)
}

// Phone returns what device shows, empty if it has not said, and when it was
// last connected, 0 if that is not known.
func (l *Log) Phone(device string) (shown Shown, left int64) {
	if l == nil {
		return Shown{}, 0
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.shown[device], l.left[device]
}
