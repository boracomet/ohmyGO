<p align="center">
  <img src="docs/logo-256.png" alt="ohmyGO gopher" width="128" height="128">
</p>

<h1 align="center">ohmyGO</h1>

<p align="center">
  <strong>The Go AI-agent skill &amp; deterministic CLI toolkit for starting, linting, testing, caching, and porting Go projects.</strong><br>
  Stop coding agents from ignoring errors, panicking in libraries, leaking goroutines, bloating <code>GOCACHE</code>, or claiming "tests pass" without running the gates.<br>
  <a href="#see-it-work"><strong>See It Work</strong></a> ·
  <a href="#install"><strong>Install</strong></a> ·
  <a href="#integrations"><strong>Integrations</strong></a> ·
  <a href="#tool-matrix"><strong>Tool Matrix</strong></a> ·
  <a href="#standalone-cli-tools-zero-ai-required"><strong>CLI Tools</strong></a> ·
  <a href="#hard-invariants"><strong>Invariants</strong></a> ·
  <a href="#repository-layout"><strong>Layout</strong></a>
</p>

<p align="center">
  <img src="https://img.shields.io/badge/deps-0-00ADD8" alt="Zero third-party dependencies">
  <img src="https://img.shields.io/badge/layers-5-5DC9E2" alt="5 tooling layers">
  <img src="https://img.shields.io/badge/cli%20commands-11-00ADD8" alt="11 CLI commands">
  <img src="https://img.shields.io/badge/references-7-5DC9E2" alt="7 reference guides">
  <img src="https://img.shields.io/badge/agents-8%20supported-00ADD8" alt="8 coding agents">
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-5DC9E2" alt="MIT license"></a>
</p>

---

## Why `ohmyGO`?

AI coding agents can write Go that compiles, and still ship dropped errors, `context.Background()` inside request paths, goroutines that can never stop, and unbounded caches. `ohmyGO` gives agents a deterministic **audit → scaffold → build → gate** loop, shipped as **one static Go binary with no third-party dependencies**:

| Failure Mode (Without `ohmyGO`) | Guardrail (With `ohmyGO`) |
|---|---|
| `_ = f()` / `v, _ := f()` silently drops errors | `audit` flags `BLANK_ERROR_DROP`; `.golangci.yml` enables `errcheck`, `errorlint`, `nilerr` |
| `panic` in library code, `init()` side effects, `fmt.Print*` in libs | `audit` flags `PROD_PANIC`, `INIT_SIDE_EFFECT`, `PRINT_IN_LIB` (Go AST, not regex) |
| `context.Background()` inside a function that already has a `ctx` | `audit` flags `CTX_BACKGROUND` / `CTX_NOT_FIRST`; `contextcheck` + `noctx` in lint config |
| `defer` in loops, copied `sync.Mutex`, `time.After` in loops, immortal goroutines | `DEFER_IN_LOOP`, `MUTEX_COPY`, `TIME_AFTER_IN_LOOP`, `GOROUTINE_NO_STOP` |
| `fmt.Errorf("...: %v", err)` breaks `errors.Is/As` | `ERRORF_NO_WRAP` |
| `GOCACHE` / `GOMODCACHE` swell to tens of GB on autonomous agent machines | `clean` measures and compacts; `doctor` reports sizes and `GOFLAGS` conflicts |
| Agent claims "tests pass" while skipping lint, race detector, or `govulncheck` | `gate` runs every gate and marks missing tools as `degraded`, never `pass` |
| Rewriting a whole app in Go on a hunch | Routes to profile-first, piece-by-piece porting with parity tests |

---

## See It Work

[`testdata/demo/before`](testdata/demo/before/users/users.go) is a small user store shaped like a typical first draft from a coding agent. It compiles and **`go vet` passes**. [`testdata/demo/after`](testdata/demo/after/users/users.go) has the same features after one pass through `audit`, `fix` and `gate`.

```console
$ ohmygo audit --cwd testdata/demo/before
users/users.go:33: [error/PROD_PANIC] panic in library code; return an error instead
users/users.go:40: [warn/CTX_BACKGROUND] context.Background() inside a function that already receives a ctx
users/users.go:44: [warn/ERRORF_NO_WRAP] fmt.Errorf formats err without %w; wrap it so errors.Is/As keep working
users/users.go:48: [warn/DEBUG_OR_STUB] builtin println writes to stderr unbuffered; leftover debug output? use log/slog or fmt
users/users.go:57: [error/DEFER_IN_LOOP] defer inside a loop runs at function exit; wrap the body in a func or close explicitly
users/users.go:60: [warn/ERRORF_NO_WRAP] fmt.Errorf formats err without %w; wrap it so errors.Is/As keep working
users/users.go:75: [warn/TIME_AFTER_IN_LOOP] time.After in a loop; reuse a time.Timer or use context deadlines
users/users.go:83: [warn/BLANK_ERROR_DROP] result of strconv.Atoi() discarded into _; handle or explicitly document the error
users/users.go:95: [warn/DEBUG_OR_STUB] panic marks unfinished code; implement it or return an error
score 70/100 | 1 files | 2 errors | 7 warnings | 0 waived
```

| | `go vet` | `ohmygo audit` | `golangci-lint` (ohmygo config) | `ohmygo gate` |
|---|---|---|---|---|
| **before** | passes | **70/100**, 2 errors, 7 warnings | 9 issues (errcheck, errorlint, staticcheck, revive) | **fails** |
| **after** | passes | **100/100** | 0 issues | passes |

`ohmygo fix --apply` rewrites the two `%v` wraps on its own; the rest needs judgment, which is the agent's job, with the gate holding it to account. A test ([`demo_test.go`](cmd/ohmygo/demo_test.go)) keeps these numbers honest.

---

## Tool Matrix

`ohmyGO` organizes the Go agent ecosystem into **5 non-conflicting layers**:

| Layer | Tools | Role | Reference |
|---|---|---|---|
| **1. Build Cache & Disk Hygiene** | `go clean` · `GOCACHE` / `GOMODCACHE` · `-trimpath` · `actions/setup-go` cache | Bounded caches, reproducible builds, CI caching | [`build-and-cache.md`](skills/ohmygo/references/build-and-cache.md) |
| **2. Fast Inner Loop & Testing** | `air` · `gow` · `gotestsum` · `go test -race -shuffle=on` · `gremlins` · `go work` | Hot reload, readable test output, race and order-dependence detection, mutation feedback | [`fast-iteration.md`](skills/ohmygo/references/fast-iteration.md) |
| **3. Idiomatic Go, Pitfalls & Lints** | `golangci-lint` v2 · `govulncheck` · `staticcheck` · `gofmt` / `goimports` · `go vet` | Strict lint config, vulnerability gate, agent pitfall catalogue | [`idiomatic-and-lints.md`](skills/ohmygo/references/idiomatic-and-lints.md) · [`agent-pitfalls.md`](skills/ohmygo/references/agent-pitfalls.md) |
| **4. Porting to Go** | `pprof` · golden files · parity tests | Profile first, port hot paths or services piece by piece with recorded parity checks | [`porting-to-go.md`](skills/ohmygo/references/porting-to-go.md) |
| **5. Module Stack & Blueprints** | `net/http` · `log/slog` · `cobra` · `chi` · `pgx` / `sqlc` · `errgroup` · `bubbletea` | Battle-tested defaults and 5 starter blueprints (incl. a MyGo desktop GUI) | [`module-stack.md`](skills/ohmygo/references/module-stack.md) · [`project-templates.md`](skills/ohmygo/references/project-templates.md) |

---

## Install

Requires Go 1.22+.

```bash
go install github.com/boracomet/ohmyGO/cmd/ohmygo@latest
ohmygo install
```

`ohmygo install` detects installed coding agents and copies the embedded skill into each one, plus the shared `~/.agents/skills`:

| Agent | Global Install Path |
|---|---|
| **Claude Code** | `~/.claude/skills/ohmygo` |
| **Codex CLI** | `~/.codex/skills/ohmygo` |
| **Google Antigravity / Gemini CLI** | `~/.gemini/skills/ohmygo` |
| **Cursor** | `~/.cursor/skills/ohmygo` |
| **OpenCode** | `~/.config/opencode/skills/ohmygo` |
| **Shared `.agents`** | `~/.agents/skills/ohmygo` |
| **Pi** | `~/.agents/skills/ohmygo` (shared, use `--target agents`) |
| **DeepSeek Harness (`dsh`)** | `~/.agents/skills/ohmygo` (shared, use `--target agents`) |

```bash
ohmygo install --target claude       # install for a specific agent
ohmygo install --project /path/repo  # install into <repo>/.agents/skills/ohmygo
ohmygo install --all                 # install to all agent directories
ohmygo install --target agents       # Pi, DeepSeek Harness and other agents that read ~/.agents/skills
```

No Go toolchain? Install with Homebrew (macOS, Linux):

```bash
brew install --cask boracomet/tap/ohmygo
ohmygo install
```

Or take a prebuilt binary for macOS, Linux or Windows (amd64 and arm64) from any [GitHub release](https://github.com/boracomet/ohmyGO/releases) since v0.3.0; each comes with checksums.

Pi and DeepSeek Harness have no folder of their own here: they read the shared `~/.agents/skills`, which plain `ohmygo install` always fills, even when `~/.agents` does not exist yet. Both also read `<repo>/.agents/skills`, so `--project` works for them too (Pi loads project skills only after you trust the project).

---

## Integrations

### GitHub Action: audit findings in code scanning

```yaml
# .github/workflows/ohmygo.yml
on: [push, pull_request]
permissions:
  contents: read
  security-events: write   # for the SARIF upload
jobs:
  ohmygo:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - uses: actions/setup-go@v5
        with:
          go-version-file: go.mod
      - uses: boracomet/ohmyGO@v0.3.0
        with:
          command: audit        # or: gate
          # strict: "true"
          # working-directory: services/api
```

Findings show up as code scanning alerts and inline PR annotations; the job summary carries the score. Set `sarif: "false"` on forks or private repos without code scanning.

### MCP server: audit and gate as agent tools

```bash
claude mcp add ohmygo -- ohmygo mcp
```

`ohmygo mcp` speaks the Model Context Protocol over stdio and exposes `audit`, `gate`, `doctor`, `fix`, `new` and `list_rules`, so any MCP client (Claude Code, Cursor, Codex, ...) can call them directly and get structured JSON back.

### Claude Code hook: no "done" until the gate passes

```bash
ohmygo hooks install --apply            # this project: .claude/settings.json
ohmygo hooks install --global --apply   # every project: ~/.claude/settings.json
```

Adds a `Stop` hook that runs `ohmygo hooks stop`. When the agent tries to finish in a Go module and the gate fails, the stop is blocked and the agent gets the failing steps to fix. It blocks once per turn (it honors `stop_hook_active`) and does nothing outside Go modules. Existing settings are kept.

---

## Standalone CLI Tools (Zero AI Required)

Every command supports `--json` and `--cwd DIR`, and returns exit `0` (clean) or `2` (blocking issue / failure).

### 1. `new` — Bootstrap a Lint-Clean Go Project

```bash
ohmygo new cli my-app --json
ohmygo new service my-api --module github.com/me/my-api
ohmygo new gui my-desktop-app            # MyGo native UI, then: go mod tidy && go tool mygo dev
ohmygo new lib my-lib --dry-run          # list the files, write nothing
```

Scaffolds `cli`, `lib`, `service` (stdlib `net/http`, `slog`, graceful shutdown), `workspace` (`go.work` with `app` + `lib`), or `gui` (a [MyGo](https://github.com/egoist/mygo) desktop app with a headless view test; needs Go 1.27.3+ and `go mod tidy` once), each with tests, `.golangci.yml`, `justfile`, `.gitignore`, a GitHub Actions workflow, and `.ohmygo/project.json`. Every blueprint passes its own `ohmygo gate`.

### 2. `doctor` — Audit Toolchain & Conflicts

```bash
ohmygo doctor --json --cwd /path/to/go-project
```

Checks `go`, `gofmt`, `golangci-lint`, `govulncheck`, `goimports`, `gotestsum`, `air`, `gow`, `gremlins`, `staticcheck`, `just`, plus `GOFLAGS` conflicts (`-mod=vendor` without `vendor/`, `-race` with `CGO_ENABLED=0`), a too-old local toolchain versus `go.mod`, cache sizes, and missing project config.

### 3. `init` — Add Lints, `justfile`, CI & Project Memory

```bash
ohmygo init --cwd /path/to/go-project              # dry run (default)
ohmygo init --cwd /path/to/go-project --apply --ci github
```

Idempotently adds [`.golangci.yml`](skills/ohmygo/assets/golangci.yml), [`justfile`](skills/ohmygo/assets/justfile), [`.gitignore`](skills/ohmygo/assets/gitignore), optional [`ci.yml`](skills/ohmygo/assets/ci.yml), and `.ohmygo/project.json`. Existing files are skipped unless `--force`.

### 4. `audit` — Zero-Compile, AST-Based Rule Scan

```bash
ohmygo audit --cwd /path/to/go-project --json
ohmygo audit --exclude other/,generated/   # skip path prefixes (.gitignore dirs are skipped automatically)
ohmygo audit --list-rules
ohmygo audit --format sarif > ohmygo.sarif   # SARIF 2.1.0 for GitHub code scanning
ohmygo audit --base origin/main              # NEW_DEPENDENCY baseline for CI (default HEAD)
```

Parses every `.go` file with `go/ast` in milliseconds and applies 18 rules (`PROD_PANIC`, `MUTEX_COPY`, `DEFER_IN_LOOP`, `BLANK_ERROR_DROP`, `CTX_BACKGROUND`, `CTX_NOT_FIRST`, `ERRORF_NO_WRAP`, `INIT_SIDE_EFFECT`, `ANY_DENSITY`, `TIME_AFTER_IN_LOOP`, `GOROUTINE_NO_STOP`, `PRINT_IN_LIB`, `NOLINT_NO_REASON`, `LOOPVAR_CAPTURE`, `REPLACE_DIRECTIVE`, `LOCAL_REPLACE`, `DEBUG_OR_STUB`, `NEW_DEPENDENCY`) and returns a `0–100` score. `_test.go`, generated files, `vendor/` and `testdata/` are exempt; a discard with an explanatory comment is accepted; waivers live in `.ohmygo/project.json`. `--strict` makes warnings blocking.

`NEW_DEPENDENCY` compares the direct `require` lines of `go.mod` with `go.mod` at `HEAD` (or `--base`), so a third-party module a coding agent pulls in with `go get` is reported before the Stop hook lets it finish. Modules that were already required, even as `// indirect`, are not flagged. Approve a module, or a whole prefix ending in `/`, in `.ohmygo/project.json`: `"allowed_modules": ["github.com/jackc/pgx/v5", "golang.org/x/"]`. Without a git baseline the rule stays silent.

### 5. `fix` — Apply Safe Fixes

```bash
ohmygo fix --cwd /path/to/go-project          # list the changes
ohmygo fix --cwd /path/to/go-project --apply  # write them
```

Rewrites `fmt.Errorf("...: %v", err)` to `%w` when exactly one error-named argument is printed with a plain `%v`/`%s` and nothing is wrapped yet. Each change touches one string literal and keeps the message text the same.

### 6. `clean` — Measure & Compact Go Caches

```bash
ohmygo clean --apply --min-mb 2048 --json
```

Measures `GOCACHE` and `GOMODCACHE`, and with `--apply` runs `go clean -cache -testcache` (add `--modcache` to also drop the module cache).

### 7. `gate` — Run the Verification Gate

```bash
ohmygo gate --cwd /path/to/go-project --json
```

Runs `audit`, `gofmt -l`, `go vet`, `golangci-lint run`, `go test -race -shuffle=on` (race only when cgo is available), `govulncheck`, and `go mod tidy -diff` with per-step `--timeout` protection, reporting `pass`, `fail`, or `degraded` per gate. `--strict` also fails on `degraded`.

### 8. `install` — Install the Agent Skill

```bash
ohmygo install --all
```

Copies the embedded `skills/ohmygo/` into every supported agent's skills directory. A reinstall replaces the old copy, so files dropped in a newer release do not linger. Codex also reads [`agents/openai.yaml`](skills/ohmygo/agents/openai.yaml) for the skill's display name and default prompt.

### 9. `version`

```bash
ohmygo version          # or: ohmygo --version, ohmygo version --json
```

---

## Hard Invariants

1. **No ignored errors:** every fallible call is handled, wrapped with `%w`, or discarded with a documented reason.
2. **No production panics:** `panic` only in `main`, `Must*` helpers, and tests.
3. **Context discipline:** `ctx` is the first parameter and is propagated; never `context.Background()` where a `ctx` already exists.
4. **Every goroutine has a stop path** (`ctx.Done()`, closed channel, or return).
5. **Explicit suppressions:** every `//nolint` carries a reason.
6. **Honest verification:** missing tools are reported as `degraded`, never silently treated as passing.

---

## Repository Layout

```text
cmd/ohmygo/            CLI entry point and command dispatcher
internal/audit/        go/ast rule engine, score, waivers, SARIF
internal/fix/          safe automatic fixes
internal/gate/         verification gate runner
internal/hooks/        Claude Code Stop hook (install and runtime)
internal/mcp/          MCP server over stdio
internal/doctor/       toolchain, cache and conflict checks
internal/initcmd/      idempotent project retrofit
internal/scaffold/     cli, lib, service, workspace, gui blueprints
internal/clean/        cache measurement and compaction
internal/install/      agent skill installer
skills/ohmygo/         SKILL.md, references/, assets/ (embedded into the binary)
docs/                  logo and assets
testdata/demo/         before/after example used in "See It Work"
action.yml             GitHub Action
.goreleaser.yaml       release binaries
```

---

## Roadmap & Contributing

What is done, what is next, and what is open for the community lives in [ROADMAP.md](ROADMAP.md). **Pull requests are welcome**: see [CONTRIBUTING.md](CONTRIBUTING.md).

## Development

```bash
go test ./...
go run ./cmd/ohmygo gate
```

## Credits

ohmyGO is the Go counterpart of [**ohmyrust**](https://github.com/agnogad/ohmyrust) by [agnogad](https://github.com/agnogad). The idea (an agent skill plus a zero-dependency CLI around an audit → scaffold → build → gate loop), the repository structure and the README/docs layout come from that project. Thanks for the original work!

## License

[MIT](LICENSE)
