# Battle-Tested Go Module Stack

Prefer the standard library. Add a module only when it removes real code you would otherwise maintain. Pick one option per row and stay with it across the repo.

| Domain | Default | Alternatives | Notes |
|---|---|---|---|
| **CLI with subcommands** | `github.com/spf13/cobra` | `github.com/urfave/cli/v3` | Cobra has the widest adoption and shell completion. urfave/cli is lighter. |
| **Tiny CLI** | stdlib `flag` | none | Use it for one command with a few flags. |
| **Logging** | stdlib `log/slog` | none | Go 1.21+. JSON handler for services, text handler for CLIs. Skip zap and zerolog unless benchmarks demand it. |
| **HTTP server and router** | stdlib `net/http` `ServeMux` | `github.com/go-chi/chi/v5` | Go 1.22+ `ServeMux` supports methods and wildcards (`GET /items/{id}`). Use chi when you need middleware groups or sub-routers. |
| **Database driver** | `github.com/jackc/pgx/v5` | `database/sql` with the pgx stdlib adapter | pgx is the Postgres default. Keep `database/sql` interfaces at package boundaries if tests need them. |
| **Typed queries** | `sqlc` (generated code) | hand-written `pgx` calls | sqlc turns SQL files into typed Go. Agents write SQL reliably and the generated code is checked. |
| **ORM** | none | `gorm.io/gorm` | Avoid ORMs by default. They hide the queries an agent needs to read and tune. |
| **Concurrency groups** | `golang.org/x/sync/errgroup` | stdlib `sync.WaitGroup` | `SetLimit` bounds concurrency. Use it for any fan-out. |
| **Dedup of in-flight calls** | `golang.org/x/sync/singleflight` | none | Collapses concurrent identical lookups, such as cache misses. |
| **Testing** | stdlib `testing` with table tests | `github.com/stretchr/testify` (`require`, `assert`) | Testify is fine. Pick one assertion style per repo. |
| **Struct diffs in tests** | `github.com/google/go-cmp/cmp` | none | `cmp.Diff` gives readable diffs. Use it instead of `reflect.DeepEqual` for messages. |
| **Config** | stdlib `flag` + env, or `github.com/caarlos0/env/v11` | `github.com/knadh/koanf/v2`, `github.com/kelseyhightower/envconfig` | Viper pulls in many dependencies and global state. Avoid it unless you must read many file formats. |
| **File watching** | `github.com/fsnotify/fsnotify` | none | Low-level. Debounce events, because one save can emit several. |
| **TUI** | `github.com/charmbracelet/bubbletea` with `lipgloss` and `bubbles` | `github.com/rivo/tview` | Bubble Tea follows the Elm model. Check the module path for the major version in use. |
| **Desktop GUI** | `github.com/egoist/mygo` | `fyne.io/fyne/v2`, `gioui.org`, `github.com/wailsapp/wails/v2` | Pure Go (no cgo), macOS/Windows/Linux. Native UI through `mygo/ui` or a webview frontend with typed Go IPC. Needs Go 1.27.3+. Still in beta: pin a version (`ohmygo new gui` pins v1.0.0-beta.4) and expect API changes. |
| **Snapshot tests** | `github.com/google/go-cmp/cmp` with `testdata/*.golden` | `github.com/gkampitakis/go-snaps` | See the golden-file pattern in [porting-to-go](porting-to-go.md). |
| **Property tests** | stdlib `testing` fuzzing (`FuzzX`) | `pgregory.net/rapid` | Fuzzing is built in. Use rapid for stateful property tests. |

## Rules

- Add a dependency only with a reason in the commit message. Run `govulncheck` after adding it.
- Do not wrap the standard library in an abstraction layer with no second implementation.
- Interfaces belong to the consumer. Do not create a mock generator setup unless a package has several real implementations.
- Pin versions through `go.mod`. Do not use `@latest` in build scripts.
