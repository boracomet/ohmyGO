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
	"strings"

	"github.com/boracomet/ohmyGO/internal/initcmd"
	"github.com/boracomet/ohmyGO/skills"
)

// Kinds lists the supported blueprints.
var Kinds = []string{"cli", "lib", "service", "workspace"}

// Report is the scaffold result.
type Report struct {
	Kind   string   `json:"kind"`
	Name   string   `json:"name"`
	Module string   `json:"module"`
	Dir    string   `json:"dir"`
	Files  []string `json:"files"`
}

// Options control a run.
type Options struct {
	Kind, Name, Module, Parent string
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

	files := blueprint(o.Kind)
	rep := &Report{Kind: o.Kind, Name: o.Name, Module: mod, Dir: dir}
	for rel, body := range files {
		rel = v.Replace(rel)
		if err := initcmd.WriteFile(filepath.Join(dir, filepath.FromSlash(rel)), []byte(v.Replace(body))); err != nil {
			return nil, err
		}
		rep.Files = append(rep.Files, rel)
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
		if err := initcmd.WriteFile(filepath.Join(dir, a.dst), data); err != nil {
			return nil, err
		}
		rep.Files = append(rep.Files, a.dst)
	}
	if err := initcmd.WriteFile(filepath.Join(dir, ".ohmygo", "project.json"), []byte("{\n  \"version\": 1,\n  \"kind\": \""+o.Kind+"\",\n  \"waivers\": []\n}\n")); err != nil {
		return nil, err
	}
	rep.Files = append(rep.Files, ".ohmygo/project.json")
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
