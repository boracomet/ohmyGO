---
name: ohmygo
description: Autonomous Go engineering skill and CLI toolkit for AI coding agents. Scaffolds clean Go projects (CLI, library, HTTP service, workspace, MyGo desktop GUI), audits code for Go anti-patterns (ignored errors, production panics, context.Background in request paths, leaked goroutines), keeps GOCACHE and build output bounded, enforces golangci-lint v2 and govulncheck gates, and guides piece-by-piece porting with parity tests. Do not use for non-Go projects with no Go migration goal.
---

# ohmygo

Actionable Go engineering workflow for AI coding agents: **audit -> scaffold -> build -> gate**, backed by deterministic scripts and project memory in `.ohmygo/project.json`.

## Commands

| Command | Use when |
|---|---|
| `ohmygo new <cli\|lib\|service\|workspace\|gui> <name>` | Starting a project. `--dry-run` lists the files first. Generates module, lint config, task file, CI, and `.ohmygo/project.json`. See [project-templates](references/project-templates.md). |
| `ohmygo doctor` | Entering an existing Go repo. Reports Go version, GOCACHE/GOMODCACHE location and size, GOFLAGS, `go.work` state, and missing tools. |
| `ohmygo init` | Retrofitting lint config, CI, and project memory onto an existing module. |
| `ohmygo audit` | Fast scan for anti-patterns (no compile) with a score. Fix blocking findings first. See [agent-pitfalls](references/agent-pitfalls.md). |
| `ohmygo clean` | Inspecting or trimming cache and build output. See [build-and-cache](references/build-and-cache.md). |
| `ohmygo gate` | Before declaring work done: audit, gofmt, `go vet`, golangci-lint, `go test -race -shuffle=on`, govulncheck, `go mod tidy -diff`. Missing tools are reported as `degraded`. |
| `ohmygo install` | Copy this skill into Claude Code, Codex, Gemini, Cursor, OpenCode and the shared `~/.agents/skills` (`--target`, `--all`, `--project DIR`). |
| `ohmygo fix` | Rewrite safe findings (unwrapped `fmt.Errorf` becomes `%w`). Lists changes; `--apply` writes. |
| `ohmygo mcp` | Serve audit, gate, doctor, fix and new as MCP tools over stdio. |
| `ohmygo hooks install` | Add a Claude Code Stop hook so the turn cannot end while the gate fails (`--apply`, `--global`). |
| `ohmygo version` | Report the installed ohmygo version. |

Flags:
- `--json`: machine-readable output on stdout. Use it in agent loops.
- `--cwd <dir>`: project root. Defaults to the current directory.
- `--dry-run`: print planned changes and write nothing.
- `--apply`: required for `init` and `clean` to change files.

Exit codes: `0` clean. `2` blocking findings or a failed gate. Any other non-zero means the tool itself failed. Report that as a tool failure, not as a lint result.

## Agent Loop

1. **Audit.** `ohmygo audit --json --cwd <root>`. Run `ohmygo fix --apply` for the mechanical ones, then fix the remaining blocking findings by hand before adding features.
2. **Scaffold** only when no project exists. Prefer `ohmygo new` to hand-built layouts. Read `.ohmygo/project.json` and honor its locked decisions (`kind`, `ci`, `lints`) instead of asking again.
3. **Build and test.** Run `go build ./...` and `go test ./...`, or the faster loops in [fast-iteration](references/fast-iteration.md).
4. **Gate.** `ohmygo gate --json --cwd <root>`. Exit `0` means done. Exit `2` means go back to step 1 with the findings.

Verify honestly. Never report a gate as passed if it was skipped or degraded (for example, govulncheck not installed).

## Hard Invariants

1. No ignored errors. `_ = f()` or `v, _ := f()` on a fallible call is banned outside tests. A rare exception needs `//nolint:errcheck // <reason>`.
2. No `panic` in library packages. Return `error`. Panic only for programmer errors that cannot be recovered.
3. Wrap errors with `%w`. Test them with `errors.Is` and `errors.As`. Never match on error strings.
4. Every goroutine has an exit path tied to a `context.Context` or a channel close.
5. Request-path code uses the caller's `context.Context`. `context.Background()` is allowed only in `main`, tests, and background roots.
6. `init()` only registers values. No network, file I/O, env reads, or global connections.
7. Every lint suppression states a reason: `//nolint:<linter> // <reason>`.
8. Dependency changes come with `go mod tidy`, `govulncheck ./...`, and a clean `go.sum`. Never hand-edit `go.sum`. Prefer the standard library; `audit` reports every new direct module as `NEW_DEPENDENCY`. Add one only when the task needs it, say why, and let the user approve it into `allowed_modules`.
9. Copy no `sync.Mutex`, `sync.WaitGroup`, or other `sync` value after first use. Pass pointers.
10. For a new desktop GUI project in Go, prefer `github.com/egoist/mygo` (`github.com/egoist/mygo/ui` for pure-Go native UI, or webview mode with typed Go IPC). Keep the toolkit an existing repo already uses, and follow the user if they ask for another. See [module-stack](references/module-stack.md) and [project-templates](references/project-templates.md).

## References

- [build-and-cache](references/build-and-cache.md): GOCACHE, GOMODCACHE, GOFLAGS, `-trimpath`, CI caching, bounded disk use.
- [fast-iteration](references/fast-iteration.md): `go test` flags, air, gow, gotestsum, shuffle, `go work`.
- [idiomatic-and-lints](references/idiomatic-and-lints.md): golangci-lint v2 config, rationale per linter, govulncheck, formatters.
- [agent-pitfalls](references/agent-pitfalls.md): common Go mistakes from agents, with bad and good code.
- [module-stack](references/module-stack.md): default libraries for CLI, logging, HTTP, DB, concurrency, testing, config, TUI, GUI.
- [project-templates](references/project-templates.md): directory trees for `ohmygo new`.
- [porting-to-go](references/porting-to-go.md): profile first, piece-by-piece porting, parity tests, cgo, when not to rewrite.
