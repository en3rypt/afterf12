package actions

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"deck/internal/model"
)

// The layout says that a key is off when the key, its macro or its prompt is, and
// lists no prompt that is off (spec 72.3).
func TestLayoutOff(t *testing.T) {
	offKeys := func(c model.Config) []string {
		var ids []string
		for _, profile := range BuildLayout(c, 1, func(string) string { return "" }).Profiles {
			for _, page := range profile.Pages {
				for _, key := range page.Keys {
					if key.Off {
						ids = append(ids, key.ID)
					}
				}
			}
		}
		slices.Sort(ids)
		return ids
	}
	prompts := func(c model.Config) []string {
		var ids []string
		for _, p := range BuildLayout(c, 1, func(string) string { return "" }).Prompts {
			ids = append(ids, p.ID)
		}
		return ids
	}

	c := fixture(t)
	// What the fixture may hold that is switched off already is taken out.
	for i := range c.Profiles {
		c.Profiles[i].Pages = slices.DeleteFunc(c.Profiles[i].Pages, func(p model.Page) bool { return p.ID == "template" })
	}
	c.Macros = slices.DeleteFunc(c.Macros, func(m model.Macro) bool { return m.Off })
	c.Prompts = slices.DeleteFunc(c.Prompts, func(p model.Prompt) bool { return p.Off })
	if got := offKeys(c); len(got) != 0 {
		t.Fatalf("off without anything switched off: %v", got)
	}
	// The member is absent from a key that is on.
	data, err := json.Marshal(BuildLayout(c, 1, func(string) string { return "" }))
	if err != nil || strings.Contains(string(data), `"off"`) {
		t.Errorf("the layout: %v, %s", err, data)
	}

	macros := &c.Profiles[0].Pages[slices.IndexFunc(c.Profiles[0].Pages, func(p model.Page) bool { return p.ID == "macros" })]
	at := func(id string) *model.Key {
		return &macros.Keys[slices.IndexFunc(macros.Keys, func(k model.Key) bool { return k.ID == id })]
	}
	// A key of its own, the key of a macro and the key of a prompt. The claude.new
	// key's prompt is a text, which names no stored prompt, also if it looks like one.
	at("k_url").Off = true
	c.Macros[1].Off = true // m_test, of k_test
	c.Prompts[0].Off = true
	at("k_new").Action.Prompt = c.Prompts[0].ID
	if got, want := offKeys(c), []string{"k_prompt", "k_test", "k_url"}; !slices.Equal(got, want) {
		t.Errorf("off: %v, want %v", got, want)
	}
	if got, want := prompts(c), []string{"pr_review"}; !slices.Equal(got, want) {
		t.Errorf("prompts: %v, want %v", got, want)
	}

	c.Prompts[1].Off = true
	if got := prompts(c); len(got) != 0 {
		t.Errorf("prompts: %v", got)
	}
}
