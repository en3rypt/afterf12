// An external test package, so that it can import internal/script, which imports
// the model.
package model_test

import (
	"encoding/json"
	"testing"

	"deck/internal/model"
	"deck/internal/script"
)

// What a script key shows goes into the event as it is: the two types convert
// into one another, which the compiler checks. The names are those of section
// 68.3.
func TestWidgetViewFromScript(t *testing.T) {
	value := 42
	for _, c := range []struct {
		view script.View
		want string
	}{
		{script.View{}, `{"lines":[],"at":0}`},
		{
			script.View{
				Lines: model.List[string]{"42%"}, Value: &value, State: "bad",
				Error: "Timed out", At: 7, Running: true,
			},
			`{"lines":["42%"],"value":42,"state":"bad","error":"Timed out","at":7,"running":true}`,
		},
	} {
		data, err := json.Marshal(model.WidgetView(c.view))
		if err != nil {
			t.Fatal(err)
		}
		if string(data) != c.want {
			t.Errorf("got %s, want %s", data, c.want)
		}
	}
}

// A bar at 0 is a bar, and a key that only runs on a tap says nothing of how
// often.
func TestWidgetJSON(t *testing.T) {
	zero := 0
	for _, c := range []struct {
		value any
		want  string
	}{
		{model.WidgetView{Value: &zero}, `{"lines":[],"value":0,"at":0}`},
		{
			model.Widgets{Rev: 3, Items: map[string]model.WidgetView{"k1": {At: 1}}},
			`{"rev":3,"items":{"k1":{"lines":[],"at":1}}}`,
		},
		{model.Widgets{Items: map[string]model.WidgetView{}}, `{"rev":0,"items":{}}`},
		{model.Action{Type: model.ActWidgetScript, Script: "date"}, `{"type":"widget.script","script":"date"}`},
		{
			model.Action{Type: model.ActWidgetScript, Project: "web", Script: "date", Every: 30},
			`{"type":"widget.script","project":"web","script":"date","every":30}`,
		},
	} {
		data, err := json.Marshal(c.value)
		if err != nil {
			t.Fatal(err)
		}
		if string(data) != c.want {
			t.Errorf("got %s, want %s", data, c.want)
		}
	}
	if model.EvWidgets != "widgets" {
		t.Errorf("EvWidgets = %q", model.EvWidgets)
	}
}
