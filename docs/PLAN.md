# Faultline implementation plan

Ten phases, each small enough for one Claude Code session and one pull request. Always follow `AGENTS.md`. Tick the boxes as you go.

**Prompt to give Claude Code for any phase:**

> Read `AGENTS.md` and `docs/PLAN.md`. Implement **Phase N** only. Follow the conventions in `AGENTS.md`, write tests as described, run `make check`, tick the phase's checkboxes, and commit with Conventional Commits. Stop when the "Done when" list is satisfied and summarize what you built and any decisions you made.

| # | Phase | Outcome |
|---|---|---|
| 1 | Repo bootstrap and tooling | Empty but green project, CI, lint, conventions |
| 2 | Domain model and migration parser | `faultline parse` lists what a migration changes |
| 3 | Query reference extraction | App SQL -> fingerprint, tables, columns |
| 4 | Stats store | SQLite persistence for the endpoint-query map |
| 5 | Aggregator | Bounded, race-safe counters and latency histograms |
| 6 | SDK: middleware and pgx tracer | A real service produces a stats file |
| 7 | Analyzer and `faultline check` | End-to-end impact report |
| 8 | Reporting and CI integration | JSON/markdown output, exit codes, GitHub Action |
| 9 | Hardening and adapters | chi/gin, batch tracing, multi-instance merge, privacy audit |
| 10 | Release | v0.1.0 binaries, docs, limitations, v2 RFC |

---

## Phase 1: Repo bootstrap and tooling

**Goal:** a project that builds, lints, tests and runs CI before any real code exists.

**Build**
- [x] `go mod init github.com/aditiakansha/faultline`, `go 1.23` minimum (needed for `http.Request.Pattern`)
- [x] Folder skeleton from `AGENTS.md`, each package with a `doc.go`
- [x] `cmd/faultline/main.go` with cobra: `faultline --version` and a stub `check` command that prints "not implemented" and exits 2
- [x] `Makefile` with the targets in `AGENTS.md`
- [x] `.golangci.yml` (v2 format) with the linters listed in `AGENTS.md`, `gci` prefix configured
- [x] `.editorconfig`, `.gitignore` (binaries, `dist/`, `bin/`, `*.db`, `*.db-wal`, `*.db-shm`, `coverage.out`, `.env`, `.idea/`, `.vscode/`, `.DS_Store`), `.env.example`
- [x] `docker-compose.yml` with Postgres for manual testing
- [x] `.github/workflows/ci.yml`: matrix of Go 1.23 and latest stable; steps: checkout, setup-go, install gcc, `make check`, `govulncheck`
- [x] `.github/dependabot.yml`, `.github/pull_request_template.md` (checklist mirrors "Done when")
- [x] `LICENSE` (Apache-2.0 or MIT, as decided by the owner), `README.md` (title, one-line description, status: pre-alpha), `CLAUDE.md` containing only `@AGENTS.md`
- [x] One trivial test so `go test` has something to run

**Tests:** the placeholder test, plus a test that the CLI `--version` flag works.

**Done when:** `make check` passes locally, CI is green on the first push, `go run ./cmd/faultline --version` prints a version.

**Initial commit:** `chore: bootstrap repository`

---

## Phase 2: Domain model and migration parser

**Goal:** turn migration SQL into a list of schema changes we care about.

**Build**
- [ ] `internal/model`: `Change{Kind, Schema, Table, Column, NewName, NewType}` and `ChangeKind` (`DropColumn`, `RenameColumn`, `DropTable`, `RenameTable`, `AlterColumnType`, `SetNotNull`)
- [ ] `internal/migration.Parse(sql string) ([]model.Change, error)` using `pg_query_go`
- [ ] Handle multiple statements, schema-qualified names, `IF EXISTS`, several actions in one `ALTER TABLE`
- [ ] Ignore non-breaking statements without error; return a typed error for unparseable SQL
- [ ] CLI debug command: `faultline parse <file> [--format json]`
- [ ] `testdata/migrations/` with at least 15 files covering safe and breaking cases

**Tests:** table-driven + golden files for output; fuzz test that `Parse` never panics.

**Done when:** every supported change kind has a test, `faultline parse` works on all fixtures, fuzz runs 30s clean.

---

## Phase 3: Query reference extraction

**Goal:** from an application query, find which tables and columns it depends on.

**Build**
- [ ] `internal/sqlref.Extract(sql string) (Ref, error)` where `Ref{Fingerprint, Normalized string; Tables []TableRef; Columns []ColumnRef; SelectStar bool}`
- [ ] Resolve table aliases, joins, subqueries, CTEs, `INSERT` column lists, `UPDATE SET`, `RETURNING`
- [ ] `SELECT *` and `table.*` mark the query as depending on every column of that table
- [ ] Unqualified columns in a single-table query resolve to that table; ambiguous ones are recorded as "unresolved" rather than guessed
- [ ] Document known limitations in `internal/sqlref/doc.go`

**Tests:** large table-driven suite of real-world-style queries; fuzz for no panics; benchmark `Extract` (it runs off the hot path, but record the numbers).

**Done when:** at least 40 query shapes covered, limitations documented, benchmark recorded in the PR.

---

## Phase 4: Stats store

**Goal:** persist and reload the endpoint-query map.

**Build**
- [ ] `model.Edge{Service, Route, Fingerprint, Normalized, Tables, Columns, SelectStar, Calls, Errors, Hist}`
- [ ] `internal/store` on `modernc.org/sqlite`: WAL mode, `Open(path)`, `UpsertBatch(ctx, []Edge)`, `LoadAll(ctx)`, `Close()`
- [ ] Schema versioning with `PRAGMA user_version`; embedded SQL migrations via `embed`; refuse to open a newer schema than supported
- [ ] Upserts add counts and merge histograms (so two flushes or two instances combine correctly)

**Tests:** temp-dir databases, concurrent writers, schema-version mismatch, round-trip equality.

**Done when:** round-trip and merge tests pass, concurrent upsert test passes under `-race`.

---

## Phase 5: Aggregator

**Goal:** a fast, bounded, concurrency-safe in-memory collector.

**Build**
- [ ] `internal/aggregate`: `Record(route, rawSQL string, d time.Duration, err error)` on a cheap hot path (hash the raw SQL, no parsing there)
- [ ] Fixed log-scale latency histogram (for example 1ms to 30s) so percentiles are approximate but mergeable
- [ ] Cardinality cap with an overflow counter; configurable
- [ ] Flush loop: every N seconds, drain, run `sqlref.Extract` once per new fingerprint (cached), write through a `Sink` interface (implemented by `store`)
- [ ] `Close()` flushes once and stops the goroutine; idempotent

**Tests:** concurrent `Record` under `-race`, `goleak`, overflow behavior, flush failure drops the batch, benchmarks for `Record`.

**Done when:** no goroutine leaks, benchmark shows `Record` is allocation-light and fast enough to ignore (record the number and set a regression budget in the PR).

---

## Phase 6: SDK middleware and pgx tracer

**Goal:** a real Go service produces a stats file with no handler changes.

**Build**
- [ ] `faultline.New(opts ...Option) (*Tracker, error)`; options: service name, store path, flush interval, logger, cardinality cap
- [ ] `Tracker.Middleware(http.Handler) http.Handler`: puts a lazy route resolver in the context (reads `r.Pattern` after the mux has routed)
- [ ] `Tracker.QueryTracer()` implementing `pgx.QueryTracer`; route comes from the context, or `background` if none
- [ ] `Tracker.Background(ctx, name) context.Context` to label cron and worker queries
- [ ] `Tracker.Close()`
- [ ] Never read `Args`; normalize before storing (see safety rules in `AGENTS.md`)
- [ ] `examples/basic`: small service with 2-3 routes and a Postgres schema

**Tests:** unit test for the lazy route resolver; integration test (`integration` tag): start Postgres via testcontainers, run the example, send requests, close, then assert the stats file contains the right route -> query -> table/column edges; privacy test proving literals never reach the file.

**Done when:** the integration test passes, the example runs with `docker compose up` + `go run`, and the SDK adds no panics under a failing store.

---

## Phase 7: Analyzer and `faultline check`

**Goal:** the headline feature, end to end.

**Build**
- [ ] `internal/analyze.Run(changes, edges) []model.Impact` where `Impact{Change, Route, Calls, P95, Severity, Reason}`
- [ ] Matching rules: drop/rename column hits queries referencing that column or `SELECT *` on that table; drop/rename table hits any query on the table; type change and SET NOT NULL are lower severity and say why
- [ ] Severity from change kind and traffic share (documented scoring in `docs/ARCHITECTURE.md`)
- [ ] `faultline check <migration.sql> --stats <file> [--format text|json] [--fail-on low|medium|high]`
- [ ] Exit codes: `0` nothing at/above threshold, `1` impact found, `2` usage or input error
- [ ] Warn if the stats are older than a threshold or cover a very short window

**Tests:** unit tests for matching and severity; end-to-end test using a stats fixture produced by the Phase 6 example, run against several migrations with golden output.

**Done when:** `faultline check` gives correct, explainable output for all fixture migrations and exit codes behave as specified.

---

## Phase 8: Reporting and CI integration

**Goal:** make it usable in a pull request.

**Build**
- [ ] `internal/report`: text (human), JSON (stable schema, versioned), markdown (PR comment)
- [ ] Optional `.faultline.yaml`: ignored routes, severity threshold, stats path
- [ ] Example GitHub Actions workflow in `docs/`, plus a reusable composite action
- [ ] `docs/ci.md`: how to get a stats file into CI (artifact, committed snapshot, or fetched from staging)

**Tests:** golden tests per format; JSON schema stability test; config loading tests including invalid config.

**Done when:** the example workflow runs on a sample PR in a test repo and posts a readable comment.

---

## Phase 9: Hardening and adapters

**Goal:** make it safe and broad enough to trust.

**Build**
- [ ] `middleware/chi` (and `gin`) adapters resolving the route pattern
- [ ] pgx `BatchTracer` and `CopyFromTracer` support
- [ ] Optional `SampleRate` option
- [ ] `faultline merge a.db b.db -o merged.db` for multi-instance stats
- [ ] Privacy audit: tests over every code path that writes to the store
- [ ] Fuzz all parsers for longer runs; `goleak` across the SDK; overhead benchmark of an instrumented vs plain HTTP+pgx request
- [ ] `govulncheck` clean; review `gosec` findings

**Done when:** adapters have integration tests, overhead is measured and documented in the README, and the privacy audit tests are part of `make check`.

---

## Phase 10: Release

**Goal:** a public, installable v0.1.0.

**Build**
- [ ] `goreleaser` config. Note: `pg_query_go` uses cgo, so build per-OS on native runners (matrix) instead of cross-compiling, or document `go install` as the primary path. Decide and record it in `docs/ARCHITECTURE.md`.
- [ ] README: problem, 10-line quickstart, sample output, how it works, limitations (Postgres only, Go only, breaking changes only, needs traffic to know about an endpoint)
- [ ] `CHANGELOG.md`, `SECURITY.md`, `CONTRIBUTING.md`, issue templates
- [ ] Verify `go install github.com/aditiakansha/faultline/cmd/faultline@latest` works from a clean machine
- [ ] Tag `v0.1.0`; publish release notes
- [ ] `docs/rfcs/0001-collector-and-lock-analysis.md`: a short design for v2 (collector service, lock and rewrite analysis)

**Done when:** a stranger can install the CLI, run the example and get a correct report using only the README.
