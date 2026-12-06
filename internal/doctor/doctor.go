// Package doctor audits the Go toolchain, cache layout and project config.
package doctor

import (
	"context"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Tool describes one optional or required binary.
type Tool struct {
	Name     string `json:"name"`
	Required bool   `json:"required"`
	Found    bool   `json:"found"`
	Version  string `json:"version,omitempty"`
	Purpose  string `json:"purpose"`
}

// Issue is a blocking conflict or a non-blocking warning.
type Issue struct {
	Code     string `json:"code"`
	Blocking bool   `json:"blocking"`
	Message  string `json:"message"`
}

// Report is the doctor result.
type Report struct {
	CWD        string            `json:"cwd"`
	Tools      []Tool            `json:"tools"`
	Env        map[string]string `json:"env"`
	CacheBytes map[string]int64  `json:"cache_bytes"`
	Project    map[string]bool   `json:"project_files"`
	Issues     []Issue           `json:"issues"`
	ExitCode   int               `json:"exit_code"`
}

var toolList = []Tool{
	{Name: "go", Required: true, Purpose: "compiler and toolchain"},
	{Name: "gofmt", Required: true, Purpose: "formatting gate"},
	{Name: "golangci-lint", Purpose: "lint gate (v2)"},
	{Name: "govulncheck", Purpose: "vulnerability gate"},
	{Name: "goimports", Purpose: "import grouping"},
	{Name: "gotestsum", Purpose: "readable test output"},
	{Name: "air", Purpose: "hot reload for services"},
	{Name: "gow", Purpose: "watch and re-run go commands"},
	{Name: "gremlins", Purpose: "mutation testing"},
	{Name: "staticcheck", Purpose: "extra static analysis"},
	{Name: "just", Purpose: "task runner for the generated justfile"},
}

// Run inspects the machine and the project at cwd.
func Run(cwd string) *Report {
	abs, err := filepath.Abs(cwd)
	if err != nil {
		abs = cwd
	}
	r := &Report{CWD: abs, Env: map[string]string{}, CacheBytes: map[string]int64{}, Project: map[string]bool{}, Issues: []Issue{}}

	for _, t := range toolList {
		path, lookErr := exec.LookPath(t.Name)
		t.Found = lookErr == nil
		if t.Found && t.Name == "go" {
			t.Version = goOut("version")
		}
		_ = path
		r.Tools = append(r.Tools, t)
		if t.Required && !t.Found {
			r.add("MISSING_"+strings.ToUpper(t.Name), true, t.Name+" is required but not on PATH")
		}
	}

	for _, k := range []string{"GOFLAGS", "GOCACHE", "GOMODCACHE", "GOTOOLCHAIN", "CGO_ENABLED", "GOCACHEPROG"} {
		if v := goOut("env", k); v != "" {
			r.Env[k] = v
		}
	}
	for _, k := range []string{"GOCACHE", "GOMODCACHE"} {
		if dir := r.Env[k]; dir != "" {
			r.CacheBytes[k] = dirSize(dir)
		}
	}

	for _, f := range []string{"go.mod", "go.sum", "go.work", ".golangci.yml", "justfile", ".ohmygo/project.json", ".github/workflows/ci.yml"} {
		_, statErr := os.Stat(filepath.Join(abs, filepath.FromSlash(f)))
		r.Project[f] = statErr == nil
	}

	r.checkProject(abs)
	for _, i := range r.Issues {
		if i.Blocking {
			r.ExitCode = 2
		}
	}
	return r
}

func (r *Report) add(code string, blocking bool, msg string) {
	r.Issues = append(r.Issues, Issue{Code: code, Blocking: blocking, Message: msg})
}

func (r *Report) checkProject(cwd string) {
	if !r.Project["go.mod"] {
		r.add("NO_GO_MOD", false, "no go.mod in "+cwd+"; run `ohmygo new` or `go mod init`")
		return
	}
	flags := r.Env["GOFLAGS"]
	if strings.Contains(flags, "-mod=vendor") {
		if _, err := os.Stat(filepath.Join(cwd, "vendor")); err != nil {
			r.add("VENDOR_FLAG_NO_VENDOR", true, "GOFLAGS has -mod=vendor but there is no vendor/ directory")
		}
	}
	if strings.Contains(flags, "-race") && r.Env["CGO_ENABLED"] == "0" {
		r.add("RACE_WITHOUT_CGO", true, "GOFLAGS has -race but CGO_ENABLED=0; the race detector needs cgo")
	}
	if want := goDirective(cwd); want != "" && r.Env["GOTOOLCHAIN"] == "local" {
		if have := goOut("env", "GOVERSION"); versionLess(have, want) {
			r.add("TOOLCHAIN_TOO_OLD", true, "go.mod needs go "+want+" but local toolchain is "+have+" and GOTOOLCHAIN=local")
		}
	}
	if !r.Project[".golangci.yml"] {
		r.add("NO_GOLANGCI_CONFIG", false, "no .golangci.yml; run `ohmygo init --apply`")
	}
	if !r.Project[".ohmygo/project.json"] {
		r.add("NO_OHMYGO_CONFIG", false, "no .ohmygo/project.json; run `ohmygo init --apply`")
	}
}

func goDirective(cwd string) string {
	data, err := os.ReadFile(filepath.Join(cwd, "go.mod"))
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(data), "\n") {
		f := strings.Fields(line)
		if len(f) == 2 && f[0] == "go" {
			return f[1]
		}
	}
	return ""
}

// versionLess compares "go1.22.3" style (have) with "1.22" style (want).
func versionLess(have, want string) bool {
	h, w := parts(strings.TrimPrefix(have, "go")), parts(want)
	for i := 0; i < len(w); i++ {
		hv := 0
		if i < len(h) {
			hv = h[i]
		}
		if hv != w[i] {
			return hv < w[i]
		}
	}
	return false
}

func parts(v string) []int {
	var out []int
	for _, p := range strings.Split(v, ".") {
		n, err := strconv.Atoi(p)
		if err != nil {
			break
		}
		out = append(out, n)
	}
	return out
}

func goOut(args ...string) string {
	out, err := exec.CommandContext(context.Background(), "go", args...).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// sizeBudget bounds how long a cache measurement may take; huge module caches
// would otherwise stall doctor for minutes.
const sizeBudget = 4 * time.Second

func dirSize(dir string) int64 {
	var total int64
	deadline := time.Now().Add(sizeBudget)
	// Errors on single entries (permissions, races with cleanup) only make the size approximate.
	_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error { //nolint:errcheck // best-effort size
		if time.Now().After(deadline) {
			return fs.SkipAll
		}
		if err != nil {
			return fs.SkipDir //nolint:nilerr // unreadable entries only make the size approximate
		}
		if d.IsDir() {
			return nil
		}
		if info, infoErr := d.Info(); infoErr == nil {
			total += info.Size()
		}
		return nil
	})
	return total
}

// DirSize measures dir (lower bound when the time budget is hit); used by clean.
func DirSize(dir string) int64 { return dirSize(dir) }
