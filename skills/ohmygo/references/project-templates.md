# Project Blueprints

`ohmygo new <kind> <name>` generates one of these layouts. Module path defaults to `<name>` unless `--module` is given. Each blueprint includes `.golangci.yml`, a `Makefile` (or `justfile`), `.github/workflows/ci.yml`, `.gitignore` (with `bin/` and `tmp/`), and `.ohmygo/project.json`.

## 1. `cli`

```
<name>/
  go.mod
  cmd/<name>/main.go          # thin: signal context, call app.Run, set exit code
  internal/app/app.go         # Run(ctx, args, stdout, stderr) error
  internal/app/app_test.go    # table tests against Run
  .golangci.yml
  Makefile
  .ohmygo/project.json
```

- `main` does three things: create a context from `signal.NotifyContext`, call `app.Run`, exit with its code.
- `Run` takes writers so tests capture output without touching real stdout.
- Use cobra if there are subcommands. Otherwise stdlib `flag`.

## 2. `lib`

```
<name>/
  go.mod
  doc.go                      # package overview with a usage example
  <name>.go                   # public API
  errors.go                   # ErrX sentinels and typed error structs
  <name>_test.go              # black-box tests (package <name>_test)
  example_test.go             # runnable Example functions shown on pkg.go.dev
  internal/                   # implementation details, not exported
  .golangci.yml
  Makefile
  .ohmygo/project.json
```

- Keep the public surface small. Everything else lives under `internal/`.
- No `panic` in the public API. No `init()` side effects.
- No CLI, no logging setup, no config reading inside a library.

## 3. `service`

```
<name>/
  go.mod
  cmd/<name>/main.go          # config, wiring, signal.NotifyContext, graceful Shutdown
  internal/config/config.go   # env-based config with validation
  internal/httpapi/           # routes, handlers, middleware
  internal/store/             # sqlc-generated code and hand-written helpers
  sql/schema.sql
  sql/queries/*.sql
  sqlc.yaml
  Dockerfile                  # multi-stage, CGO_ENABLED=0, -trimpath
  .golangci.yml
  Makefile
  .ohmygo/project.json
```

- `main` owns process lifetime: start server, wait on `ctx.Done()`, call `server.Shutdown` with a timeout.
- Handlers take `r.Context()`. Nothing in `internal/` calls `context.Background()`.
- Structured logs with `log/slog` (JSON handler). Health endpoints at `/healthz` and `/readyz`.
- Use `ServeMux` by default. Add chi only if the router needs groups.

## 4. `workspace`

```
<name>/
  go.work                     # lists every module below
  apps/
    api/
      go.mod
      cmd/api/main.go
      internal/...
  libs/
    core/
      go.mod
      core.go
      core_test.go
  .golangci.yml               # shared, run per module
  Makefile                    # loops over modules for build, test, lint
  .ohmygo/project.json
```

- `go.work` is committed. Each module has its own `go.mod`, so each can be released alone.
- `Makefile` targets run per module: `for m in apps/* libs/*; do (cd $$m && go test -race ./...); done`.
- Shared lint config sits at the root. Each module's CI job uses it through `golangci-lint run --config ../../.golangci.yml` or an equivalent.
- Check that releases build with `GOWORK=off` in CI.

## 5. Desktop GUI (`github.com/egoist/mygo`)

For new GUI projects, prefer `github.com/egoist/mygo` (pure Go, no cgo; supports GPU-rendered native UI via `github.com/egoist/mygo/ui` and native webview frontends with typed Go IPC).

Scaffold with the MyGo CLI, then attach ohmygo lint/CI config. MyGo is pre-1.0, so pin the version you tested (v0.11.1 at the time of writing):

```bash
# Pure-Go native UI
go run github.com/egoist/mygo/cmd/mygo@v0.11.1 init -template native <name>
# Or web frontend (Vite/TS + native webview)
bunx mygo-cli init <name>

cd <name> && ohmygo init --apply
```

Minimal native UI entry point (`main.go`):

- Initialize windows inside `mygo.App.WhenReady(...)` with `mygo.NewWindow(mygo.WindowOptions{..., Content: ui.View(app.view)})`.
- Run the event loop with `mygo.App.Run()` and handle returned errors explicitly.
- Keep business logic in `internal/` packages decoupled from `ui.Context` so it stays unit-testable without a display server.

## After Generation

Run in this order:

```bash
ohmygo doctor --cwd <name>
ohmygo gate --cwd <name>
```

If `gate` reports blocking findings, fix them before writing feature code.
