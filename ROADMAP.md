# Roadmap

ohmyGO is young. This is what works today and what is still open. **Pull requests are very welcome**: pick any item, open an issue or a draft PR to say you are on it, and see [CONTRIBUTING.md](CONTRIBUTING.md).

## Shipped

**v0.1**
- Single-binary CLI: `new`, `doctor`, `init`, `audit`, `clean`, `gate`, `install`
- `go/ast` audit with score, waivers, `--exclude`, `.gitignore` directory skipping
- Embedded agent skill for Claude Code, Codex, Gemini CLI, Cursor, OpenCode
- Blueprints: `cli`, `lib`, `service`, `workspace`

**v0.1.2**
- Pi and DeepSeek Harness through the shared `~/.agents/skills` (always installed)

**v0.2.0**
- `gui` blueprint (MyGo desktop app with a headless view test)
- `new --dry-run`, `version`, clean reinstall of the skill, Codex `agents/openai.yaml`
- Audit rules `LOCAL_REPLACE` and `DEBUG_OR_STUB` (17 in total)

**v0.3.0**
- `audit --format sarif` and a GitHub Action with code scanning upload
- `fix` (unwrapped `fmt.Errorf` becomes `%w`)
- `hooks install`: Claude Code Stop hook that blocks while the gate fails
- `mcp`: audit, gate, doctor, fix and new as MCP tools over stdio
- Prebuilt binaries with GoReleaser; before/after demo in `testdata/demo`
- CI runs the strict gate with golangci-lint and govulncheck installed

**v0.3.1**
- Homebrew: `brew install --cask boracomet/tap/ohmygo`

**Unreleased**
- Audit rule `NEW_DEPENDENCY`: flags direct modules added to `go.mod` since `HEAD` (or `--base`), with an `allowed_modules` list in `.ohmygo/project.json` (18 rules in total)

## Next (small, good first issues)

- [ ] `audit`: per-rule enable/disable and severity overrides in `.ohmygo/project.json`
- [ ] `audit`: `--changed` mode that only scans files touched in the git diff
- [ ] `gate`: run steps in parallel where they do not conflict (vet, lint, vuln)
- [ ] `gate`: install-hint output for missing tools (`go install ...` one-liners)
- [ ] `init`: detect an existing `.golangci.yml` v1 and offer a v2 migration (`golangci-lint migrate`)
- [ ] `doctor`: check `GOPROXY`, `GOSUMDB`, `GOPRIVATE` consistency
- [ ] `fix`: more safe rewrites (for example `CTX_BACKGROUND` when the enclosing `ctx` is in scope)
- [ ] `hooks`: the same Stop-hook guard for other agents that support lifecycle hooks
- [ ] Tests for `doctor`, `gate`, `init` and `clean` packages

## Later (larger work)

- [ ] **Type-aware audit** using `golang.org/x/tools/go/packages` (needs a dependency, so it would be an opt-in `--typed` mode): exact dropped-error detection, copied-lock detection, real goroutine-leak analysis
- [ ] **Cache layer**: content-addressed shared build cache across worktrees, `GOCACHEPROG` integration, size-bounded `GOCACHE` with LRU eviction
- [ ] **Multi-module / `go.work` aware** audit and gate (per-module reports)
- [ ] **Fast inner loop**: built-in watch mode (`ohmygo watch`) running vet + affected tests on save
- [ ] **Mutation testing** wrapper (`gremlins`) with a score in the gate
- [ ] **Verified porting**: a `port` command that records parity checks (golden files, differential tests) between a legacy implementation and the Go port
- [ ] More blueprints: gRPC service, TUI (`bubbletea`), WASM, library with generics, MyGo webview
- [ ] Windows and Linux CI matrix for the CLI itself, plus Windows path handling review
- [ ] Skill packaging for more agents and a plugin manifest for Claude Code marketplaces
- [ ] Localized docs (Turkish first)

## How to propose something new

Open an issue with: the problem, who hits it (human or agent), and what the CLI output or exit code should look like. Keep the zero-third-party-dependency rule unless the feature is explicitly opt-in.
