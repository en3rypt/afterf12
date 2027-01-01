package store

import (
	"cmp"
	"encoding/json"
	"errors"
	"slices"
	"strconv"

	"deck/internal/model"
)

// toEighteen is version 13: a page of 4 by 6 becomes one of 6 by 3 whose four
// places at the top left are kept. The keys of a page, in the order of their
// places, each take the first free place where they fit; those that find none
// go, in order, to a new page after it, and if that is full to another. No key
// is removed and no ID changes. A field that this step does not know stays.
func toEighteen(doc map[string]any) error {
	settings, ok := doc["settings"].(map[string]any)
	if !ok {
		return errors.New("no settings")
	}
	// The default of before becomes the default of today. Any other look stays.
	if look, ok := settings["look"].(map[string]any); ok &&
		look["style"] == model.StyleMatte && look["theme"] == model.ThemeGraphite {
		look["style"], look["theme"] = model.StyleGlass, model.ThemeTide
	}
	for _, profile := range objects(doc["profiles"]) {
		pages, ok := profile["pages"].([]any)
		if !ok {
			continue
		}
		used := map[string]bool{} // the IDs of the profile's pages
		for _, page := range objects(pages) {
			id, _ := page["id"].(string)
			used[id] = true
		}
		out := make([]any, 0, len(pages))
		for _, item := range pages {
			out = append(out, item)
			if page, ok := item.(map[string]any); ok && page["kind"] == model.PageKeys {
				out = append(out, movePage(page, used)...)
			}
		}
		profile["pages"] = out
	}
	return nil
}

// oldKey is a key of a page of 24 places.
type oldKey struct {
	object map[string]any
	slot   int
	size   model.Size
	page   int // of the new pages: 0 is the page it is on
}

// movePage gives the keys of a page their places of today and returns the new
// pages for those that find none there. A page with a key that has no whole
// numbers for its place and size, or a size that no key has, is left as it is:
// the check that follows says what is wrong. used holds the page IDs of the
// profile and gets those of the new pages.
func movePage(page map[string]any, used map[string]bool) []any {
	list, _ := page["keys"].([]any)
	keys := make([]*oldKey, len(list)) // in the order of the file
	for i, item := range list {
		object, ok := item.(map[string]any)
		if !ok {
			return nil
		}
		slot, ok1 := whole(object["slot"])
		w, ok2 := whole(object["w"])
		h, ok3 := whole(object["h"])
		if !ok1 || !ok2 || !ok3 || w < 1 || w > model.MaxSpan || h < 1 || h > model.MaxSpan {
			return nil
		}
		keys[i] = &oldKey{object: object, slot: slot, size: model.Size{W: w, H: h}}
	}
	bySlot := slices.Clone(keys)
	slices.SortStableFunc(bySlot, func(a, b *oldKey) int { return cmp.Compare(a.slot, b.slot) })
	sizes := make([]model.Size, len(bySlot))
	for i, k := range bySlot {
		sizes[i] = k.size
	}
	pageOf, cell := model.Rearrange(sizes)
	pages := 0 // new ones
	for i, k := range bySlot {
		k.object["slot"], k.page = cell[i], pageOf[i]
		pages = max(pages, k.page)
	}
	if pages == 0 {
		return nil
	}

	// The keys that stay keep their order in the file; those that move are in
	// the order of their places.
	stay := []any{}
	for _, k := range keys {
		if k.page == 0 {
			stay = append(stay, k.object)
		}
	}
	page["keys"] = stay
	id, _ := page["id"].(string)
	name, _ := page["name"].(string)
	var added []any
	for n := 1; n <= pages; n++ {
		var moved []any
		for _, k := range bySlot {
			if k.page == n {
				moved = append(moved, k.object)
			}
		}
		newID, newName := model.MovedPage(id, name, n+1, used)
		added = append(added, map[string]any{
			"id": newID, "name": newName, "kind": model.PageKeys, "keys": moved, "moved": id,
		})
	}
	return added
}

// whole returns v as a whole number: as it was read, or as an earlier step of
// the migration set it.
func whole(v any) (int, bool) {
	switch n := v.(type) {
	case int:
		return n, true
	case json.Number:
		i, err := strconv.Atoi(n.String())
		return i, err == nil
	}
	return 0, false
}
