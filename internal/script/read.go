package script

import (
	"math"
	"regexp"
	"strconv"
	"strings"

	"deck/internal/agent"
	"deck/internal/macro"
	"deck/internal/model"
)

const (
	maxLines = 6
	maxRunes = 80 // of a line
)

// The states of View.State.
const (
	stateOK  = "ok"
	stateBad = "bad"
)

// valueMark is the line that sets the bar. A line that only looks like it is
// text.
var valueMark = regexp.MustCompile(`^@value (-?[0-9]+(?:\.[0-9]+)?)$`)

// View is what a script key shows.
type View struct {
	Lines   model.List[string] // at most 6
	Value   *int               // of the bar, 0 to 100
	State   string             // "", "ok" or "bad"
	Error   string             // of the last run
	At      int64              // of the last good run in Unix ms, 0: none
	Running bool               // started by a tap
}

// Read turns the end of one run into what the key shows. A run that failed gives
// its Error only. Only the standard output counts. At and Running are not set.
// A line of text loses the blanks on both sides; a mark has to stand at the start
// of its line.
func Read(o macro.Output) View {
	switch {
	case o.Flooded:
		return View{Error: "Printed too much"}
	case o.TimedOut:
		return View{Error: "Timed out"}
	case o.Code < 0: // a signal ended it
		return View{Error: "Didn't work"}
	case o.Code != 0:
		return View{Error: "Exit code " + strconv.Itoa(o.Code)}
	}
	var v View
	for _, line := range o.Out {
		line = strings.TrimRight(line, " \t")
		if m := valueMark.FindStringSubmatch(line); m != nil {
			f, _ := strconv.ParseFloat(m[1], 64) // too large a number is infinite
			n := int(math.Round(min(max(f, 0), 100)))
			v.Value = &n
			continue
		}
		switch line {
		case "":
		case "@state " + stateOK:
			v.State = stateOK
		case "@state " + stateBad:
			v.State = stateBad
		default:
			if len(v.Lines) < maxLines {
				v.Lines = append(v.Lines, shorten(agent.Visible(strings.TrimLeft(line, " \t"))))
			}
		}
	}
	if len(v.Lines) == 0 {
		v.Lines = model.List[string]{"Done"}
	}
	return v
}

// shorten cuts s after 80 characters.
func shorten(s string) string {
	n := 0
	for i := range s {
		if n == maxRunes {
			return s[:i]
		}
		n++
	}
	return s
}
