package store

import (
	"bytes"
	"fmt"
	"os"
	"strings"
	"testing"

	"deck/internal/model"
)

func full(t *testing.T) model.Config {
	t.Helper()
	data, err := os.ReadFile("../model/testdata/config/full.json")
	if err != nil {
		t.Fatal(err)
	}
	var c model.Config
	if err := model.DecodeStrict(bytes.NewReader(data), &c); err != nil {
		t.Fatal(err)
	}
	return c
}

func TestFullFixtureValid(t *testing.T) {
	if err := Validate(full(t)); err != nil {
		t.Fatal(err)
	}
}

type change = func(c *model.Config)

type testCase struct {
	name    string
	change  change
	path    string // "" means valid
	message string
}

// The page of macros of the first profile of config/full.json.
const macrosPage = 3

// Shorthands for parts of config/full.json.
func key(c *model.Config, i int) *model.Key    { return &c.Profiles[0].Pages[macrosPage].Keys[i] }
func act(c *model.Config, i int) *model.Action { return &key(c, i).Action }
func step(c *model.Config, i int) *model.Step  { return &c.Macros[0].Steps[i] }

const (
	kStart = iota
	kTest
	kFail
	kPush
	kApprovals
	kNew
	kPrompt
	kClip
	kURL
	kShortcut
	kMute
	kText
	kPage
	kProfile
)

const (
	sAppOpen = iota
	sPathOpen
	sShell
	sWaitPort
	sURLOpen
)

func actPath(i int, f string) string {
	return fmt.Sprintf("profiles[0].pages[%d].keys[%d].action.%s", macrosPage, i, f)
}
func keyPath(i int, f string) string {
	return fmt.Sprintf("profiles[0].pages[%d].keys[%d].%s", macrosPage, i, f)
}
func stepPath(i int, f string) string { return fmt.Sprintf("macros[0].steps[%d].%s", i, f) }

func a(n int) string { return strings.Repeat("a", n) }

// only replaces a step by s.
func only(i int, s model.Step) change {
	return func(c *model.Config) { *step(c, i) = s }
}

func action(i int, value model.Action) change {
	return func(c *model.Config) { *act(c, i) = value }
}

func tooManyProfiles(n int) change {
	return func(c *model.Config) {
		for i := len(c.Profiles); i < n; i++ {
			c.Profiles = append(c.Profiles, model.Profile{
				ID: fmt.Sprintf("p%d", i), Name: "P",
				Pages: model.List[model.Page]{{ID: "one", Name: "One", Kind: model.PageKeys}},
			})
		}
	}
}

func pages(n int) change {
	return func(c *model.Config) {
		for i := len(c.Profiles[1].Pages); i < n; i++ {
			c.Profiles[1].Pages = append(c.Profiles[1].Pages,
				model.Page{ID: fmt.Sprintf("p%d", i), Name: "P", Kind: model.PageKeys})
		}
	}
}

func macros(n int) change {
	return func(c *model.Config) {
		for i := len(c.Macros); i < n; i++ {
			c.Macros = append(c.Macros, model.Macro{
				ID: fmt.Sprintf("x%d", i), Name: "X", Icon: model.Icon{Type: model.IconAuto},
			})
		}
	}
}

func steps(n int) change {
	return func(c *model.Config) {
		for len(c.Macros[0].Steps) < n {
			c.Macros[0].Steps = append(c.Macros[0].Steps, model.Step{Type: model.StepDelay, Ms: 1})
		}
	}
}

func hosts(h ...string) change {
	return func(c *model.Config) { c.Settings.ExtraHosts = h }
}

func icon(value model.Icon) change {
	return func(c *model.Config) { key(c, kStart).Icon = value }
}

func TestValidateTable(t *testing.T) {
	const (
		host    = "Not a valid host name"
		missing = "Missing"
		notUsed = "Not used here"
		gone    = "No longer exists"
		long40  = "Use at most 40 characters"
		noAddr  = "Enter a full address"
		badAddr = "This kind of address isn't allowed"
		unknown = "Unknown value"
	)
	no := false
	yes := true

	cases := []testCase{
		// version
		{"version 0", func(c *model.Config) { c.Version = 0 }, "version", unknown},
		{"version 1", func(c *model.Config) { c.Version = 1 }, "version", unknown},
		{"version 2", func(c *model.Config) { c.Version = 2 }, "version", unknown},
		{"version 3", func(c *model.Config) { c.Version = 3 }, "version", unknown},
		{"version 4", func(c *model.Config) { c.Version = 4 }, "version", unknown},
		{"version 5", func(c *model.Config) { c.Version = 5 }, "version", unknown},
		{"version 6", func(c *model.Config) { c.Version = 6 }, "version", unknown},
		{"version 7", func(c *model.Config) { c.Version = 7 }, "version", unknown},
		{"version 8", func(c *model.Config) { c.Version = 8 }, "version", unknown},
		{"version 9", func(c *model.Config) { c.Version = 9 }, "version", unknown},
		{"version 10", func(c *model.Config) { c.Version = 10 }, "version", unknown},
		{"version 11", func(c *model.Config) { c.Version = 11 }, "version", unknown},
		{"version 12", func(c *model.Config) { c.Version = 12 }, "version", unknown},
		{"version 13", func(c *model.Config) { c.Version = 13 }, "version", unknown},
		{"version 14", func(c *model.Config) { c.Version = 14 }, "version", unknown},
		{"version 16", func(c *model.Config) { c.Version = 16 }, "version", unknown},
		{"version comes first", func(c *model.Config) { c.Version, c.Settings.Port = 16, 1 }, "version", unknown},

		// any id
		{"bad id", func(c *model.Config) { c.Projects[0].ID = "Web" }, "projects[0].id", "Not a valid ID"},
		{"long id", func(c *model.Config) { c.Prompts[0].ID = a(33) }, "prompts[0].id", "Not a valid ID"},
		{"project twice", func(c *model.Config) { c.Projects[1].ID = "web" }, "projects[1].id", "Used twice"},
		{"prompt twice", func(c *model.Config) { c.Prompts[1].ID = "pr_test" }, "prompts[1].id", "Used twice"},
		{"profile twice", func(c *model.Config) { c.Profiles = append(c.Profiles, c.Profiles[1]) }, "profiles[2].id", "Used twice"},
		{"page twice", func(c *model.Config) { c.Profiles[0].Pages[2].ID = "apps" }, "profiles[0].pages[2].id", "Used twice"},
		{"page id in two profiles", func(c *model.Config) { c.Profiles[1].Pages[0].ID = "apps" }, "", ""},
		{"key twice in the config", func(c *model.Config) { c.Profiles[1].Pages[0].Keys[0].ID = "k_mic" },
			"profiles[1].pages[0].keys[0].id", "Used twice"},
		{"macro twice", func(c *model.Config) { c.Macros = append(c.Macros, c.Macros[0]) }, "macros[5].id", "Used twice"},

		// any name
		{"blank name", func(c *model.Config) { c.Projects[0].Name = "  " }, "projects[0].name", "Enter a name"},
		{"long name", func(c *model.Config) { c.Macros[0].Name = a(41) }, "macros[0].name", long40},
		{"40 characters and spaces", func(c *model.Config) { c.Profiles[0].Name = " " + strings.Repeat("é", 40) + " " }, "", ""},
		{"page name", func(c *model.Config) { c.Profiles[0].Pages[0].Name = "" }, "profiles[0].pages[0].name", "Enter a name"},

		// shortcut names
		{"shortcut name of 41", func(c *model.Config) { act(c, kShortcut).Name = a(41) }, "", ""},
		{"shortcut name of 200", func(c *model.Config) { act(c, kShortcut).Name = strings.Repeat("é", 200) }, "", ""},
		{"shortcut name blank", func(c *model.Config) { act(c, kShortcut).Name = "  " }, actPath(kShortcut, "name"), "Enter a name"},
		{"shortcut name of 201", func(c *model.Config) { act(c, kShortcut).Name = a(201) }, actPath(kShortcut, "name"), "Too long"},
		{"shortcut name with a dash", func(c *model.Config) { act(c, kShortcut).Name = "-x" },
			actPath(kShortcut, "name"), "Can't start with a dash"},
		{"shortcut step of 41", only(0, model.Step{Type: model.StepShortcut, Name: a(41)}), "", ""},
		{"shortcut step blank", only(0, model.Step{Type: model.StepShortcut, Name: "  "}), stepPath(0, "name"), "Enter a name"},
		{"shortcut step of 201", only(0, model.Step{Type: model.StepShortcut, Name: a(201)}), stepPath(0, "name"), "Too long"},
		{"shortcut step with a dash", only(0, model.Step{Type: model.StepShortcut, Name: "-x"}),
			stepPath(0, "name"), "Can't start with a dash"},

		// ports
		{"low port", func(c *model.Config) { c.Settings.Port = 1023 }, "settings.port", "Choose a port from 1024 to 65535"},
		{"high admin port", func(c *model.Config) { c.Settings.AdminPort = 65536 }, "settings.adminPort", "Choose a port from 1024 to 65535"},
		{"same ports", func(c *model.Config) { c.Settings.AdminPort = c.Settings.Port }, "settings.adminPort", "Ports must differ"},
		{"port limits", func(c *model.Config) { c.Settings.Port, c.Settings.AdminPort = 1024, 65535 }, "", ""},

		// hold
		{"hold", func(c *model.Config) { c.Settings.Claude.Hold = "" }, "settings.claude.hold", unknown},
		{"hold race", func(c *model.Config) { c.Settings.Claude.Hold = model.HoldRace }, "", ""},

		// extraHosts
		{"hosts", hosts("mac.local", "192.168.1.5", "fe80::1", "my-mac", "a.example.com"), "", ""},
		{"host with port", hosts("ok", "mac.local:47800"), "settings.extraHosts[1]", host},
		{"host with scheme", hosts("http://mac"), "settings.extraHosts[0]", host},
		{"empty host", hosts(""), "settings.extraHosts[0]", host},
		{"hyphen host", hosts("-mac"), "settings.extraHosts[0]", host},
		{"bad address", hosts("300.1.1.1"), "settings.extraHosts[0]", host},
		{"ten hosts", hosts(strings.Fields(strings.Repeat("h ", 10))...), "", ""},
		{"eleven hosts", hosts(strings.Fields(strings.Repeat("h ", 11))...), "settings.extraHosts", "Too many"},
		{"count before hosts", hosts(strings.Fields(strings.Repeat("- ", 11))...), "settings.extraHosts", "Too many"},

		// full paths
		{"relative project", func(c *model.Config) { c.Projects[0].Path = "Work" }, "projects[0].path", "Enter a full path"},
		{"home project", func(c *model.Config) { c.Projects[0].Path = "~/Work" }, "", ""},
		{"relative path", func(c *model.Config) { step(c, sPathOpen).Path = "./x" }, stepPath(sPathOpen, "path"), "Enter a full path"},
		{"no path", func(c *model.Config) { step(c, sPathOpen).Path = "" }, stepPath(sPathOpen, "path"), "Enter a full path"},
		{"relative cwd", func(c *model.Config) { step(c, sShell).Cwd = "x" }, stepPath(sShell, "cwd"), "Enter a full path"},
		{"no cwd", func(c *model.Config) { step(c, sShell).Cwd = "" }, "", ""},

		// prompts
		{"empty prompt", func(c *model.Config) { c.Prompts[0].Text = "" }, "prompts[0].text", "Enter the prompt"},
		{"long prompt", func(c *model.Config) { c.Prompts[0].Text = a(5001) }, "prompts[0].text", "Too long"},
		{"longest prompt", func(c *model.Config) { c.Prompts[0].Text = a(5000) }, "", ""},
		{"dash prompt", func(c *model.Config) { c.Prompts[0].Text = "-p" }, "prompts[0].text", "Can't start with a dash"},
		{"new: empty prompt", func(c *model.Config) { act(c, kNew).Prompt = "" }, "", ""},
		{"new: long prompt", func(c *model.Config) { act(c, kNew).Prompt = a(5001) }, actPath(kNew, "prompt"), "Too long"},
		{"new: dash prompt", func(c *model.Config) { act(c, kNew).Prompt = "--x" }, actPath(kNew, "prompt"), "Can't start with a dash"},
		{"new step: dash prompt",
			only(0, model.Step{Type: model.StepClaudeNew, Project: "web", Prompt: "-x", Mode: model.ModeBackground}),
			stepPath(0, "prompt"), "Can't start with a dash"},

		// background sessions need a prompt
		{"new: background without prompt", func(c *model.Config) { act(c, kNew).Mode, act(c, kNew).Prompt = model.ModeBackground, "" },
			actPath(kNew, "prompt"), "Enter the prompt"},
		{"new: background blank prompt", func(c *model.Config) { act(c, kNew).Mode, act(c, kNew).Prompt = model.ModeBackground, " \n " },
			actPath(kNew, "prompt"), "Enter the prompt"},
		{"new: background with prompt", func(c *model.Config) { act(c, kNew).Mode = model.ModeBackground }, "", ""},
		{"new step: background without prompt",
			only(0, model.Step{Type: model.StepClaudeNew, Project: "web", Mode: model.ModeBackground}),
			stepPath(0, "prompt"), "Enter the prompt"},
		{"new step: background blank prompt",
			only(0, model.Step{Type: model.StepClaudeNew, Project: "web", Prompt: "  ", Mode: model.ModeBackground}),
			stepPath(0, "prompt"), "Enter the prompt"},
		{"new step: background with prompt",
			only(0, model.Step{Type: model.StepClaudeNew, Project: "web", Prompt: "Go", Mode: model.ModeBackground}), "", ""},

		// lists
		{"eight profiles", tooManyProfiles(8), "", ""},
		{"nine profiles", tooManyProfiles(9), "profiles", "Too many"},
		{"no profiles", func(c *model.Config) { c.Profiles = nil }, "profiles", "Add at least one profile"},
		{"ten pages", pages(10), "", ""},
		{"eleven pages", pages(11), "profiles[1].pages", "Too many"},
		{"no page", func(c *model.Config) { c.Profiles[1].Pages = nil }, "profiles[1].pages", "Add at least one page"},
		{"64 macros", macros(64), "", ""},
		{"65 macros", macros(65), "macros", "Too many"},
		{"30 steps", steps(30), "", ""},
		{"31 steps", steps(31), "macros[0].steps", "Too many"},

		// slots
		{"slot taken", func(c *model.Config) { key(c, kTest).Slot = 2 }, keyPath(kTest, "slot"), "Slot is taken"},
		{"slot 18", func(c *model.Config) { key(c, kTest).Slot = 18 }, keyPath(kTest, "slot"), "Not a valid slot"},
		{"slot -1", func(c *model.Config) { key(c, kTest).Slot = -1 }, keyPath(kTest, "slot"), "Not a valid slot"},
		{"key on sessions page", func(c *model.Config) {
			c.Profiles[0].Pages[2].Keys = model.List[model.Key]{{ID: "k_x"}}
		}, "profiles[0].pages[2].keys[0].slot", "This page fills itself"},
		{"page kind", func(c *model.Config) { c.Profiles[0].Pages[0].Kind = "grid" }, "profiles[0].pages[0].kind", unknown},

		// labels
		{"long label", func(c *model.Config) { key(c, kStart).Label = a(41) }, keyPath(kStart, "label"), long40},
		{"no label", func(c *model.Config) { key(c, kStart).Label = "" }, "", ""},
		{"long step label", func(c *model.Config) { step(c, 0).Label = a(41) }, stepPath(0, "label"), long40},

		// icons
		{"icon type", icon(model.Icon{Type: "emoji"}), keyPath(kStart, "icon"), "Unknown icon"},
		{"symbol", icon(model.Icon{Type: model.IconSymbol, Value: "rocket"}), keyPath(kStart, "icon"), "Unknown icon"},
		{"no text", icon(model.Icon{Type: model.IconText}), keyPath(kStart, "icon"), "Unknown icon"},
		{"four characters", icon(model.Icon{Type: model.IconText, Value: "abcd"}), keyPath(kStart, "icon"), "Unknown icon"},
		{"three characters", icon(model.Icon{Type: model.IconText, Value: "äöü"}), "", ""},
		{"no app", icon(model.Icon{Type: model.IconApp}), keyPath(kStart, "icon"), "Unknown icon"},
		{"app icon", icon(model.Icon{Type: model.IconApp, Value: "com.apple.Notes"}), "", ""},
		{"auto with value", icon(model.Icon{Type: model.IconAuto, Value: "x"}), keyPath(kStart, "icon"), "Unknown icon"},
		{"macro icon", func(c *model.Config) { c.Macros[1].Icon = model.Icon{} }, "macros[1].icon", "Unknown icon"},

		// types
		{"action type", action(kStart, model.Action{Type: "open"}), actPath(kStart, "type"), "Unknown action"},
		{"step type", only(0, model.Step{Type: "sleep"}), stepPath(0, "type"), "Unknown action"},
		{"input step", only(0, model.Step{Type: model.ActInputKeys}), stepPath(0, "type"), "Not available in this version"},
		{"input text step", only(0, model.Step{Type: model.ActInputText, Text: "x"}), stepPath(0, "type"), "Not available in this version"},

		// fields of actions
		{"no app", action(kStart, model.Action{Type: model.ActApp}), actPath(kStart, "app"), missing},
		{"no macro", action(kStart, model.Action{Type: model.ActMacro}), actPath(kStart, "macro"), missing},
		{"no op", action(kStart, model.Action{Type: model.ActSystem}), actPath(kStart, "op"), missing},
		{"no page", action(kStart, model.Action{Type: model.ActPage}), actPath(kStart, "page"), missing},
		{"no profile", action(kStart, model.Action{Type: model.ActProfile}), actPath(kStart, "profile"), missing},
		{"no url", action(kStart, model.Action{Type: model.ActURL}), actPath(kStart, "url"), noAddr},
		{"no shortcut name", action(kStart, model.Action{Type: model.ActShortcut}), actPath(kStart, "name"), "Enter a name"},
		{"new without project", func(c *model.Config) { act(c, kNew).Project = "" }, actPath(kNew, "project"), missing},
		{"new without mode", func(c *model.Config) { act(c, kNew).Mode = "" }, actPath(kNew, "mode"), missing},
		{"no prompt", action(kStart, model.Action{Type: model.ActClaudePrompt}), actPath(kStart, "prompt"), missing},
		{"extra field", func(c *model.Config) { act(c, kApprovals).App = "x" }, actPath(kApprovals, "app"), notUsed},
		{"extra url", func(c *model.Config) { act(c, kStart).URL = "file:///x" }, actPath(kStart, "url"), notUsed},
		{"op value", func(c *model.Config) { act(c, kMute).Op = "volume.max" }, actPath(kMute, "op"), unknown},
		{"mode value", func(c *model.Config) { act(c, kNew).Mode = "cloud" }, actPath(kNew, "mode"), unknown},

		// fields of steps
		{"wait value", func(c *model.Config) { step(c, sAppOpen).Wait = "open" }, stepPath(sAppOpen, "wait"), unknown},
		{"wait front", func(c *model.Config) { step(c, sAppOpen).Wait = model.WaitFront }, "", ""},
		{"onError value", func(c *model.Config) { step(c, 0).OnError = "retry" }, stepPath(0, "onError"), unknown},
		{"onError continue", func(c *model.Config) { step(c, 0).OnError = model.OnErrorContinue }, "", ""},
		{"wait.app without app", only(0, model.Step{Type: model.StepWaitApp}), stepPath(0, "app"), missing},
		{"wait.port without port", only(0, model.Step{Type: model.StepWaitPort}), stepPath(0, "port"), missing},
		{"delay without ms", only(0, model.Step{Type: model.StepDelay}), stepPath(0, "ms"), missing},
		{"system without op", only(0, model.Step{Type: model.StepSystem}), stepPath(0, "op"), missing},
		{"mic value", only(0, model.Step{Type: model.StepSystem, Op: model.OpMicMute, Value: &yes}), "", ""},
		{"mic value false", only(0, model.Step{Type: model.StepSystem, Op: model.OpMicMute, Value: &no}), "", ""},
		{"value on volume", only(0, model.Step{Type: model.StepSystem, Op: model.OpVolumeMute, Value: &yes}), stepPath(0, "value"), notUsed},
		{"claude.new step", only(0, model.Step{Type: model.StepClaudeNew, Project: "web", Mode: model.ModeTerminal}), "", ""},
		{"claude.new without project", only(0, model.Step{Type: model.StepClaudeNew, Mode: model.ModeTerminal}), stepPath(0, "project"), missing},
		{"shortcut step", only(0, model.Step{Type: model.StepShortcut, Name: "Focus"}), "", ""},
		{"shortcut step without name", only(0, model.Step{Type: model.StepShortcut}), stepPath(0, "name"), "Enter a name"},
		{"extra step field", func(c *model.Config) { step(c, sAppOpen).Script = "ls" }, stepPath(sAppOpen, "script"), notUsed},
		{"extra detach", func(c *model.Config) { step(c, sWaitPort).Detach = true }, stepPath(sWaitPort, "detach"), notUsed},

		// references
		{"macro gone", func(c *model.Config) { act(c, kStart).Macro = "m_no" }, actPath(kStart, "macro"), gone},
		{"project gone", func(c *model.Config) { act(c, kNew).Project = "no" }, actPath(kNew, "project"), gone},
		{"macro project gone", func(c *model.Config) { c.Macros[0].Project = "no" }, "macros[0].project", gone},
		{"step project gone", only(0, model.Step{Type: model.StepClaudeNew, Project: "no", Mode: model.ModeTerminal}),
			stepPath(0, "project"), gone},
		{"prompt gone", func(c *model.Config) { act(c, kPrompt).Prompt = "no" }, actPath(kPrompt, "prompt"), gone},
		{"page gone", func(c *model.Config) { act(c, kPage).Page = "no" }, actPath(kPage, "page"), gone},
		{"page of another profile", func(c *model.Config) { act(c, kPage).Page = "meet" }, actPath(kPage, "page"), gone},
		{"later page", func(c *model.Config) {
			c.Profiles[0].Pages[0].Keys[0].Action = model.Action{Type: model.ActPage, Page: "macros"}
		}, "", ""},
		{"profile gone", func(c *model.Config) { act(c, kProfile).Profile = "no" }, actPath(kProfile, "profile"), gone},

		// addresses
		{"no scheme", func(c *model.Config) { act(c, kURL).URL = "example.com" }, actPath(kURL, "url"), noAddr},
		{"not parsable", func(c *model.Config) { act(c, kURL).URL = "http://a b/" }, actPath(kURL, "url"), noAddr},
		{"file", func(c *model.Config) { act(c, kURL).URL = "file:///etc/hosts" }, actPath(kURL, "url"), badAddr},
		{"javascript", func(c *model.Config) { act(c, kURL).URL = "JavaScript:alert(1)" }, actPath(kURL, "url"), badAddr},
		{"data", func(c *model.Config) { act(c, kURL).URL = "data:text/html,x" }, actPath(kURL, "url"), badAddr},
		{"custom scheme", func(c *model.Config) { act(c, kURL).URL = "obsidian://open?vault=a" }, "", ""},
		{"step file", func(c *model.Config) { step(c, sURLOpen).URL = "file:///x" }, stepPath(sURLOpen, "url"), badAddr},
		{"wait.http custom", only(0, model.Step{Type: model.StepWaitHTTP, URL: "obsidian://x"}), stepPath(0, "url"), badAddr},
		{"wait.http", only(0, model.Step{Type: model.StepWaitHTTP, URL: "https://localhost:3000"}), "", ""},
		{"scheme from a placeholder", func(c *model.Config) { step(c, sURLOpen).URL = "${project.name}:x" },
			stepPath(sURLOpen, "url"), noAddr},
		{"placeholder host", func(c *model.Config) { step(c, sURLOpen).URL = "http://${project.name}.local" }, "", ""},

		// scripts
		{"no script", func(c *model.Config) { step(c, sShell).Script = "" }, stepPath(sShell, "script"), "Enter a script"},
		{"long script", func(c *model.Config) { step(c, sShell).Script = a(10001) }, stepPath(sShell, "script"), "Enter a script"},
		{"longest script", func(c *model.Config) { step(c, sShell).Script = a(10000) }, "", ""},

		// ports in steps
		{"port too high", func(c *model.Config) { step(c, sWaitPort).Port = 65536 }, stepPath(sWaitPort, "port"), "Not a valid port"},
		{"negative port", func(c *model.Config) { step(c, sWaitPort).Port = -1 }, stepPath(sWaitPort, "port"), "Not a valid port"},
		{"unlessPort", func(c *model.Config) { step(c, sShell).UnlessPort = 70000 }, stepPath(sShell, "unlessPort"), "Not a valid port"},
		{"port 1", func(c *model.Config) { step(c, sWaitPort).Port = 1 }, "", ""},

		// times
		{"long delay", only(0, model.Step{Type: model.StepDelay, Ms: 60001}), stepPath(0, "ms"), "Too long"},
		{"negative delay", only(0, model.Step{Type: model.StepDelay, Ms: -1}), stepPath(0, "ms"), "Too long"},
		{"longest delay", only(0, model.Step{Type: model.StepDelay, Ms: 60000}), "", ""},
		{"long timeout", func(c *model.Config) { step(c, 0).TimeoutMs = 3600001 }, stepPath(0, "timeoutMs"), "Too long"},
		{"negative timeout", func(c *model.Config) { step(c, 0).TimeoutMs = -1 }, stepPath(0, "timeoutMs"), "Too long"},
		{"longest timeout", func(c *model.Config) { step(c, 0).TimeoutMs = 3600000 }, "", ""},

		// placeholders
		{"no project", func(c *model.Config) { c.Macros[0].Project = "" }, stepPath(sPathOpen, "path"), "Choose a project for this macro"},
		{"unknown placeholder", func(c *model.Config) { step(c, sShell).Cwd = "/x/${home}" }, stepPath(sShell, "cwd"), "Unknown placeholder"},
		{"unknown in url", func(c *model.Config) { step(c, sURLOpen).URL = "http://x/${id}" }, stepPath(sURLOpen, "url"), "Unknown placeholder"},
		{"unknown in text", only(0, model.Step{Type: model.StepClipboard, Text: "${x}"}), stepPath(0, "text"), "Unknown placeholder"},
		{"unknown in prompt", only(0, model.Step{Type: model.StepClaudeNew, Project: "web", Prompt: "${x}", Mode: model.ModeTerminal}),
			stepPath(0, "prompt"), "Unknown placeholder"},
		{"script is the shell's", func(c *model.Config) { step(c, sShell).Script = "echo ${HOME}" }, "", ""},
		{"key action is not a macro", func(c *model.Config) { act(c, kClip).Text = "${HOME}" }, "", ""},

		// clipboard
		{"no text", func(c *model.Config) { act(c, kClip).Text = "" }, actPath(kClip, "text"), "Enter the text"},
		{"long text", func(c *model.Config) { act(c, kClip).Text = a(100001) }, actPath(kClip, "text"), "Enter the text"},
		{"longest text", func(c *model.Config) { act(c, kClip).Text = a(100000) }, "", ""},
		{"no step text", only(0, model.Step{Type: model.StepClipboard}), stepPath(0, "text"), "Enter the text"},

		// order
		{"first error wins", func(c *model.Config) {
			c.Macros[0].Name = ""
			c.Projects[1].Path = "x"
			c.Profiles[0].Name = ""
		}, "projects[1].path", "Enter a full path"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := full(t)
			tc.change(&c)
			err := Validate(c)
			switch {
			case tc.path == "" && err != nil:
				t.Fatalf("got %v, want valid", err)
			case tc.path != "" && err == nil:
				t.Fatalf("got valid, want %s: %s", tc.path, tc.message)
			case err != nil && (err.Path != tc.path || err.Message != tc.message):
				t.Fatalf("got %v, want %s: %s", err, tc.path, tc.message)
			}
		})
	}
}
