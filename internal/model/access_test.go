package model

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// actionTypes reads every Act* constant from the package's source, so that one
// added later is found without being listed here.
func actionTypes(t *testing.T) map[string]string {
	t.Helper()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]string{}
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		parsed, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range parsed.Decls {
			gen, ok := decl.(*ast.GenDecl)
			if !ok || gen.Tok != token.CONST {
				continue
			}
			for _, spec := range gen.Specs {
				value := spec.(*ast.ValueSpec)
				for i, name := range value.Names {
					rest, ok := strings.CutPrefix(name.Name, "Act")
					if !ok || rest == "" || rest[0] < 'A' || rest[0] > 'Z' {
						continue
					}
					if i >= len(value.Values) {
						t.Fatalf("%s: %s has no value of its own", file, name.Name)
					}
					lit, ok := value.Values[i].(*ast.BasicLit)
					if !ok || lit.Kind != token.STRING {
						t.Fatalf("%s: %s is not a string literal", file, name.Name)
					}
					text, err := strconv.Unquote(lit.Value)
					if err != nil {
						t.Fatal(err)
					}
					found[name.Name] = text
				}
			}
		}
	}
	return found
}

func TestEveryActionTypeHasARight(t *testing.T) {
	type right struct {
		need string
		ok   bool
	}
	want := map[string]right{
		ActApp:             {MayKeys, true},
		ActURL:             {MayKeys, true},
		ActSystem:          {MayKeys, true},
		ActClipboard:       {MayKeys, true},
		ActMacro:           {MayMacros, true},
		ActShortcut:        {MayMacros, true},
		ActClaudeNew:       {MaySessions, true},
		ActClaudePrompt:    {MaySessions, true},
		ActClaudeApprovals: {MayApprove, true},
		ActPage:            {"", true},
		ActProfile:         {"", true},
		ActSliderVolume:    {MayKeys, true},
		ActWidgetSessions:  {"", true},
		ActWidgetGit:       {"", true},
		ActWidgetClock:     {"", true},
		ActWidgetUsage:     {"", true},
		ActWidgetScript:    {MayMacros, true},
		ActInputKeys:       {MayType, true},
		ActInputText:       {MayType, true},
	}

	types := actionTypes(t)
	if len(types) != len(want) {
		t.Errorf("found %d action types, want %d: %v", len(types), len(want), types)
	}
	for name, action := range types {
		w, listed := want[action]
		if !listed {
			t.Errorf("%s (%q) has no right: add it to NeedOf", name, action)
			continue
		}
		if need, ok := NeedOf(action); need != w.need || ok != w.ok {
			t.Errorf("NeedOf(%q) = %q, %v, want %q, %v", action, need, ok, w.need, w.ok)
		}
	}
	for _, action := range []string{"", "App", "app ", "claude", "claude.stop"} {
		if need, ok := NeedOf(action); ok || need != "" {
			t.Errorf("NeedOf(%q) = %q, %v, want unknown", action, need, ok)
		}
	}
}

func TestFullControl(t *testing.T) {
	want := []string{"keys", "macros", "approve", "sessions"}
	got := FullControl()
	if !slices.Equal(got, want) {
		t.Errorf("FullControl() = %v, want %v", got, want)
	}
	got[0] = "changed"
	if again := FullControl(); !slices.Equal(again, want) {
		t.Errorf("FullControl() after a change to an earlier result = %v", again)
	}
}

func TestAllows(t *testing.T) {
	all := FullControl()
	for _, c := range []struct {
		name string
		may  List[string]
		need string
		want bool
	}{
		{"nil list", nil, MayKeys, false},
		{"empty list", List[string]{}, MayKeys, false},
		{"only that right", List[string]{MayMacros}, MayMacros, true},
		{"another right", List[string]{MayMacros}, MayKeys, false},
		{"full, keys", all, MayKeys, true},
		{"full, macros", all, MayMacros, true},
		{"full, approve", all, MayApprove, true},
		{"full, sessions", all, MaySessions, true},
		{"empty need", all, "", false},
		{"unknown need", all, "write", false},
		{"full, type", all, MayType, false},
		{"empty need in the list", List[string]{""}, "", false},
		{"unknown need in the list", List[string]{"write"}, "write", false},
		{"known right beside an unknown one", List[string]{"write", MayKeys}, MayKeys, true},
	} {
		if got := Allows(c.may, c.need); got != c.want {
			t.Errorf("%s: Allows(%v, %q) = %v, want %v", c.name, c.may, c.need, got, c.want)
		}
	}
}

func TestValidMay(t *testing.T) {
	for _, c := range []struct {
		name string
		may  List[string]
		want bool
	}{
		{"nil", nil, false},
		{"empty", List[string]{}, true},
		{"one", List[string]{MayApprove}, true},
		{"all", FullControl(), true},
		{"all, other order", List[string]{MaySessions, MayApprove, MayMacros, MayKeys}, true},
		{"unknown", List[string]{"write"}, false},
		{"unknown after a known one", List[string]{MayKeys, "write"}, false},
		{"empty name", List[string]{""}, false},
		{"other case", List[string]{"Keys"}, false},
		{"repeat", List[string]{MayKeys, MayKeys}, false},
		{"repeat, apart", List[string]{MayKeys, MayMacros, MayKeys}, false},
	} {
		if got := ValidMay(c.may); got != c.want {
			t.Errorf("%s: ValidMay(%v) = %v, want %v", c.name, c.may, got, c.want)
		}
	}
}

func TestAccessJSONNames(t *testing.T) {
	for _, c := range []struct {
		name  string
		value any
		want  []string
	}{
		{"Device", Device{}, []string{"createdAt", "id", "key", "lastSeen", "may", "name"}},
		{"DeviceView", DeviceView{}, []string{"createdAt", "id", "lastSeen", "may", "name", "online"}},
		{"HelloDevice", HelloDevice{}, []string{"id", "may", "name"}},
		{"KeyView", KeyView{}, []string{"h", "hold", "icon", "id", "kind", "label", "need", "ref", "side", "slot", "w"}},
		{"PairOfferRequest", PairOfferRequest{}, []string{"may"}},
		{"DeviceUpdate", DeviceUpdate{}, []string{"may", "name"}},
	} {
		data, err := json.Marshal(c.value)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		var fields map[string]any
		if err := json.Unmarshal(data, &fields); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got := slices.Sorted(maps.Keys(fields)); !slices.Equal(got, c.want) {
			t.Errorf("%s: fields %v, want %v", c.name, got, c.want)
		}
	}
}

// Typing is a right of its own: it is given on purpose, never with full control.
func TestMayType(t *testing.T) {
	want := []string{"keys", "macros", "approve", "sessions", "read", "type"}
	if got := Rights(); !slices.Equal(got, want) {
		t.Errorf("Rights() = %v, want %v", got, want)
	}
	if slices.Contains(FullControl(), MayType) {
		t.Error("full control holds type")
	}
	if !ValidMay(Rights()) || !Allows(List[string]{MayType}, MayType) || Allows(FullControl(), MayType) {
		t.Error("type is not a right of its own")
	}
}

// A request must be able to tell a missing list from an empty one.
func TestDecodeMay(t *testing.T) {
	for in, valid := range map[string]bool{
		`{}`:               false,
		`{"may":null}`:     false,
		`{"may":[]}`:       true,
		`{"may":["keys"]}`: true,
	} {
		var offer PairOfferRequest
		if err := DecodeStrict(strings.NewReader(in), &offer); err != nil {
			t.Fatalf("%s: %v", in, err)
		}
		if got := ValidMay(offer.May); got != valid {
			t.Errorf("offer %s: valid %v, want %v", in, got, valid)
		}
		var update DeviceUpdate
		if err := DecodeStrict(strings.NewReader(in), &update); err != nil {
			t.Fatalf("%s: %v", in, err)
		}
		if got := update.May != nil && ValidMay(*update.May); got != valid {
			t.Errorf("update %s: valid %v, want %v", in, got, valid)
		}
	}
}

// The test data of the phone's events says the rights as the program would.
func TestFixtureRights(t *testing.T) {
	load := func(name string, v any) {
		t.Helper()
		data, err := os.ReadFile(filepath.Join("testdata", "events", name))
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(data, v); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	var hello Hello
	load("hello.json", &hello)
	if !slices.Equal(hello.Device.May, FullControl()) {
		t.Errorf("hello.json: may = %v", hello.Device.May)
	}
	var layout Layout
	load("layout.json", &layout)
	for _, profile := range layout.Profiles {
		for _, page := range profile.Pages {
			for _, key := range page.Keys {
				if need, ok := NeedOf(key.Kind); !ok || key.Need != need {
					t.Errorf("layout.json: key %s (%s) has need %q, want %q", key.ID, key.Kind, key.Need, need)
				}
			}
		}
	}
}
