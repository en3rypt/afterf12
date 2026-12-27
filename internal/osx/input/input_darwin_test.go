package input

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
)

// init keeps TestMain on the main thread.
func init() { runtime.LockOSThread() }

// The layout and the password field are read on the main thread, so it runs its
// loop while the tests run beside it, as the program's main loop does.
func TestMain(m *testing.M) {
	done := make(chan int)
	go func() { done <- m.Run() }()
	for {
		select {
		case code := <-done:
			os.Exit(code)
		default:
			pumpRunLoop(50 * time.Millisecond)
			time.Sleep(10 * time.Millisecond)
		}
	}
}

// TestRule105: no test sends a key. The last function refuses in a test program,
// and it is the only way to macOS's post.
func TestRule105(t *testing.T) {
	t.Run("refuses", func(t *testing.T) {
		defer func() {
			if got := recover(); got != "input: a test tried to send a key" {
				t.Errorf("recovered %v", got)
			}
		}()
		// The zero Event is of no kind: nothing would be sent for it even
		// without the refusal.
		err := post(Event{})
		t.Errorf("post returned %v", err)
	})

	t.Run("a Sender's own post is that function", func(t *testing.T) {
		got := reflect.ValueOf(New(Options{}).o.Post).Pointer()
		if got != reflect.ValueOf(post).Pointer() {
			t.Error("another function sends when none is given")
		}
	})

	// The rest reads the source: nothing here is run.
	sources := map[string]string{}
	names, err := filepath.Glob("*")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		sources[name] = string(data)
	}
	for call, file := range map[string]string{
		"CGEventPost(":              "input_darwin.m",
		"CGRequestPostEventAccess(": "input_darwin.m",
		"C.deckInputSend(":          "input_darwin.go",
		"C.deckInputAsk(":           "input_darwin.go",
	} {
		for name, source := range sources {
			want := 0
			if name == file {
				want = 1
			}
			if got := strings.Count(source, call); got != want {
				t.Errorf("%s names %s %d times, want %d", name, call, got, want)
			}
		}
	}

	parsed, err := parser.ParseFile(token.NewFileSet(), "input_darwin.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	guarded := map[string]bool{}
	for _, d := range parsed.Decls {
		f, ok := d.(*ast.FuncDecl)
		if !ok || len(f.Body.List) == 0 {
			continue
		}
		first, ok := f.Body.List[0].(*ast.IfStmt)
		if !ok || len(first.Body.List) != 1 {
			continue
		}
		cond, ok := first.Cond.(*ast.CallExpr)
		if !ok || dotted(cond.Fun) != "testing.Testing" {
			continue
		}
		if stmt, ok := first.Body.List[0].(*ast.ExprStmt); ok {
			call, ok := stmt.X.(*ast.CallExpr)
			if !ok {
				continue
			}
			if id, ok := call.Fun.(*ast.Ident); ok && id.Name == "panic" {
				guarded[f.Name.Name] = true
			}
		}
	}
	for _, name := range []string{"post", "Ask"} {
		if !guarded[name] {
			t.Errorf("%s does not begin by refusing in a test program", name)
		}
	}
}

// dotted is "a.b" for that expression.
func dotted(e ast.Expr) string {
	s, ok := e.(*ast.SelectorExpr)
	if !ok {
		return ""
	}
	x, ok := s.X.(*ast.Ident)
	if !ok {
		return ""
	}
	return x.Name + "." + s.Sel.Name
}

// The layout of this Mac, which is only read. The test runs beside the main
// thread; the read itself waits for the main thread, where TestMain's loop runs
// it.
func TestLayoutOfThisMac(t *testing.T) {
	if onMainThread() {
		t.Fatal("the test is on the main thread")
	}
	layout, err := readLayout()
	if err != nil {
		t.Fatal(err)
	}
	code, shift, ok := layout.find('p', true)
	if !ok || shift {
		t.Fatalf("⌘P: code %d, shift %v, found %v", code, shift, ok)
	}
	plain, _, plainOK := layout.find('p', false)
	t.Logf("p: key code %d with Command; %d without (found %v)", code, plain, plainOK)
}

// What only reads answers without asking anyone. The values are the Mac's.
func TestReads(t *testing.T) {
	t.Logf("allowed %v, a key held %v, a password field %v", Allowed(), held(), passwordField())
}
