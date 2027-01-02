package template

import (
	"reflect"
	"strings"
	"testing"

	"deck/internal/model"
)

// An unfinished key is not exported, and nothing that only it would need.
func TestExportDraft(t *testing.T) {
	draft := func(id string, slot int, a model.Action) model.Key {
		k := key(id, slot, "Half "+id, a)
		k.Draft = true
		return k
	}
	whole := key("k1", 0, "Lock", model.Action{Type: model.ActSystem, Op: model.OpLock})
	// It has a project, but no mode yet.
	half := draft("k2", 1, model.Action{Type: model.ActClaudeNew, Project: "pj"})
	other := draft("k3", 2, model.Action{Type: model.ActInputKeys, App: "com.apple.Notes"})

	for _, c := range []struct {
		keys []model.Key
		want model.List[string]
	}{
		{[]model.Key{whole}, model.List[string]{}},
		{[]model.Key{whole, half}, model.List[string]{"1 key isn't finished and is left out."}},
		{[]model.Key{whole, half, other}, model.List[string]{"2 keys aren't finished and are left out."}},
	} {
		f := mustExport(t, config(t, nil, keysPage("one", c.keys...)), "one")
		if !reflect.DeepEqual(f.LeftOut, c.want) {
			t.Errorf("%d keys: left out %q, want %q", len(c.keys), f.LeftOut, c.want)
		}
		for _, text := range []string{"Half", "project1", "com.apple.Notes", "draft"} {
			if strings.Contains(f.Text, text) {
				t.Errorf("%d keys: the file holds %q", len(c.keys), text)
			}
		}
		if parts := mustRead(t, f.Text); len(parts.Pages[0].Keys) != 1 {
			t.Errorf("%d keys: %d read back", len(c.keys), len(parts.Pages[0].Keys))
		}
	}
}

// A file that says a key is unfinished is not one this program wrote: the key is
// left out, as one with any field it does not know.
func TestReadDraft(t *testing.T) {
	text := file1(key1(0, `{"type":"claude.approvals"}`), "", "")
	marked := strings.Replace(text, `"slot":2`, `"draft":true,"slot":2`, 1)
	if got := mustRead(t, text); len(got.Pages[0].Keys) != 1 {
		t.Fatalf("without draft: %d keys", len(got.Pages[0].Keys))
	}
	if got := mustRead(t, marked); len(got.Pages[0].Keys) != 0 || len(got.LeftOut) != 1 {
		t.Errorf("with draft: %d keys, %q", len(got.Pages[0].Keys), got.LeftOut)
	}
}
