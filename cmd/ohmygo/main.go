// Command ohmygo is the Go AI-agent skill CLI: new, doctor, init, audit, clean, gate, install, version.
package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"runtime"
	"runtime/debug"
	"strings"
	"time"

	"github.com/boracomet/ohmyGO/internal/audit"
	"github.com/boracomet/ohmyGO/internal/clean"
	"github.com/boracomet/ohmyGO/internal/doctor"
	"github.com/boracomet/ohmyGO/internal/fix"
	"github.com/boracomet/ohmyGO/internal/gate"
	"github.com/boracomet/ohmyGO/internal/hooks"
	"github.com/boracomet/ohmyGO/internal/initcmd"
	"github.com/boracomet/ohmyGO/internal/install"
	"github.com/boracomet/ohmyGO/internal/mcp"
	"github.com/boracomet/ohmyGO/internal/out"
	"github.com/boracomet/ohmyGO/internal/scaffold"
)

const usage = `ohmygo - audit, scaffold, build and gate Go projects (for humans and AI agents)

Usage: ohmygo <command> [flags]

Commands:
  new <kind> <name>   scaffold cli|lib|service|workspace|gui (--dry-run)
  doctor              audit toolchain, caches and conflicts
  init                add .golangci.yml, justfile, CI and config (--apply)
  audit               zero-compile AST scan, score 0-100 (--format sarif)
  fix                 rewrite safe findings, e.g. unwrapped fmt.Errorf (--apply)
  clean               measure and compact GOCACHE (--apply)
  gate                fmt, vet, lint, test, vuln, tidy
  install             install the agent skill into Claude, Codex, Gemini, Cursor, ...
  mcp                 serve audit, gate, doctor, fix, new as MCP tools over stdio
  hooks install       add a Claude Code Stop hook that runs the gate (--apply, --global)
  version             print the ohmygo version

Common flags: --json  --cwd DIR.  Exit codes: 0 clean, 2 blocking issue.
`

// version is set at release time with -ldflags "-X main.version=vX.Y.Z".
// When empty, the module version from `go install ...@vX.Y.Z` is used.
var version = ""

func buildVersion() string {
	if version != "" {
		return version
	}
	if bi, ok := debug.ReadBuildInfo(); ok && bi.Main.Version != "" && bi.Main.Version != "(devel)" {
		return bi.Main.Version
	}
	return "dev"
}

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

func run(args []string, stdout, stderr io.Writer) int { return runIO(args, os.Stdin, stdout, stderr) }

func runIO(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		pr(stdout, usage)
		return 0
	}
	cmd, rest := args[0], args[1:]
	if cmd == "--version" || cmd == "-v" {
		cmd = "version"
	}
	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	fs.SetOutput(stderr)
	asJSON := fs.Bool("json", false, "machine-readable output")
	cwd := fs.String("cwd", ".", "project directory")

	// parse accepts flags before and after positional arguments.
	parse := func(args []string) ([]string, error) {
		var pos []string
		for {
			if err := fs.Parse(args); err != nil {
				return nil, err
			}
			if fs.NArg() == 0 {
				return pos, nil
			}
			pos = append(pos, fs.Arg(0))
			args = fs.Args()[1:]
		}
	}
	var code int
	var err error
	var pos []string
	switch cmd {
	case "audit":
		strict := fs.Bool("strict", false, "warnings also block")
		list := fs.Bool("list-rules", false, "print rules and exit")
		exclude := fs.String("exclude", "", "comma-separated path prefixes to skip, e.g. other/,generated/")
		format := fs.String("format", "text", "output format: text, json or sarif (for GitHub code scanning)")
		base := fs.String("base", "", "git revision whose go.mod is the NEW_DEPENDENCY baseline (default HEAD), e.g. origin/main")
		if err = fs.Parse(rest); err != nil {
			return 2
		}
		if *asJSON {
			*format = "json"
		}
		code, err = cmdAudit(stdout, audit.Options{CWD: *cwd, Strict: *strict, Exclude: splitList(*exclude), BaseRef: *base}, *format, *list)
	case "gate":
		strict := fs.Bool("strict", false, "degraded gates also fail")
		timeout := fs.Duration("timeout", 5*time.Minute, "per-step timeout")
		if err = fs.Parse(rest); err != nil {
			return 2
		}
		code, err = cmdGate(stdout, *cwd, *asJSON, *strict, *timeout)
	case "fix":
		apply := fs.Bool("apply", false, "write the changes (default is to list them)")
		if err = fs.Parse(rest); err != nil {
			return 2
		}
		code, err = cmdFix(stdout, fix.Options{CWD: *cwd, Apply: *apply}, *asJSON)
	case "doctor":
		if err = fs.Parse(rest); err != nil {
			return 2
		}
		code, err = cmdDoctor(stdout, *cwd, *asJSON)
	case "init":
		apply := fs.Bool("apply", false, "write files (default is dry-run)")
		_ = fs.Bool("dry-run", false, "plan only (default)") // accepted for ohmyrust parity
		force := fs.Bool("force", false, "overwrite existing files")
		ci := fs.String("ci", "", "also write CI workflow: github")
		if err = fs.Parse(rest); err != nil {
			return 2
		}
		code, err = cmdInit(stdout, initcmd.Options{CWD: *cwd, Apply: *apply, Force: *force, CI: *ci}, *asJSON)
	case "clean":
		apply := fs.Bool("apply", false, "run go clean (default is measure only)")
		mod := fs.Bool("modcache", false, "also clear the module cache")
		minMB := fs.Int64("min-mb", 0, "only clean when GOCACHE is larger than this many MiB")
		if err = fs.Parse(rest); err != nil {
			return 2
		}
		code, err = cmdClean(stdout, clean.Options{CWD: *cwd, Apply: *apply, ModCache: *mod, MinMB: *minMB}, *asJSON)
	case "hooks":
		apply := fs.Bool("apply", false, "write the settings file (default is dry-run)")
		global := fs.Bool("global", false, "use ~/.claude/settings.json instead of the project")
		timeout := fs.Duration("timeout", 5*time.Minute, "per-step gate timeout (stop)")
		if pos, err = parse(rest); err != nil {
			return 2
		}
		switch {
		case len(pos) == 1 && pos[0] == "stop":
			return hooks.Stop(stdin, stderr, *timeout)
		case len(pos) == 1 && pos[0] == "install":
			code, err = cmdHooksInstall(stdout, hooks.InstallOptions{Project: *cwd, Global: *global, Apply: *apply}, *asJSON)
		default:
			pl(stderr, "usage: ohmygo hooks install [--cwd DIR | --global] [--apply]   (the hook itself runs `ohmygo hooks stop`)")
			return 2
		}
	case "mcp":
		if err = fs.Parse(rest); err != nil {
			return 2
		}
		err = mcp.Serve(stdin, stdout, buildVersion())
	case "version":
		if err = fs.Parse(rest); err != nil {
			return 2
		}
		err = cmdVersion(stdout, *asJSON)
	case "new":
		module := fs.String("module", "", "Go module path (default: project name)")
		dryRun := fs.Bool("dry-run", false, "list the files without writing them")
		if pos, err = parse(rest); err != nil {
			return 2
		}
		if len(pos) != 2 {
			pf(stderr, "usage: ohmygo new <%s> <name> [--module path] [--cwd parent] [--dry-run]\n", strings.Join(scaffold.Kinds, "|"))
			return 2
		}
		code, err = cmdNew(stdout, scaffold.Options{Kind: pos[0], Name: pos[1], Module: *module, Parent: *cwd, DryRun: *dryRun}, *asJSON)
	case "install":
		target := fs.String("target", "", "claude|codex|gemini|cursor|opencode|agents")
		all := fs.Bool("all", false, "install to every agent directory")
		project := fs.String("project", "", "install into DIR/.agents/skills/ohmygo")
		if err = fs.Parse(rest); err != nil {
			return 2
		}
		code, err = cmdInstall(stdout, install.Options{Target: *target, All: *all, Project: *project}, *asJSON)
	default:
		pf(stderr, "unknown command %q\n\n%s", cmd, usage)
		return 2
	}
	if err != nil {
		pl(stderr, "ohmygo:", err)
		return 2
	}
	return code
}

func exit(blocking bool) int {
	if blocking {
		return out.ExitBlocking
	}
	return out.ExitOK
}

func splitList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func cmdAudit(w io.Writer, opts audit.Options, format string, list bool) (int, error) {
	if format != "text" && format != "json" && format != "sarif" {
		return 2, fmt.Errorf("unknown --format %q (use text, json or sarif)", format)
	}
	if list {
		for _, r := range audit.Rules {
			pf(w, "%-20s %-5s %s\n", r.ID, r.Severity, r.Summary)
		}
		return 0, nil
	}
	rep, err := audit.Run(opts)
	if err != nil {
		return 2, err
	}
	switch format {
	case "json":
		return exit(rep.Blocking), out.JSON(w, rep)
	case "sarif":
		return exit(rep.Blocking), out.JSON(w, audit.SARIF(rep, buildVersion()))
	}
	for _, f := range rep.Findings {
		pf(w, "%s:%d: [%s/%s] %s\n", f.File, f.Line, f.Severity, f.Rule, f.Message)
	}
	pf(w, "score %d/100 | %d files | %d errors | %d warnings | %d waived\n", rep.Score, rep.Files, rep.Errors, rep.Warnings, rep.Waived)
	return exit(rep.Blocking), nil
}

func cmdGate(w io.Writer, cwd string, asJSON, strict bool, timeout time.Duration) (int, error) {
	rep := gate.Run(gate.Options{CWD: cwd, Strict: strict, Timeout: timeout})
	if asJSON {
		return rep.ExitCode, out.JSON(w, rep)
	}
	if rep.Error != "" {
		pl(w, "gate: "+rep.Error)
	}
	for _, s := range rep.Steps {
		pf(w, "%-9s %-6s %5dms  %s\n", s.Status, s.Name, s.DurationMS, s.Command)
		if s.Status != gate.Pass && s.Output != "" {
			pl(w, "          "+strings.ReplaceAll(s.Output, "\n", "\n          "))
		}
	}
	pf(w, "gate: %s\n", rep.Status)
	return rep.ExitCode, nil
}

func cmdDoctor(w io.Writer, cwd string, asJSON bool) (int, error) {
	rep := doctor.Run(cwd)
	if asJSON {
		return rep.ExitCode, out.JSON(w, rep)
	}
	for _, t := range rep.Tools {
		mark := "ok     "
		if !t.Found {
			mark = "missing"
		}
		pf(w, "%s %-14s %s %s\n", mark, t.Name, t.Purpose, t.Version)
	}
	for k, v := range rep.CacheBytes {
		pf(w, "cache   %-10s %.1f MiB\n", k, float64(v)/1048576)
	}
	for _, i := range rep.Issues {
		tag := "warn"
		if i.Blocking {
			tag = "BLOCK"
		}
		pf(w, "%-5s %s: %s\n", tag, i.Code, i.Message)
	}
	return rep.ExitCode, nil
}

func cmdInit(w io.Writer, o initcmd.Options, asJSON bool) (int, error) {
	rep, err := initcmd.Run(o)
	if err != nil {
		return 2, err
	}
	if asJSON {
		return 0, out.JSON(w, rep)
	}
	verb := "would"
	if rep.Applied {
		verb = "did"
	}
	for _, a := range rep.Actions {
		pf(w, "%s %-12s %s %s\n", verb, a.Op, a.Path, a.Reason)
	}
	if !rep.Applied {
		pl(w, "dry run; pass --apply to write")
	}
	return 0, nil
}

func cmdClean(w io.Writer, o clean.Options, asJSON bool) (int, error) {
	rep, err := clean.Run(o)
	if err != nil {
		return 2, err
	}
	if asJSON {
		return 0, out.JSON(w, rep)
	}
	for k, b := range rep.Before {
		pf(w, "%-10s %.1f MiB\n", k, float64(b)/1048576)
	}
	for _, c := range rep.Commands {
		pl(w, c)
	}
	if rep.Applied {
		pf(w, "freed %.1f MiB\n", float64(rep.Freed)/1048576)
	}
	return 0, nil
}

func cmdNew(w io.Writer, o scaffold.Options, asJSON bool) (int, error) {
	rep, err := scaffold.Run(o)
	if err != nil {
		return 2, err
	}
	if asJSON {
		return 0, out.JSON(w, rep)
	}
	if rep.DryRun {
		for _, f := range rep.Files {
			pl(w, "would create "+f)
		}
		pf(w, "dry run: %s %q in %s (%d files); drop --dry-run to write\n", rep.Kind, rep.Name, rep.Dir, len(rep.Files))
		return 0, nil
	}
	pf(w, "created %s %q in %s (%d files)\nnext: %s\n", rep.Kind, rep.Name, rep.Dir, len(rep.Files), rep.Next)
	return 0, nil
}

func cmdFix(w io.Writer, o fix.Options, asJSON bool) (int, error) {
	rep, err := fix.Run(o)
	if err != nil {
		return 2, err
	}
	if asJSON {
		return 0, out.JSON(w, rep)
	}
	verb := "would fix"
	if rep.Applied {
		verb = "fixed"
	}
	for _, c := range rep.Changes {
		pf(w, "%s %s:%d [%s] %s -> %s\n", verb, c.File, c.Line, c.Rule, c.Before, c.After)
	}
	switch {
	case len(rep.Changes) == 0:
		pl(w, "nothing to fix")
	case !rep.Applied:
		pf(w, "%d change(s); pass --apply to write\n", len(rep.Changes))
	}
	return 0, nil
}

func cmdHooksInstall(w io.Writer, o hooks.InstallOptions, asJSON bool) (int, error) {
	rep, err := hooks.Install(o)
	if err != nil {
		return 2, err
	}
	if asJSON {
		return 0, out.JSON(w, rep)
	}
	switch {
	case rep.Action == "already-installed":
		pl(w, "Stop hook already in "+rep.Settings)
	case rep.Applied:
		pl(w, "added Stop hook `"+hooks.StopCommand+"` to "+rep.Settings)
	default:
		pl(w, "would add Stop hook `"+hooks.StopCommand+"` to "+rep.Settings+"; pass --apply to write")
	}
	return 0, nil
}

func cmdVersion(w io.Writer, asJSON bool) error {
	v := struct {
		Version string `json:"version"`
		Go      string `json:"go"`
	}{buildVersion(), runtime.Version()}
	if asJSON {
		return out.JSON(w, v)
	}
	pf(w, "ohmygo %s (%s)\n", v.Version, v.Go)
	return nil
}

func cmdInstall(w io.Writer, o install.Options, asJSON bool) (int, error) {
	res, err := install.Run(o)
	if err != nil {
		return 2, err
	}
	code := 0
	if asJSON {
		for _, r := range res {
			if !r.OK {
				code = 2
			}
		}
		return code, out.JSON(w, res)
	}
	for _, r := range res {
		if r.OK {
			pf(w, "installed %-9s %s\n", r.Agent, r.Path)
		} else {
			code = 2
			pf(w, "FAILED    %-9s %s: %s\n", r.Agent, r.Path, r.Error)
		}
	}
	return code, nil
}

// Output helpers: a failed write to stdout/stderr has no useful recovery in a CLI.
func pf(w io.Writer, format string, a ...any) { _, _ = fmt.Fprintf(w, format, a...) } //nolint:errcheck // CLI output write
func pl(w io.Writer, a ...any)                { _, _ = fmt.Fprintln(w, a...) }        //nolint:errcheck // CLI output write
func pr(w io.Writer, a ...any)                { _, _ = fmt.Fprint(w, a...) }          //nolint:errcheck // CLI output write
