# AGENTS.md

Guidance for AI coding agents (Claude Code, Codex, Cursor) and human contributors. Read this fully before changing anything. The build order lives in `docs/PLAN.md`.

## Project

Faultline tells you which API endpoints a Postgres migration will break before you merge it.

- **SDK** (root package `faultline`): a Go library embedded in the user's service. A `net/http` middleware records the matched route. A `pgx` query tracer records each SQL query and its timing. An aggregator keeps route -> query -> tables/columns counts and latency, and flushes them to a local SQLite file.
- **CLI** (`cmd/faultline`): reads a migration `.sql` file, extracts what it changes, matches that against the stats file, and reports affected endpoints, traffic and risk.

**v1 scope:** Postgres only, Go services only, breaking changes only (drop/rename column or table, column type change, SET NOT NULL). Lock analysis, slowdown prediction and a collector service are out of scope. Do not add them unprompted.

## Commands

| Command | What it does |
|---|---|
| `make check` | fmt-check + lint + `go test -race ./...` + build. **Must pass before you report work as done.** |
| `make test` | Unit tests with `-race` |
| `make test-integration` | Tests tagged `integration` (need Docker for Postgres) |
| `make lint` | `golangci-lint run` |
| `make fmt` | `gofumpt` + `gci` |
| `make build` | Build `./cmd/faultline` into `./bin/` |
| `make tidy` | `go mod tidy` + `go mod verify` |

## Repository map

```
faultline.go, config.go, middleware.go, tracer.go   SDK public API (package faultline)
middleware/chi/                                      router adapters (separate packages)
cmd/faultline/                                       CLI entry point (cobra), thin: no business logic
internal/model/                                      shared types (Change, Edge, Impact). No logic, no deps
internal/migration/                                  migration SQL -> []model.Change
internal/sqlref/                                     app SQL -> tables/columns/fingerprint
internal/aggregate/                                  in-memory counters + latency histograms
internal/store/                                      SQLite persistence of stats
internal/analyze/                                    changes x stats -> impact
internal/report/                                     text / JSON / markdown rendering
examples/basic/                                      tiny service using the SDK
testdata/                                            sample migrations, golden files, stats fixtures
docs/                                                PLAN.md, ARCHITECTURE.md
```

Dependency direction points inward: `cmd` -> `internal/*`; `analyze` -> `store`, `migration`, `model`; the SDK root -> `aggregate`, `sqlref`, `store`, `model`; `model` imports nothing from this module. No import cycles. Nothing imports `cmd`.

## Go conventions

### Imports and naming

Go has no path aliases (no `@/` style). Every import is the full module path, e.g. `github.com/aditiakansha/faultline/internal/migration`. Keep imports readable this way:

- Package names are short, lowercase, one word, and do not stutter: `migration.Parse`, not `migration.ParseMigration`.
- Three import groups, separated by blank lines: standard library, third-party, this module. Enforced by `gci` with `standard, default, prefix(github.com/aditiakansha/faultline)`.
- Alias an import only to resolve a collision or a misleading name, and alias it the same way everywhere (enforced by the `importas` linter). Example: `pgquery "github.com/pganalyze/pg_query_go/v6"`.
- No dot imports. Blank imports only for drivers, in the package that needs them (`_ "modernc.org/sqlite"`).

### API design

- Export as little as possible. Everything not part of the SDK or CLI lives under `internal/`.
- Every exported identifier has a doc comment starting with its name. Each package has a `doc.go`.
- Constructors take functional options (`New(opts ...Option)`). Make the zero value useful where reasonable.
- Define interfaces at the consumer, keep them small, accept interfaces and return concrete types.
- No package-level mutable state, no `init()` side effects.
- Public API changes need a note in `CHANGELOG.md` and an `example_test.go` update.

### Errors, context, concurrency

- Wrap errors with `fmt.Errorf("parsing %s: %w", path, err)`. Compare with `errors.Is` / `errors.As`. Sentinel errors are exported only when callers need them.
- Library code never panics and never calls `os.Exit` or `log.Fatal`. Only `cmd/` decides exit codes.
- `context.Context` is the first parameter. Never store it in a struct.
- Every goroutine has an owner and a stop condition. Anything that starts one exposes `Close()`/`Shutdown(ctx)`, and it is idempotent. Prove it with `goleak` in tests.
- Prefer a mutex around a map over clever channel designs unless there is a pipeline. Run all tests with `-race`.

### Logging

`log/slog` only. Library code accepts a `*slog.Logger` option and defaults to a discard handler. No logging on the SDK hot path. The CLI writes results to stdout and diagnostics to stderr.

### SDK safety rules (non-negotiable)

1. The SDK must never break or noticeably slow the host service. It never panics, never blocks a request, and drops data on overflow rather than waiting.
2. Memory is bounded. Distinct (route, query) keys are capped. Overflow is counted, not stored.
3. **Privacy:** never store query arguments or SQL literals. Normalize SQL (`pg_query.Normalize`) before it leaves the hot path, and never read `Args` from the pgx tracer data. Add a test that proves literals do not reach the stats file.
4. A failed flush logs and drops the batch. It never retries in a way that grows memory.

### Testing

- Table-driven tests, `t.Parallel()` where safe, `t.Helper()` in helpers, `t.TempDir()` for files.
- Golden files under `testdata/` with an `-update` flag. Review golden diffs by hand.
- Integration tests use `testcontainers-go` with Postgres and sit behind `//go:build integration`.
- Fuzz the parsers (`migration`, `sqlref`): they must never panic on any input.
- Benchmarks for the hot path (`aggregate`, tracer). Record results in the PR when they change.
- Test behavior, not implementation. No mocks for things you can run for real (SQLite, Postgres in a container).

### Dependencies

Prefer the standard library. Each new dependency needs a one-line justification in the PR. Approved list: `pgx/v5`, `pg_query_go` (latest major), `modernc.org/sqlite`, `spf13/cobra`, `testcontainers-go`, `go.uber.org/goleak`. Anything else: ask first. Run `govulncheck ./...` before releases. `pg_query_go` uses cgo, so a C compiler is required locally and in CI. Do not introduce a second cgo dependency.

### Style and lint

`gofumpt` formatting. `golangci-lint` v2 with at least: `errcheck`, `govet`, `staticcheck`, `revive`, `gosec`, `errorlint`, `gocritic`, `unparam`, `misspell`, `importas`, `depguard`, `gci`, `gofumpt`. Fix lint findings; do not add `//nolint` without a reason in the comment.

## Agent workflow

1. Read this file, then the phase you were asked to do in `docs/PLAN.md`. Do only that phase.
2. If the phase is ambiguous or conflicts with this file, ask before guessing.
3. Work in small steps. Write the test first where practical. Commit using Conventional Commits (`feat(parser): ...`, `test: ...`, `chore: ...`), one logical change per commit.
4. Before saying you are done: `make check` passes, the phase's "Done when" list is satisfied, and its checkboxes in `docs/PLAN.md` are ticked.
5. Update docs when behavior changes. Do not leave TODOs without an issue reference or a PLAN.md entry.
6. Never commit secrets, `.env`, `*.db` files, or binaries.

## Do not

- Add features outside the current phase or outside v1 scope.
- Change the public SDK API without calling it out explicitly.
- Add dependencies outside the approved list without asking.
- Weaken a test, lint rule or safety rule to make a build pass.
