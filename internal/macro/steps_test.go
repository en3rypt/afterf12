package macro

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"deck/internal/model"
	"deck/internal/platform"
	"deck/internal/platform/fake"
)

const safari = "com.apple.Safari"

func TestStepAppOpen(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		open := model.Step{Type: model.StepAppOpen, App: safari}

		for _, wait := range []string{"", model.WaitNone, model.WaitRunning, model.WaitFront} {
			r.f.Reset()
			r.f.SetRunning()
			r.f.SetFront("")
			open.Wait = wait
			wantOK(t, r.run(open))
			if calls := r.f.CallsTo("OpenApp"); len(calls) != 1 || calls[0].Args[0] != safari {
				t.Errorf("wait %q: calls = %v", wait, calls)
			}
		}

		// The app takes 2 s to start.
		r.f.SetRunning()
		r.f.SetFront("")
		r.f.SetLaunchDelay(2 * time.Second)
		for wait, want := range map[string]time.Duration{model.WaitRunning: 2 * time.Second, model.WaitFront: 2 * time.Second, model.WaitNone: 0} {
			r.f.SetRunning()
			r.f.SetFront("")
			open.Wait = wait
			start := time.Now()
			wantOK(t, r.run(open))
			if took := time.Since(start); took < want || took > want+time.Second {
				t.Errorf("wait %q took %v", wait, took)
			}
			time.Sleep(3 * time.Second)
		}

		// It takes longer than the step may.
		r.f.SetLaunchDelay(time.Minute)
		r.f.SetRunning()
		r.f.SetFront("")
		open.Wait = model.WaitRunning
		start := time.Now()
		wantFailed(t, r.run(open), "App didn't start")
		if took := time.Since(start); took < 30*time.Second || took > 31*time.Second {
			t.Errorf("default time limit: %v", took)
		}
		time.Sleep(time.Minute)

		r.f.SetRunning(safari)
		r.f.SetFront("com.apple.Notes")
		open.Wait, open.TimeoutMs = model.WaitFront, 1000
		wantFailed(t, r.run(open), "App didn't come forward")
		time.Sleep(time.Minute)

		wantFailed(t, r.run(model.Step{Type: model.StepAppOpen, App: "no.such.app"}), "App not found")

		r.f.Fail("OpenApp", errors.New("the system said no"))
		d := r.run(model.Step{Type: model.StepAppOpen, App: safari})
		wantFailed(t, d, "Didn't work")
		if !slices.Equal(d.Tail, []string{"the system said no"}) {
			t.Errorf("tail = %q", d.Tail)
		}
	})
}

func TestStepPathOpen(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		file := filepath.Join(r.web, "Web.txt")
		if err := os.WriteFile(file, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		for _, path := range []string{file, "~/web/Web.txt", "${project.path}/${project.name}.txt"} {
			r.f.Reset()
			wantOK(t, r.run(model.Step{Type: model.StepPathOpen, Path: path, App: safari}))
			want := []fake.Call{{Method: "OpenPath", Args: []any{file, safari}}}
			if got := r.f.Calls(); len(got) != 1 || got[0].Args[0] != want[0].Args[0] || got[0].Args[1] != safari {
				t.Errorf("%q: calls = %v, want %v", path, got, want)
			}
		}

		r.f.Reset()
		wantFailed(t, r.run(model.Step{Type: model.StepPathOpen, Path: "~/nothing"}), "File not found")
		if len(r.f.Calls()) != 0 {
			t.Errorf("calls = %v", r.f.Calls())
		}

		r.f.Fail("OpenPath", platform.ErrAppNotFound)
		wantFailed(t, r.run(model.Step{Type: model.StepPathOpen, Path: file, App: "x"}), "App not found")
		r.f.Fail("OpenPath", fmt.Errorf("open: %w", platform.ErrFileNotFound))
		wantFailed(t, r.run(model.Step{Type: model.StepPathOpen, Path: file}), "File not found")

		wantFailed(t, r.finish(r.startMacro(model.Macro{ID: "n", Steps: []model.Step{
			{Type: model.StepPathOpen, Path: "${project.path}"},
		}})), "No project chosen")
	})
}

func TestStepURLOpen(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		wantOK(t, r.run(model.Step{Type: model.StepURLOpen, URL: "http://localhost:3000/${project.name}?d=${project.path}"}))
		want := "http://localhost:3000/Web?d=" + r.web
		if calls := r.f.CallsTo("OpenURL"); len(calls) != 1 || calls[0].Args[0] != want {
			t.Errorf("calls = %v, want %q", calls, want)
		}
		r.f.Fail("OpenURL", platform.ErrUnsupported)
		d := r.run(model.Step{Type: model.StepURLOpen, URL: "http://localhost"})
		wantFailed(t, d, "Not available here")
		if len(d.Tail) != 0 {
			t.Errorf("tail = %q", d.Tail)
		}
	})
}

// freePort returns a port nothing listens on.
func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

func listen(t *testing.T, address string) int {
	t.Helper()
	l, err := net.Listen("tcp", address)
	if err != nil {
		t.Skipf("cannot listen on %s: %v", address, err)
	}
	t.Cleanup(func() { l.Close() })
	return l.Addr().(*net.TCPAddr).Port
}

func TestStepWaitPort(t *testing.T) {
	for _, address := range []string{"127.0.0.1:0", "[::1]:0"} {
		t.Run(address, func(t *testing.T) {
			r := newRig(t)
			wantOK(t, r.run(model.Step{Type: model.StepWaitPort, Port: listen(t, address)}))
		})
	}
	t.Run("opens later", func(t *testing.T) {
		r := newRig(t)
		port := freePort(t)
		id := r.start(model.Step{Type: model.StepWaitPort, Port: port, TimeoutMs: 10000})
		time.Sleep(400 * time.Millisecond)
		if v := r.view(id); v.Status != model.RunRunning || v.Label != "Waiting for port "+strconv.Itoa(port) {
			t.Fatalf("run = %+v", v)
		}
		listen(t, "127.0.0.1:"+strconv.Itoa(port))
		wantOK(t, r.finish(id))
	})
	t.Run("never opens", func(t *testing.T) {
		r := newRig(t)
		port := freePort(t)
		wantFailed(t, r.run(model.Step{Type: model.StepWaitPort, Port: port, TimeoutMs: 300}),
			"Port "+strconv.Itoa(port)+" didn't open")
	})
	t.Run("cancel", func(t *testing.T) {
		r := newRig(t)
		id := r.start(model.Step{Type: model.StepWaitPort, Port: freePort(t)})
		time.Sleep(50 * time.Millisecond)
		r.e.Cancel(id)
		if d := r.finish(id); d.Status != model.RunCancelled || d.Error != "Cancelled" {
			t.Errorf("detail = %+v", d)
		}
	})
}

func TestStepWaitHTTP(t *testing.T) {
	wait := func(url string, timeoutMs int) model.Step {
		return model.Step{Type: model.StepWaitHTTP, URL: url, TimeoutMs: timeoutMs}
	}
	t.Run("until the status is below 500", func(t *testing.T) {
		r := newRig(t)
		var tries atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			if req.Method != http.MethodGet || req.URL.Path != "/Web" {
				t.Errorf("request %s %s", req.Method, req.URL.Path)
			}
			if tries.Add(1) < 3 {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			w.WriteHeader(http.StatusNotFound)
		}))
		defer server.Close()
		wantOK(t, r.run(wait(server.URL+"/${project.name}", 10000)))
		if got := tries.Load(); got != 3 {
			t.Errorf("%d tries, want 3", got)
		}
	})
	t.Run("self-signed certificate on loopback", func(t *testing.T) {
		r := newRig(t)
		server := httptest.NewTLSServer(http.NotFoundHandler())
		defer server.Close()
		wantOK(t, r.run(wait(server.URL, 10000)))
	})
	t.Run("redirect counts as an answer", func(t *testing.T) {
		r := newRig(t)
		server := httptest.NewServer(http.RedirectHandler("http://127.0.0.1:1/", http.StatusFound))
		defer server.Close()
		wantOK(t, r.run(wait(server.URL, 10000)))
	})
	t.Run("never", func(t *testing.T) {
		r := newRig(t)
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusBadGateway)
		}))
		defer server.Close()
		wantFailed(t, r.run(wait(server.URL, 300)), "Page didn't answer")
	})
}

func TestCertificateChecks(t *testing.T) {
	for address, off := range map[string]bool{
		"https://localhost:8443/":     true,
		"https://LocalHost/":          true,
		"https://127.0.0.1/":          true,
		"https://127.8.9.1:1/":        true,
		"https://[::1]:8443/":         true,
		"https://example.com/":        false,
		"https://192.168.0.10/":       false,
		"https://localhost.example/":  false,
		"https://mac.local:8443/path": false,
	} {
		client, err := httpClient(address)
		if err != nil {
			t.Fatal(err)
		}
		config := client.Transport.(*http.Transport).TLSClientConfig
		if got := config != nil && config.InsecureSkipVerify; got != off {
			t.Errorf("%s: checks off = %v, want %v", address, got, off)
		}
	}
}

func TestStepWaitApp(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		r.f.SetRunning()
		id := r.start(model.Step{Type: model.StepWaitApp, App: safari})
		time.Sleep(1100 * time.Millisecond)
		r.f.SetRunning(safari)
		start := time.Now()
		wantOK(t, r.finish(id))
		if took := time.Since(start); took > 250*time.Millisecond {
			t.Errorf("noticed after %v", took)
		}
		wantFailed(t, r.run(model.Step{Type: model.StepWaitApp, App: "com.apple.Music"}), "App didn't start")
	})
}

func TestStepDelay(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		// Longer than the default limit of a step, and with a limit of its own:
		// neither applies.
		limited := delay(45000)
		limited.TimeoutMs = 1000
		for _, step := range []model.Step{delay(1234), delay(45000), limited} {
			length := time.Duration(step.Ms) * time.Millisecond
			id := r.start(step)
			start := time.Now()
			time.Sleep(length - time.Millisecond)
			synctest.Wait()
			if r.view(id).Status != model.RunRunning {
				t.Fatalf("%v, limit %d: ended early", length, step.TimeoutMs)
			}
			wantOK(t, r.finish(id))
			if took := time.Since(start); took > length+16*time.Millisecond {
				t.Errorf("%v, limit %d: took %v", length, step.TimeoutMs, took)
			}
		}
	})
}

func TestErrorText(t *testing.T) {
	for _, c := range []struct {
		err  error
		want string
	}{
		{platform.ErrAppNotFound, "App not found"},
		{platform.ErrFileNotFound, "File not found"},
		{platform.ErrNoVolume, "No volume control"},
		{platform.ErrNoMic, "No microphone"},
		{platform.ErrUnsupported, "Not available here"},
		{errors.New("boom"), "Didn't work"},
		// Only the error values count, not their texts.
		{errors.New("app not found"), "Didn't work"},
	} {
		for _, err := range []error{c.err, fmt.Errorf("outer: %w", fmt.Errorf("inner: %w", c.err))} {
			if got := ErrorText(err); got != c.want {
				t.Errorf("%v: %q, want %q", err, got, c.want)
			}
		}
	}
}

func TestStepClipboard(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		wantOK(t, r.run(model.Step{Type: model.StepClipboard, Text: "cd ${project.path} # ${project.name} ${other}"}))
		want := "cd " + r.web + " # Web ${other}"
		if calls := r.f.CallsTo("SetClipboard"); len(calls) != 1 || calls[0].Args[0] != want {
			t.Errorf("calls = %v, want %q", calls, want)
		}

		// Without a project, plain text works and a placeholder does not.
		for text, short := range map[string]string{"plain": "", "${project.name}": "No project chosen", "${project.path}": "No project chosen"} {
			d := r.finish(r.startMacro(model.Macro{ID: "n", Steps: []model.Step{{Type: model.StepClipboard, Text: text}}}))
			if d.Error != short {
				t.Errorf("%q: error = %q, want %q", text, d.Error, short)
			}
		}
	})
}

func TestStepShortcut(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		step := model.Step{Type: model.StepShortcut, Name: "${project.name} focus"}
		wantOK(t, r.run(step))
		if calls := r.f.CallsTo("RunShortcut"); len(calls) != 1 || calls[0].Args[0] != "${project.name} focus" {
			t.Errorf("calls = %v", calls)
		}
		r.f.Fail("RunShortcut", errors.New("exit status 1"))
		wantFailed(t, r.run(step), "Shortcut failed")
	})
}

func TestStepSystem(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		wantOK(t, r.run(
			model.Step{Type: model.StepSystem, Op: model.OpLock},
			model.Step{Type: model.StepSystem, Op: model.OpVolumeUp},
		))
		if a, _ := r.f.Audio(); len(r.f.CallsTo("Lock")) != 1 || a.Volume != 44 {
			t.Errorf("calls = %v", r.f.Calls())
		}
		r.f.Fail("Lock", errors.New("cannot lock"))
		wantFailed(t, r.run(model.Step{Type: model.StepSystem, Op: model.OpLock}), "Didn't work")

		r.f.Fail("SetVolume", platform.ErrNoVolume)
		wantFailed(t, r.run(model.Step{Type: model.StepSystem, Op: model.OpVolumeUp}), "No volume control")
		r.f.Fail("SetMicMuted", platform.ErrNoMic)
		wantFailed(t, r.run(model.Step{Type: model.StepSystem, Op: model.OpMicMute}), "No microphone")
	})
}

func TestSystemToggle(t *testing.T) {
	yes, no := true, false
	f := fake.New()
	check := func(op string, value *bool, want platform.Audio) {
		t.Helper()
		if err := System(f, op, value); err != nil {
			t.Fatal(err)
		}
		if got, _ := f.Audio(); got != want {
			t.Errorf("after %s: %+v, want %+v", op, got, want)
		}
	}
	a := platform.Audio{Volume: 38, HasMic: true, HasVolume: true}
	a.Volume = 44
	check(model.OpVolumeUp, nil, a)
	a.Volume = 38
	check(model.OpVolumeDown, &yes, a)
	a.Muted = true
	check(model.OpVolumeMute, nil, a)
	a.Muted = false
	check(model.OpVolumeMute, &yes, a) // volume.* ignores the value
	a.MicMuted = true
	check(model.OpMicMute, nil, a)
	a.MicMuted = false
	check(model.OpMicMute, nil, a)
	a.MicMuted = true
	check(model.OpMicMute, &yes, a)
	check(model.OpMicMute, &yes, a)
	a.MicMuted = false
	check(model.OpMicMute, &no, a)

	f.SetAudio(platform.Audio{Volume: 97})
	check(model.OpVolumeUp, nil, platform.Audio{Volume: 100})
	f.SetAudio(platform.Audio{Volume: 3})
	check(model.OpVolumeDown, nil, platform.Audio{})

	f.Reset()
	if err := System(f, model.OpLock, nil); err != nil || len(f.CallsTo("Lock")) != 1 {
		t.Errorf("lock: %v, %v", err, f.Calls())
	}
	if err := System(f, "volume.sideways", nil); err == nil {
		t.Error("an unknown operation worked")
	}
	boom := errors.New("boom")
	f.Fail("Audio", boom)
	if err := System(f, model.OpVolumeUp, nil); !errors.Is(err, boom) {
		t.Errorf("err = %v", err)
	}
}

func TestStepClaudeNew(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		backend := filepath.Join(r.home, "backend")
		if err := os.Mkdir(backend, 0o700); err != nil {
			t.Fatal(err)
		}
		r.projects = append(r.projects,
			model.Project{ID: "backend", Name: "Backend", Path: backend},
			model.Project{ID: "gone", Name: "Gone", Path: "~/gone"})
		step := model.Step{Type: model.StepClaudeNew, Project: "backend", Mode: model.ModeBackground, Prompt: "Check ${project.name}"}

		// The folder is the step's project, the placeholders the macro's.
		wantOK(t, r.run(step))
		want := []claudeCall{{model.ModeBackground, backend, "Check Web"}}
		if !slices.Equal(r.claude.calls, want) {
			t.Errorf("calls = %v, want %v", r.claude.calls, want)
		}

		for _, project := range []string{"", "nothing"} {
			step.Project = project
			wantFailed(t, r.run(step), "No project chosen")
		}
		step.Project = "gone"
		wantFailed(t, r.run(step), "File not found")

		step.Project = "web"
		r.claude.err = errors.New("claude is not trusted here")
		d := r.run(step)
		wantFailed(t, d, "Didn't work")
		if !slices.Equal(d.Tail, []string{"claude is not trusted here"}) {
			t.Errorf("tail = %q", d.Tail)
		}

		env := r.env()
		env.Claude = nil
		r.e.Stop()
		r.e = New(env, nil)
		defer r.e.Stop()
		wantFailed(t, r.run(step), "Claude isn't available")
	})
}

func TestLabels(t *testing.T) {
	for step, want := range map[string]string{
		model.StepAppOpen: "Opening app", model.StepPathOpen: "Opening file",
		model.StepURLOpen: "Opening page", model.StepShell: "Running command",
		model.StepWaitHTTP: "Waiting for page", model.StepWaitApp: "Waiting for app",
		model.StepDelay: "Waiting", model.StepClipboard: "Copying",
		model.StepShortcut: "Running shortcut", model.StepSystem: "System",
		model.StepClaudeNew: "Starting Claude",
	} {
		if got := label(model.Step{Type: step}); got != want {
			t.Errorf("%s: %q, want %q", step, got, want)
		}
	}
	if got := label(model.Step{Type: model.StepWaitPort, Port: 3000}); got != "Waiting for port 3000" {
		t.Errorf("wait.port: %q", got)
	}
	if got := label(model.Step{Type: model.StepShell, Label: "Build"}); got != "Build" {
		t.Errorf("own label: %q", got)
	}
}
