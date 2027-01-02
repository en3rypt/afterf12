package store

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"deck/internal/model"
)

// manyReasons returns n reasons with their own IDs.
func manyReasons(n int) model.List[model.Reason] {
	list := model.List[model.Reason]{}
	for i := range n {
		list = append(list, model.Reason{ID: fmt.Sprintf("r_%d", i), Text: "Don't install anything new."})
	}
	return list
}

func TestSavedReasonsStay(t *testing.T) {
	if c := defaults(t); c.Reasons == nil || len(c.Reasons) != 0 {
		t.Errorf("a first run has reasons %#v", c.Reasons)
	}
	twelve := manyReasons(12)
	// The longest text, counted in characters and not in bytes.
	twelve[0].Text = strings.Repeat("é", 200)
	twelve[1].Text = "x"
	// A reason is no prompt and no command: these pass as they are.
	twelve[2].Text = "- not ${this} way, <please> & \"thank you\""
	for _, reasons := range []model.List[model.Reason]{{}, manyReasons(1), twelve} {
		dir := t.TempDir()
		c := defaults(t)
		c.Reasons = reasons
		save(t, open(t, dir), c)
		var file struct {
			Reasons []map[string]string `json:"reasons"`
		}
		if err := json.Unmarshal([]byte(read(t, dir, configName)), &file); err != nil {
			t.Fatal(err)
		}
		if file.Reasons == nil || len(file.Reasons) != len(reasons) {
			t.Fatalf("%d reasons written as %v", len(reasons), file.Reasons)
		}
		for i, r := range reasons {
			if want := map[string]string{"id": r.ID, "text": r.Text}; !reflect.DeepEqual(file.Reasons[i], want) {
				t.Errorf("reason %d written as %v", i, file.Reasons[i])
			}
		}
		got, _ := open(t, dir).Config()
		if !reflect.DeepEqual(got, c) || len(brokenFiles(t, dir, configName)) != 0 {
			t.Errorf("%d reasons read back as %+v", len(reasons), got.Reasons)
		}
	}
}

func TestReasonsRefused(t *testing.T) {
	for _, c := range []struct {
		name    string
		change  func(model.List[model.Reason]) model.List[model.Reason]
		path    string
		message string
	}{
		{"a line break", text(1, "Not this.\nThat."), "reasons[1].text", "Use one line"},
		{"a return", text(1, "Not this.\rThat."), "reasons[1].text", "Use one line"},
		{"a line break at the end", text(0, "Not this.\n"), "reasons[0].text", "Use one line"},
		{"empty", text(2, ""), "reasons[2].text", "Enter the text"},
		{"only blanks", text(2, "  \t "), "reasons[2].text", "Enter the text"},
		{"201 characters", text(0, strings.Repeat("é", 201)), "reasons[0].text", "Too long"},
		{"a 13th", func(model.List[model.Reason]) model.List[model.Reason] { return manyReasons(13) }, "reasons", "Too many"},
		{"no ID", func(l model.List[model.Reason]) model.List[model.Reason] { l[1].ID = ""; return l }, "reasons[1].id", "Not a valid ID"},
		{"an ID twice", func(l model.List[model.Reason]) model.List[model.Reason] { l[2].ID = l[0].ID; return l }, "reasons[2].id", "Used twice"},
	} {
		config := defaults(t)
		config.Reasons = c.change(manyReasons(3))
		if err := Validate(config); err == nil || err.Path != c.path || err.Message != c.message {
			t.Errorf("%s: %v, want %s: %s", c.name, err, c.path, c.message)
		}

		// Nothing is written.
		dir := t.TempDir()
		s := open(t, dir)
		_, rev := s.Config()
		if _, err := s.SaveConfig(config, rev); err == nil || exists(dir, configName) {
			t.Errorf("%s: saved, %v", c.name, err)
		}
	}
}

// text returns a change that gives the reason i the text value.
func text(i int, value string) func(model.List[model.Reason]) model.List[model.Reason] {
	return func(l model.List[model.Reason]) model.List[model.Reason] {
		l[i].Text = value
		return l
	}
}
