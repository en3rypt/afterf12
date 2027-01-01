package store

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"

	"deck/internal/model"
)

// Rule 162: no key can be on the place of the card, whatever its size.
func TestKeptPlace(t *testing.T) {
	const kept = "This place is kept for requests"
	// Each of the four places, and with each size that fits the grid from there.
	for _, slot := range []int{0, 1, 6, 7} {
		for w := 1; w <= 2; w++ {
			for h := 1; h <= 2; h++ {
				err := Validate(onePage(t, sized("k_1", slot, w, h)))
				if err == nil || err.Path != "profiles[0].pages[0].keys[0].slot" || err.Message != kept {
					t.Errorf("%d×%d at %d: %v, want %q", w, h, slot, err, kept)
				}
			}
		}
	}
	// The places around it are free.
	for _, slot := range []int{2, 8, 12, 13} {
		if err := Validate(onePage(t, sized("k_1", slot, 1, 1))); err != nil {
			t.Errorf("at %d: %v", slot, err)
		}
	}
	// A full page of fourteen keys holds them all.
	var keys []model.Key
	for slot := range model.SlotsPerPage {
		if !model.CardCovers(model.Columns, slot) {
			keys = append(keys, sized(fmt.Sprintf("k_%d", slot), slot, 1, 1))
		}
	}
	if err := Validate(onePage(t, keys...)); len(keys) != 14 || err != nil {
		t.Errorf("%d keys: %v", len(keys), err)
	}
}

// A key has no colour or one of the six words. A page may say where its keys
// came from.
func TestColour(t *testing.T) {
	for _, word := range []string{"", "blue", "sky", "violet", "teal", "pink", "slate"} {
		k := sized("k_1", 2, 1, 1)
		k.Colour = word
		c := onePage(t, k)
		dir := t.TempDir()
		save(t, open(t, dir), c)
		got, _ := open(t, dir).Config()
		if !reflect.DeepEqual(got, c) || len(brokenFiles(t, dir, configName)) != 0 {
			t.Errorf("%q read back as %+v", word, got.Profiles[0].Pages[0].Keys)
		}
	}
	if !slices.Equal(model.Colours, []string{"blue", "sky", "violet", "teal", "pink", "slate"}) {
		t.Errorf("the colours are %v", model.Colours)
	}
	for _, word := range []string{"red", "green", "orange", "Blue", "grey", "#00f", " "} {
		k := sized("k_1", 2, 1, 1)
		k.Colour = word
		err := Validate(onePage(t, k))
		if err == nil || err.Path != "profiles[0].pages[0].keys[0].colour" || err.Message != "Unknown value" {
			t.Errorf("%q: %v, want Unknown value", word, err)
		}
	}

	c := onePage(t)
	c.Profiles[0].Pages[0].Moved = "apps_2"
	if err := Validate(c); err != nil {
		t.Errorf("moved: %v", err)
	}
	c.Profiles[0].Pages[0].Moved = "Not an ID"
	if err := Validate(c); err == nil || err.Path != "profiles[0].pages[0].moved" || err.Message != "Not a valid ID" {
		t.Errorf("moved: %v", err)
	}
}

// keyOf12 is a key as version 12 wrote it, of any kind that needs nothing else.
func keyOf12(id string, slot, w, h int) map[string]any {
	return map[string]any{"id": id, "slot": slot, "w": w, "h": h, "label": id,
		"icon": map[string]any{"type": "auto"}, "hold": false, "action": map[string]any{"type": "widget.clock"}}
}

func pageOf12(id, name string, keys ...map[string]any) map[string]any {
	list := []any{}
	for _, k := range keys {
		list = append(list, k)
	}
	return map[string]any{"id": id, "name": name, "kind": "keys", "keys": list}
}

// fileOf12 is a settings file of version 12 with these pages in its one profile.
func fileOf12(t *testing.T, macros []any, pages ...map[string]any) string {
	t.Helper()
	var doc map[string]any
	if err := json.Unmarshal([]byte(withVersion(t, defaults(t), model.ConfigVersion)), &doc); err != nil {
		t.Fatal(err)
	}
	doc["version"] = 12
	doc["settings"].(map[string]any)["look"] = map[string]any{"style": "matte", "theme": "graphite"}
	doc["macros"] = macros
	list := []any{}
	for _, p := range pages {
		list = append(list, p)
	}
	doc["profiles"] = []any{map[string]any{"id": "main", "name": "Main", "apps": []any{}, "pages": list}}
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// pageLine writes a page as its ID, name, where it says its keys came from, and
// for each key its ID, place and size.
func pageLine(p model.Page) string {
	line := fmt.Sprintf("%s %q %s:", p.ID, p.Name, p.Moved)
	for _, k := range p.Keys {
		line += fmt.Sprintf(" %s@%d", k.ID, k.Slot)
		if k.W != 1 || k.H != 1 {
			line += fmt.Sprintf("(%d×%d)", k.W, k.H)
		}
	}
	return line
}

// A file of version 12, with 24 places on a page, is changed when it is read.
func TestConfigVersion12(t *testing.T) {
	full24 := []map[string]any{}
	for i := range 24 {
		full24 = append(full24, keyOf12(fmt.Sprintf("a%d", i), i, 1, 1))
	}
	sixLarge := []map[string]any{}
	for i, slot := range []int{0, 2, 8, 10, 16, 18} {
		sixLarge = append(sixLarge, keyOf12(fmt.Sprintf("b%d", i), slot, 2, 2))
	}
	fourteen := []map[string]any{}
	for i := range 14 {
		fourteen = append(fourteen, keyOf12(fmt.Sprintf("c%d", i), i, 1, 1))
	}
	// The keys are not listed in the order of their places.
	gaps := []map[string]any{keyOf12("d2", 23, 1, 1), keyOf12("d0", 4, 1, 1), keyOf12("d1", 13, 2, 1)}
	macro := keyOf12("m1", 0, 1, 1)
	macro["hold"], macro["off"] = true, true
	macro["action"] = map[string]any{"type": "macro", "macro": "m_go"}
	// A page key on a page before the split one, and one that moves itself.
	toFull := keyOf12("p1", 1, 1, 1)
	toFull["action"] = map[string]any{"type": "page", "page": "full"}
	macros := []any{map[string]any{"id": "m_go", "name": "Go", "icon": map[string]any{"type": "auto"}, "steps": []any{}}}
	longName := strings.Repeat("é", 40)
	sessions := map[string]any{"id": "sessions", "name": "Sessions", "kind": "sessions", "keys": []any{}}

	content := fileOf12(t, macros,
		pageOf12("start", "Start", macro, toFull),
		pageOf12("full", "Desk", full24...),
		pageOf12("large", "Large", sixLarge...),
		// The ID that the second page of "large" would take is taken.
		pageOf12("large_3", "Fits", fourteen...),
		pageOf12("gaps", longName, gaps...),
		sessions,
		pageOf12("a_page_with_an_id_of_32_letters_", longName, sixLarge2(t)...),
	)
	dir := t.TempDir()
	write(t, dir, configName, content)
	s := open(t, dir)
	c, _ := s.Config()
	if s.Fresh() || c.Version != model.ConfigVersion || len(brokenFiles(t, dir, configName)) != 0 {
		t.Fatalf("fresh %v, version %d, broken %v", s.Fresh(), c.Version, brokenFiles(t, dir, configName))
	}
	if read(t, dir, configName) != content {
		t.Fatal("Open rewrote config.json")
	}
	if err := Validate(c); err != nil {
		t.Fatal(err)
	}
	if c.Settings.Look != defaultLook {
		t.Errorf("look %+v", c.Settings.Look)
	}

	var got []string
	for _, p := range c.Profiles[0].Pages {
		got = append(got, pageLine(p))
	}
	cut := strings.Repeat("é", 37)
	id := "a_page_with_an_id_of_32_lett" // 28 of its 32 characters
	want := []string{
		`start "Start" : m1@2 p1@3`,
		`full "Desk" : a0@2 a1@3 a2@4 a3@5 a4@8 a5@9 a6@10 a7@11 a8@12 a9@13 a10@14 a11@15 a12@16 a13@17`,
		`full_2 "Desk 2" full: a14@2 a15@3 a16@4 a17@5 a18@8 a19@9 a20@10 a21@11 a22@12 a23@13`,
		`large "Large" : b0@2(2×2) b1@4(2×2)`,
		`large_2 "Large 2" large: b2@2(2×2) b3@4(2×2)`,
		`large_4 "Large 3" large: b4@2(2×2) b5@4(2×2)`,
		`large_3 "Fits" : c0@2 c1@3 c2@4 c3@5 c4@8 c5@9 c6@10 c7@11 c8@12 c9@13 c10@14 c11@15 c12@16 c13@17`,
		`gaps "` + longName + `" : d2@5 d0@2 d1@3(2×1)`,
		`sessions "Sessions" :`,
		`a_page_with_an_id_of_32_letters_ "` + longName + `" : e0@2(2×2) e1@4(2×2)`,
		id + `_2 "` + cut + ` 2" a_page_with_an_id_of_32_letters_: e2@2(2×2) e3@4(2×2)`,
	}
	if !slices.Equal(got, want) {
		t.Errorf("pages:\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if k := c.Profiles[0].Pages[0].Keys[0]; !k.Hold || !k.Off || k.Action.Macro != "m_go" || k.Label != "m1" {
		t.Errorf("the macro key: %+v", k)
	}
	if k := c.Profiles[0].Pages[0].Keys[1]; k.Action.Page != "full" {
		t.Errorf("the page key: %+v", k)
	}
	keptAll(t, content, c)

	// Saved, the file is of today, with the old one beside it; reading it again
	// changes nothing.
	save(t, s, c)
	saved := read(t, dir, configName)
	if version, err := readVersion([]byte(saved)); err != nil || version != model.ConfigVersion ||
		read(t, dir, configName+bakSuffix) != content {
		t.Fatalf("saved as %v, %v", version, err)
	}
	again, _ := open(t, dir).Config()
	if !reflect.DeepEqual(again, c) || read(t, dir, configName) != saved {
		t.Error("the second load changed something")
	}
}

// sixLarge2 is four keys of two by two: a page that becomes two.
func sixLarge2(t *testing.T) []map[string]any {
	t.Helper()
	var keys []map[string]any
	for i, slot := range []int{0, 2, 8, 10} {
		keys = append(keys, keyOf12(fmt.Sprintf("e%d", i), slot, 2, 2))
	}
	return keys
}

// keptAll fails unless every key of the file of version 12 is in c, once, with
// all it had but its place.
func keptAll(t *testing.T, content string, c model.Config) {
	t.Helper()
	var old struct {
		Profiles []struct {
			Pages []struct {
				Keys []model.Key `json:"keys"`
			} `json:"pages"`
		} `json:"profiles"`
	}
	if err := json.Unmarshal([]byte(content), &old); err != nil {
		t.Fatal(err)
	}
	for i, profile := range old.Profiles {
		now := map[string]model.Key{}
		count := 0
		for _, p := range c.Profiles[i].Pages {
			for _, k := range p.Keys {
				now[k.ID] = k
				count++
			}
		}
		before := 0
		for _, p := range profile.Pages {
			for _, k := range p.Keys {
				before++
				got := now[k.ID]
				k.Slot = got.Slot
				if !reflect.DeepEqual(got, k) {
					t.Errorf("key %s: %+v, was %+v", k.ID, got, k)
				}
			}
		}
		if count != before || len(now) != before {
			t.Errorf("%d keys became %d, %d of them different", before, count, len(now))
		}
	}
}

// The step keeps what it does not know, as of a file that another branch wrote,
// and leaves a page it cannot place for the check to judge.
func TestEighteenLeavesAlone(t *testing.T) {
	step := func(content string) map[string]any {
		t.Helper()
		data, err := migrate([]byte(content), 12)
		if err != nil {
			t.Fatal(err)
		}
		return generic(t, data).(map[string]any)
	}
	keys := []map[string]any{}
	for i := range 15 {
		k := keyOf12(fmt.Sprintf("a%d", i), i, 1, 1)
		k["draft"] = true
		keys = append(keys, k)
	}
	page := pageOf12("apps", "Apps", keys...)
	page["extra"] = "kept"
	doc := step(fileOf12(t, []any{}, page))
	pages := doc["profiles"].([]any)[0].(map[string]any)["pages"].([]any)
	first, second := pages[0].(map[string]any), pages[1].(map[string]any)
	if first["extra"] != "kept" || len(second["keys"].([]any)) != 1 ||
		second["keys"].([]any)[0].(map[string]any)["draft"] != true {
		t.Errorf("unknown fields: %v", pages)
	}

	// A look that was chosen stays, and so does a word this step does not know.
	for _, look := range []map[string]any{
		{"style": "matte", "theme": "paper"},
		{"style": "soft", "theme": "graphite"},
		{"style": "matte", "theme": "sand"},
	} {
		var file map[string]any
		if err := json.Unmarshal([]byte(fileOf12(t, []any{}, pageOf12("apps", "Apps"))), &file); err != nil {
			t.Fatal(err)
		}
		file["settings"].(map[string]any)["look"] = look
		data, err := json.Marshal(file)
		if err != nil {
			t.Fatal(err)
		}
		got := step(string(data))["settings"].(map[string]any)["look"].(map[string]any)
		// Version 14 notes that no style is worn.
		look["wear"] = ""
		if !reflect.DeepEqual(got, look) {
			t.Errorf("look %v became %v", look, got)
		}
	}

	// A key without a place, or of a size that no key has: the page stays, and the
	// file is refused as before.
	for name, change := range map[string]func(map[string]any){
		"no slot":      func(k map[string]any) { delete(k, "slot") },
		"no width":     func(k map[string]any) { delete(k, "w") },
		"a part":       func(k map[string]any) { k["slot"] = 1.5 },
		"text":         func(k map[string]any) { k["h"] = "1" },
		"three wide":   func(k map[string]any) { k["w"] = 3 },
		"nothing high": func(k map[string]any) { k["h"] = 0 },
	} {
		keys := []map[string]any{}
		for i := range 20 {
			keys = append(keys, keyOf12(fmt.Sprintf("a%d", i), i, 1, 1))
		}
		change(keys[19])
		content := fileOf12(t, []any{}, pageOf12("apps", "Apps", keys...))
		before := generic(t, []byte(content)).(map[string]any)
		if got := step(content); !reflect.DeepEqual(got["profiles"], before["profiles"]) {
			t.Errorf("%s: the page was changed", name)
		}
		if _, err := parseConfig([]byte(content)); err == nil {
			t.Errorf("%s: the file was taken", name)
		}
	}
}

// fullPage12 is a page of version 12 with no free place, whose last two keys find
// none on a page of today: one of them is not finished, the other switched off.
func fullPage12() map[string]any {
	keys := []map[string]any{}
	for i := range 24 {
		keys = append(keys, keyOf12(fmt.Sprintf("a%d", i), i, 1, 1))
	}
	keys[22]["draft"], keys[22]["action"] = true, map[string]any{"type": "app"}
	keys[23]["off"] = true
	return pageOf12("full", "Desk", keys...)
}

// A key that moves to another page stays as unfinished or as switched off as it
// was: nothing arrives switched on because its page was full.
func TestEighteenKeepsDraftAndOff(t *testing.T) {
	content := fileOf12(t, []any{}, fullPage12())
	dir := t.TempDir()
	write(t, dir, configName, content)
	s := open(t, dir)
	c, _ := s.Config()
	// A store that could not read its file has no profile to look into.
	if s.Fresh() || len(brokenFiles(t, dir, configName)) != 0 {
		t.Fatalf("fresh %v, broken %v", s.Fresh(), brokenFiles(t, dir, configName))
	}
	pages := c.Profiles[0].Pages
	if len(pages) != 2 || len(pages[1].Keys) != 10 {
		t.Fatalf("pages %+v", pages)
	}
	keptAll(t, content, c)
	moved := pages[1].Keys
	if k := moved[8]; k.ID != "a22" || !k.Draft || k.Off {
		t.Errorf("the unfinished key: %+v", k)
	}
	if k := moved[9]; k.ID != "a23" || !k.Off || k.Draft {
		t.Errorf("the key switched off: %+v", k)
	}
	if err := Validate(c); err != nil {
		t.Fatal(err)
	}
}

// A file of version 11 goes through the step of version 12, which changes
// nothing, and then gets the places of today.
func TestEighteenFromVersion11(t *testing.T) {
	content := strings.Replace(fileOf12(t, []any{}, fullPage12()), `"version": 12,`, `"version": 11,`, 1)
	// Version 11 had no unfinished keys.
	content = strings.Replace(content, `"draft": true,`, ``, 1)
	content = strings.Replace(content, `"type": "app"`, `"type": "widget.clock"`, 1)
	dir := t.TempDir()
	write(t, dir, configName, content)
	s := open(t, dir)
	c, _ := s.Config()
	if s.Fresh() || c.Version != model.ConfigVersion || len(brokenFiles(t, dir, configName)) != 0 {
		t.Fatalf("fresh %v, version %d", s.Fresh(), c.Version)
	}
	pages := c.Profiles[0].Pages
	if len(pages) != 2 || len(pages[0].Keys) != 14 || len(pages[1].Keys) != 10 || pages[1].Moved != "full" {
		t.Fatalf("pages %+v", pages)
	}
	keptAll(t, content, c)
}

// A backup that version 12 made, of a page of 24 places, is read on the computer
// that made it with nothing lost, and is still its own.
func TestEighteenBackup(t *testing.T) {
	s := holding(t, defaults(t))
	content := fileOf12(t, []any{}, fullPage12())
	got := readBackup(t, s, signed(t, s, content))
	pages := got.Config.Profiles[0].Pages
	if !got.Own || got.Config.Version != model.ConfigVersion || len(pages) != 2 || pages[1].Moved != "full" {
		t.Fatalf("own %v, version %d, pages %+v", got.Own, got.Config.Version, pages)
	}
	keptAll(t, content, got.Config)
}

// randomPage24 is a page of 4 by 6 with keys of random sizes until about fill
// cells are covered, listed in no order.
func randomPage24(r *rand.Rand, fill int, id func() string) []map[string]any {
	var taken [6][4]bool
	fits := func(x, y, w, h int) bool {
		if x+w > 4 || y+h > 6 {
			return false
		}
		for dy := range h {
			for dx := range w {
				if taken[y+dy][x+dx] {
					return false
				}
			}
		}
		return true
	}
	keys, covered := []map[string]any{}, 0
	// Half of the pages have large keys where they can, which need the most pages.
	large := r.IntN(2) == 0
	for _, slot := range r.Perm(24) {
		x, y := slot%4, slot/4
		var sizes [][2]int
		for _, size := range [][2]int{{1, 1}, {2, 1}, {1, 2}, {2, 2}} {
			if fits(x, y, size[0], size[1]) {
				sizes = append(sizes, size)
			}
		}
		if covered >= fill || len(sizes) == 0 {
			continue
		}
		size := sizes[r.IntN(len(sizes))]
		if large {
			size = sizes[len(sizes)-1]
		}
		for dy := range size[1] {
			for dx := range size[0] {
				taken[y+dy][x+dx] = true
			}
		}
		covered += size[0] * size[1]
		keys = append(keys, keyOf12(id(), slot, size[0], size[1]))
	}
	return keys
}

// Rule 164: reading settings with 24 places loses no key, doubles none and keeps
// their order, page after page.
func TestRule164(t *testing.T) {
	r := rand.New(rand.NewPCG(164, 24))
	n := 0
	id := func() string { n++; return fmt.Sprintf("k_%d", n) }
	pagesMade := map[int]int{}
	for i := range 20000 {
		keys := randomPage24(r, 1+i%24, id)
		doc := map[string]any{
			"settings": map[string]any{},
			"profiles": []any{map[string]any{"pages": []any{pageOf12("apps", "Apps", keys...)}}},
		}
		data, err := json.Marshal(doc)
		if err != nil {
			t.Fatal(err)
		}
		data, err = migrate(data, 12)
		if err != nil {
			t.Fatal(err)
		}
		var got struct {
			Profiles []struct {
				Pages []model.Page `json:"pages"`
			} `json:"profiles"`
		}
		if err := json.NewDecoder(bytes.NewReader(data)).Decode(&got); err != nil {
			t.Fatal(err)
		}
		pages := got.Profiles[0].Pages
		pagesMade[len(pages)]++
		if len(pages) > 3 {
			t.Fatalf("page %d became %d pages", i, len(pages))
		}

		slices.SortFunc(keys, func(a, b map[string]any) int { return a["slot"].(int) - b["slot"].(int) })
		var before, after []string
		for _, k := range keys {
			before = append(before, k["id"].(string))
		}
		for _, p := range pages {
			page := slices.Clone(p.Keys)
			slices.SortFunc(page, func(a, b model.Key) int { return a.Slot - b.Slot })
			for _, k := range page {
				after = append(after, k.ID)
			}
			// Each page it made is one that can be read.
			c := onePage(t)
			c.Profiles[0].Pages = model.List[model.Page]{p}
			if err := Validate(c); err != nil {
				t.Fatalf("page %d, %s: %v", i, p.ID, err)
			}
		}
		if !sameKeys(before, after) {
			t.Fatalf("page %d: %v became %v", i, before, after)
		}
		// The order: a key that is no wider and no higher than a later one stays
		// before it, page after page and place after place. A smaller key may fill
		// a gap before a larger one that stood before it, and nothing else.
		type stands struct {
			page int
			key  model.Key
		}
		now := map[string]stands{}
		for n, p := range pages {
			for _, k := range p.Keys {
				now[k.ID] = stands{n, k}
			}
		}
		for x, first := range before {
			for _, second := range before[x+1:] {
				a, b := now[first], now[second]
				if a.key.W <= b.key.W && a.key.H <= b.key.H &&
					(a.page > b.page || a.page == b.page && a.key.Slot > b.key.Slot) {
					t.Fatalf("page %d: %s came before %s and stands after it: %v became %v", i, first, second, before, after)
				}
			}
		}
	}
	t.Logf("pages made of one: %v", pagesMade)
	if pagesMade[1] == 0 || pagesMade[2] == 0 || pagesMade[3] == 0 {
		t.Errorf("not every number of pages was tried: %v", pagesMade)
	}

	// Ten full pages, the most a profile could have, load.
	var pages []map[string]any
	for i := range 10 {
		var keys []map[string]any
		for slot := range 24 {
			keys = append(keys, keyOf12(id(), slot, 1, 1))
		}
		if i%2 == 1 {
			keys = []map[string]any{}
			for _, slot := range []int{0, 2, 8, 10, 16, 18} {
				keys = append(keys, keyOf12(id(), slot, 2, 2))
			}
		}
		pages = append(pages, pageOf12(fmt.Sprintf("p%d", i), "P", keys...))
	}
	content := fileOf12(t, []any{}, pages...)
	dir := t.TempDir()
	write(t, dir, configName, content)
	s := open(t, dir)
	c, _ := s.Config()
	if s.Fresh() || len(brokenFiles(t, dir, configName)) != 0 || len(c.Profiles[0].Pages) != 25 {
		t.Fatalf("fresh %v, %d pages", s.Fresh(), len(c.Profiles[0].Pages))
	}
	keptAll(t, content, c)
	if _, err := s.SaveConfig(c, 1); err != nil {
		t.Fatal(err)
	}
}

func sameKeys(a, b []string) bool {
	a, b = slices.Clone(a), slices.Clone(b)
	slices.Sort(a)
	slices.Sort(b)
	return slices.Equal(a, b)
}
