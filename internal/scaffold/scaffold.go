// Package scaffold generates lint-clean Go project blueprints.
package scaffold

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/boracomet/ohmyGO/internal/initcmd"
	"github.com/boracomet/ohmyGO/skills"
)

// Kinds lists the supported blueprints.
var Kinds = []string{"cli", "lib", "service", "workspace", "gui"}

// The gui blueprint pins the MyGo release it was written against, and the
// Go release that MyGo needs.
const (
	MygoVersion = "v1.0.0-beta.4"
	mygoGo      = "1.27.3"
)

// gitignoreExtra is appended to the shared .gitignore for a kind.
var gitignoreExtra = map[string]string{
	"gui": "\n# MyGo build output\n/build/\n/.mygo/\nmygo_windows_*.syso\n",
}

// Report is the scaffold result.
type Report struct {
	Kind   string   `json:"kind"`
	Name   string   `json:"name"`
	Module string   `json:"module"`
	Dir    string   `json:"dir"`
	Files  []string `json:"files"`
	DryRun bool     `json:"dry_run,omitempty"`
	// Next is the command to run in the new project.
	Next string `json:"next"`
}

// Options control a run.
type Options struct {
	Kind, Name, Module, Parent string
	DryRun                     bool // report the files without writing them
}

var nameRe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]*$`)

func goMinor() string {
	out, err := exec.CommandContext(context.Background(), "go", "env", "GOVERSION").Output()
	if err != nil {
		return "1.22"
	}
	p := strings.Split(strings.TrimPrefix(strings.TrimSpace(string(out)), "go"), ".")
	if len(p) < 2 {
		return "1.22"
	}
	return p[0] + "." + p[1]
}

// Run writes the blueprint into Parent/Name. It refuses to touch a non-empty directory.
func Run(o Options) (*Report, error) {
	valid := false
	for _, k := range Kinds {
		valid = valid || k == o.Kind
	}
	if !valid {
		return nil, fmt.Errorf("unknown kind %q (use one of %s)", o.Kind, strings.Join(Kinds, ", "))
	}
	if !nameRe.MatchString(o.Name) {
		return nil, fmt.Errorf("invalid project name %q", o.Name)
	}
	mod := o.Module
	if mod == "" {
		mod = o.Name
	}
	dir := filepath.Join(o.Parent, o.Name)
	if entries, err := os.ReadDir(dir); err == nil && len(entries) > 0 {
		return nil, fmt.Errorf("%s exists and is not empty", dir)
	}
	pkg := strings.ReplaceAll(strings.ToLower(o.Name), "-", "")
	v := strings.NewReplacer("{{MODULE}}", mod, "{{NAME}}", o.Name, "{{PKG}}", pkg, "{{GO}}", goMinor())

	files := map[string][]byte{}
	for rel, body := range blueprint(o.Kind) {
		files[v.Replace(rel)] = []byte(v.Replace(body))
	}
	for _, a := range []struct{ src, dst string }{
		{"assets/golangci.yml", ".golangci.yml"},
		{"assets/justfile", "justfile"},
		{"assets/gitignore", ".gitignore"},
		{"assets/ci.yml", ".github/workflows/ci.yml"},
	} {
		data, err := fs.ReadFile(skills.FS, skills.Root+"/"+a.src)
		if err != nil {
			return nil, fmt.Errorf("embedded asset %s: %w", a.src, err)
		}
		files[a.dst] = data
	}
	if extra := gitignoreExtra[o.Kind]; extra != "" {
		files[".gitignore"] = append(files[".gitignore"], extra...)
	}
	files[".ohmygo/project.json"] = []byte("{\n  \"version\": 1,\n  \"kind\": \"" + o.Kind + "\",\n  \"waivers\": []\n}\n")

	rep := &Report{Kind: o.Kind, Name: o.Name, Module: mod, Dir: dir, DryRun: o.DryRun, Next: "cd " + dir + " && ohmygo gate"}
	if o.Kind == "gui" {
		rep.Next = "cd " + dir + " && go mod tidy && go tool mygo dev"
	}
	for rel := range files {
		rep.Files = append(rep.Files, rel)
	}
	sort.Strings(rep.Files)
	if o.DryRun {
		return rep, nil
	}
	for _, rel := range rep.Files {
		if err := initcmd.WriteFile(filepath.Join(dir, filepath.FromSlash(rel)), files[rel]); err != nil {
			return nil, err
		}
	}
	return rep, nil
}

func blueprint(kind string) map[string]string {
	switch kind {
	case "lib":
		return map[string]string{
			"go.mod":          "module {{MODULE}}\n\ngo {{GO}}\n",
			"{{PKG}}.go":      libSrc,
			"{{PKG}}_test.go": libTest,
			"README.md":       "# {{NAME}}\n\nGo library scaffolded by ohmygo.\n",
		}
	case "service":
		return map[string]string{
			"go.mod":                         "module {{MODULE}}\n\ngo {{GO}}\n",
			"cmd/{{NAME}}/main.go":           serviceMain,
			"internal/server/server.go":      serverSrc,
			"internal/server/server_test.go": serverTest,
			"README.md":                      "# {{NAME}}\n\nHTTP service scaffolded by ohmygo (stdlib net/http, slog, graceful shutdown).\n",
		}
	case "workspace":
		return map[string]string{
			"go.work":         "go {{GO}}\n\nuse (\n\t./app\n\t./lib\n)\n",
			"app/go.mod":      "module {{MODULE}}/app\n\ngo {{GO}}\n\nrequire {{MODULE}}/lib v0.0.0\n\nreplace {{MODULE}}/lib => ../lib\n",
			"app/main.go":     workspaceApp,
			"lib/go.mod":      "module {{MODULE}}/lib\n\ngo {{GO}}\n",
			"lib/lib.go":      "// Package lib is the shared workspace library.\npackage lib\n\n// Greeting returns the greeting for name.\nfunc Greeting(name string) string { return \"hello, \" + name }\n",
			"lib/lib_test.go": "package lib\n\nimport \"testing\"\n\nfunc TestGreeting(t *testing.T) {\n\tif got := Greeting(\"go\"); got != \"hello, go\" {\n\t\tt.Fatalf(\"got %q\", got)\n\t}\n}\n",
			"README.md":       "# {{NAME}}\n\nGo workspace scaffolded by ohmygo (`app` + `lib`).\n",
		}
	case "gui":
		return map[string]string{
			"go.mod":                       "module {{MODULE}}\n\ngo " + mygoGo + "\n\ntool github.com/egoist/mygo/cmd/mygo\n\nrequire github.com/egoist/mygo " + MygoVersion + "\n",
			"main.go":                      guiMain,
			"view.go":                      guiView,
			"view_test.go":                 guiViewTest,
			"internal/greet/greet.go":      guiGreet,
			"internal/greet/greet_test.go": guiGreetTest,
			"mygo.json":                    "{\n  \"name\": \"{{NAME}}\",\n  \"identifier\": \"com.example.{{PKG}}\",\n  \"version\": \"0.1.0\",\n  \"out\": \"build\"\n}\n",
			"README.md":                    guiReadme,
		}
	default:
		return map[string]string{
			"go.mod":                   "module {{MODULE}}\n\ngo {{GO}}\n",
			"cmd/{{NAME}}/main.go":     cliMain,
			"internal/app/app.go":      cliApp,
			"internal/app/app_test.go": cliTest,
			"README.md":                "# {{NAME}}\n\nCLI scaffolded by ohmygo.\n",
		}
	}
}

const libSrc = `// Package {{PKG}} is a Go library scaffolded by ohmygo.
package {{PKG}}

import (
	"errors"
	"fmt"
)

// ErrEmptyName is returned when Greet receives an empty name.
var ErrEmptyName = errors.New("empty name")

// Greet returns a greeting for name.
func Greet(name string) (string, error) {
	if name == "" {
		return "", fmt.Errorf("greet: %w", ErrEmptyName)
	}
	return "hello, " + name, nil
}
`

const libTest = `package {{PKG}}

import (
	"errors"
	"testing"
)

func TestGreet(t *testing.T) {
	got, err := Greet("go")
	if err != nil || got != "hello, go" {
		t.Fatalf("Greet = %q, %v", got, err)
	}
	if _, err := Greet(""); !errors.Is(err, ErrEmptyName) {
		t.Fatalf("want ErrEmptyName, got %v", err)
	}
}
`

const cliMain = `// Command {{NAME}} is a CLI scaffolded by ohmygo.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"

	"{{MODULE}}/internal/app"
)

func main() { os.Exit(run()) }

func run() int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := app.Run(ctx, os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		return 1
	}
	return 0
}
`

const cliApp = `// Package app holds the CLI logic so it stays testable.
package app

import (
	"context"
	"fmt"
	"io"
)

// Run executes the CLI with args and writes results to w.
func Run(ctx context.Context, args []string, w io.Writer) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("run: %w", err)
	}
	if _, err := fmt.Fprintf(w, "{{NAME}}: %d args\n", len(args)); err != nil {
		return fmt.Errorf("write output: %w", err)
	}
	return nil
}
`

const cliTest = `package app

import (
	"bytes"
	"context"
	"testing"
)

func TestRun(t *testing.T) {
	var buf bytes.Buffer
	if err := Run(context.Background(), []string{"a"}, &buf); err != nil {
		t.Fatal(err)
	}
	if buf.String() != "{{NAME}}: 1 args\n" {
		t.Fatalf("got %q", buf.String())
	}
}
`

const serviceMain = `// Command {{NAME}} is an HTTP service scaffolded by ohmygo.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"time"

	"{{MODULE}}/internal/server"
)

func main() { os.Exit(run()) }

func run() int {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	srv := &http.Server{
		Addr:              ":8080",
		Handler:           server.New(log),
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			log.Error("shutdown", "err", err)
		}
	}()
	log.Info("listening", "addr", srv.Addr)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Error("serve", "err", err)
		return 1
	}
	return 0
}
`

const serverSrc = `// Package server wires the HTTP handlers.
package server

import (
	"log/slog"
	"net/http"
)

// New returns the service handler.
func New(log *slog.Logger) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		if _, err := w.Write([]byte("ok")); err != nil {
			log.Error("write healthz", "err", err)
		}
	})
	return mux
}
`

const serverTest = `package server

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHealthz(t *testing.T) {
	rec := httptest.NewRecorder()
	// http.NewRequestWithContext works on every Go release; httptest.NewRequestWithContext needs Go 1.23+.
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, "/healthz", http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	New(slog.Default()).ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
}
`

const workspaceApp = `package main

import (
	"fmt"

	"{{MODULE}}/lib"
)

func main() { fmt.Println(lib.Greeting("workspace")) }
`

const guiMain = `// Command {{NAME}} is a desktop app scaffolded by ohmygo with MyGo (native UI, no cgo).
package main

import (
	"log"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func main() {
	a := newApp()
	mygo.App.WhenReady(func() {
		mygo.NewWindow(mygo.WindowOptions{
			Title:     "{{NAME}}",
			Width:     480,
			Height:    360,
			MinWidth:  320,
			MinHeight: 280,
			StateKey:  "main",
			Content:   ui.View(a.view),
		})
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
`

const guiView = `package main

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"{{MODULE}}/internal/greet"
)

// app holds the window state in signals; the elements bound to them update on change.
type app struct {
	name  *ui.Signal[string]
	count *ui.Signal[int]
}

func newApp() *app { return &app{name: ui.NewSignal(""), count: ui.NewSignal(0)} }

var page = s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(16), s.Padding(24))

// view builds the window once. Logic lives in internal/ so it stays testable without MyGo.
func (a *app) view() {
	ui.Column().Style(page).Children(func() {
		ui.Text("{{NAME}}").Style(s.FontSize(26), s.FontWeight(s.Bold))
		ui.TextInput(a.name).Placeholder("Your name").Label("Name").Style(s.Width(240))
		ui.Text(func() string { return greet.Greeting(a.name.Get()) })
		ui.Row().Style(s.Gap(10)).Children(func() {
			ui.Button("-").OnClick(func() { a.count.Update(func(n int) int { return n - 1 }) })
			ui.Textf("%d", a.count)
			ui.PrimaryButton("+").OnClick(func() { a.count.Update(func(n int) int { return n + 1 }) })
		})
	})
}
`

const guiViewTest = `package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// The view runs headless in tests: no display server needed.
func TestView(t *testing.T) {
	a := newApp()
	tt := ui.NewTester(a.view, 480, 360)
	if err := tt.Click("+"); err != nil {
		t.Fatal(err)
	}
	if a.count.Peek() != 1 || !tt.HasText("1") {
		t.Fatalf("count %d after one click, texts %q", a.count.Peek(), tt.Texts())
	}
	if err := tt.Click("Name"); err != nil {
		t.Fatal(err)
	}
	tt.Type("Ada")
	if !tt.HasText("Hello, Ada!") {
		t.Fatalf("texts %q after typing a name", tt.Texts())
	}
}
`

const guiGreet = `// Package greet holds the app logic, kept free of UI code.
package greet

import "strings"

// Greeting returns the greeting shown for name.
func Greeting(name string) string {
	if name = strings.TrimSpace(name); name != "" {
		return "Hello, " + name + "!"
	}
	return "Hello!"
}
`

const guiGreetTest = `package greet

import "testing"

func TestGreeting(t *testing.T) {
	for in, want := range map[string]string{"": "Hello!", "  ": "Hello!", "Ada": "Hello, Ada!"} {
		if got := Greeting(in); got != want {
			t.Errorf("Greeting(%q) = %q, want %q", in, got, want)
		}
	}
}
`

const guiReadme = "# {{NAME}}\n\nDesktop app scaffolded by ohmygo with [MyGo](https://github.com/egoist/mygo) " + MygoVersion + " (native UI, pure Go, no cgo). Needs Go " + mygoGo + "+.\n\n" +
	"```sh\ngo mod tidy        # fetch MyGo and write go.sum\ngo tool mygo dev   # run with live reload\ngo test ./...      # the view is tested headless\nohmygo gate\n```\n\n" +
	"Keep app logic in `internal/` (see `internal/greet`) so it is testable without a window.\n"
