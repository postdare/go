# AGENTS.md

Compact guidance for OpenCode sessions working in this repo.

## Layout

- Root Go module `github.com/hellodeveye/postdare-go` (go 1.22). The single binary entrypoint is `main.go` at the repository root and exposes `serve`, `mcp`, and `version` subcommands. App code lives under `internal/`.
- **Layering**: `internal/app/<domain>/` holds one application layer per domain (board, task, report, project, user, settings, dashboard, webhook, attachment). `internal/handler` is the transport only. `internal/wire` is the composition root — the one place that builds the application layers and wires the ones that borrow from one another (the deploy task layer and the report layer borrow from each other, so they must be built where both are visible). `internal/service` no longer exists.
- `web/` — Vite + React + TS SPA on :5173. It is not a separate Go workspace.
- `docs/` (REST API, webhooks, MCP, deployment), `examples/` (systemd units + deploy/rollback scripts), `PRODUCT.md` / `DESIGN.md` (product + visual intent: dark-first, restrained UI).
- `scripts/` — repository generation scripts and the tests that guard what they generate. `scripts/gen-error-codes.py` writes the error code table in `skills/postdare-go-api/references/endpoints.md` from `internal/apierr`; `scripts/error_codes_test.go` fails if that table drifts from the code. Python is not a build dependency — `go build` / `go vet` / `go test` do not need it (the generator check skips when `python3` is absent).

## Backend

Run Go commands from the repository root. `config.yaml` is optional and resolves from the current directory first, then from the binary directory.

```bash
go run . serve    # defaults to SQLite
go run . mcp      # needs POSTDARE_GO_BASE_URL + POSTDARE_GO_API_TOKEN env
go test ./...                # uses sqlite; NO MySQL required
go vet ./...                 # only static check configured
make test                    # go vet ./... && go test ./...
make test-race               # go test -race -count=1 ./...
```

- Config path override: `POSTDARE_GO_CONFIG=/path/to/config.yaml`.
- `go test ./...` is safe to run anywhere — tests use in-memory/temp sqlite, never MySQL. Don't skip backend tests assuming a DB is required.
- No CI workflows, linter config, or pre-commit hooks. The full backend verification loop is `go vet ./... && go test ./...` from the repository root, or `make test`.
- **Two test targets, two jobs.** `make test` (`go vet ./... && go test ./...`) is the fast path: it is the loop to run while working, and it answers "does it compile, vet cleanly, and pass?". `make test-race` (`go test -race -count=1 ./...`) is the separate check that answers "is there a data race?", and it is the one that has to be run before calling a change done — a test can be green and still be racing. `-count=1` defeats the test cache, so the run is always real.
- **Why `-race` is not inside `make test`:** it needs cgo (`-race requires cgo; enable cgo by setting CGO_ENABLED=1`), so it cannot run in an environment that sets `CGO_ENABLED=0`, and it roughly triples the wall time of the suite. Keeping it separate means the fast path stays available everywhere, and the race run is a deliberate step rather than something that happens by accident.
- **A `-race` run that only covers one package is not a race run.** A data race in `internal/handler` was invisible for a whole batch because the checks only ran `-race` on `internal/service`. The target is `go test -race -count=1 ./...` — every package.
- `db.Open` runs GORM `AutoMigrate` and seeds the default admin on first boot. Without `POSTDARE_GO_ADMIN_PASSWORD`, the initial admin password is randomly generated, printed once in startup logs, and must be changed after first login.
- On startup, `ReconcileInterruptedTasks` marks any `pending`/`running` tasks as `failed` ("task interrupted by server restart").
- Runtime/secret values (`jwt.secret`, `mcp.api_token`, `database.dsn`, deploy timeouts, `log_dir`) come only from `config.yaml` and need a restart. `PATCH /api/v1/settings` stores non-runtime metadata only.

### SQLite concurrency

The SQLite DSN is built by `db.SQLiteDSN` (`internal/db/db.go`) and carries `_pragma=journal_mode(WAL)`, `_pragma=busy_timeout(5000)`, `_pragma=foreign_keys(1)` and `_txlock=immediate`. Tests must build the DSN with `db.SQLiteDSN` rather than copying the string, so a change to production's DSN cannot silently leave a test exercising something the server never runs.

- **SQLite has no row-level lock.** The `clause.Locking{Strength: "UPDATE"}` used by `CreateIssue`, `CreateDeployTask` and `DeleteProject` is dropped by the SQLite dialect (`glebarez/sqlite` builds no `FOR` clause) and never reaches the database. It works on MySQL, where the dialect keeps it.
- **Writes are serialized on SQLite.** `_txlock=immediate` makes every transaction take the write lock at `BEGIN`, so concurrent writers queue instead of colliding over a counter. This is the only thing that makes `CreateIssue`'s board counter safe: two writers used to read the same `issue_seq`, and the second one to upgrade from read to write was refused with `SQLITE_BUSY` rather than waited on (waiting for a lock held by a reader that is itself blocked would deadlock).
- **Cost:** every transaction on SQLite is a write transaction that serializes against other writers. Reads are unaffected (WAL). The transactions in `internal/app` are short and touch only the database — no external calls, no nested transactions — so the lock is never held across anything slow. A transaction that acquires the write lock waits up to `busy_timeout` (5s); the driver cannot interrupt that wait, so a client that disconnects mid-wait still blocks until the timeout expires.
- `internal/app/board/board_concurrency_test.go` is the regression guard: it asserts that all concurrent writers succeed, the numbers are distinct and `issue_seq` matches the number of issues written.

### Deploy pipeline (internal/app/task)

Deploys run the project's configured `deploy_stages` — typed `[]model.ProjectStage` with fields `Type` (`command`/`health_check`/`outbound_webhook`), `Name`, `RunWhen` (`""` for the main flow, or `success`/`failed`/`always` for deferred), `Enabled`, `ContinueOnError`, and `Config` (`json.RawMessage` decoded per `Type`). The main flow runs stages where `Enabled && RunWhen==""`; a failed stage with `ContinueOnError` is recorded as failed but does not abort the task, otherwise the task fails. After the task reaches a terminal state, deferred stages run per their `RunWhen` policy. Rollback runs `Project.RollbackCmd` as a single command stage, then deferred stages. Empty commands are **skipped**, not failed.

- One `pending`/`running` task per project, enforced with `SELECT ... FOR UPDATE` on the project row → `409 ErrProjectBusy`.
- `runner.LocalCommandRunner` runs each command via `bash -lc` in its own process group (`Setpgid`); cancel/timeout kills the whole group. Per-task log at `{deploy.log_dir}/{task_id}.log`.

### Response shapes

- Every `/api/v1` answer carries the envelope `{"data": ..., "request_id": ...}`, written by the `util.OK` / `util.Created` / `util.Accepted` / `util.List` helpers.
- **`GET /api/v1/version` is the one exception, and it is deliberately flat**: it answers `{"version": ..., "go": ...}` with no `data` wrapper. It is the only endpoint that needs no credentials — it is the probe endpoint — so clients read its top-level `version` field (`curl /api/v1/version | jq -r .version`). Wrapping it would answer `null` to every such client, which is a contract break, not a style choice. The exception is declared in `internal/handler/response_envelope_test.go`'s `directResponseAllowlist` and the shape is pinned by `internal/handler/version_test.go`; do not move this endpoint into the envelope without treating it as a breaking change.

### Security constraints enforced in code

- Deploy/build/test commands come ONLY from project config — the deployed command is read from the project's `deploy_stages`, never from the deploy request. The web UI edits that command in the project form (`web/src/components/ProjectFields.tsx`), but the deploy request itself carries no command: `POST /api/v1/projects/{id}/deploy-tasks` takes an empty body. The command that runs is whatever `deploy_stages` already holds, so whoever may write project config may write a command.
- `app_log_path` must be absolute and resolve under the project's `app_dir` (symlinks resolved when the target exists). Deploy-log reads are likewise confined under `deploy.log_dir`. See `util.SafePathInDir` in `internal/util/path.go`.
- `sanitizeLogText` strips ANSI escapes and invalid UTF-8 from every tailed log and SSE log stream.
- SSE `/stream` endpoints accept `?access_token=<jwt or mcp token>` as a fallback because `EventSource` can't set headers.
- `webhook_secret` and the outbound webhook stage's `config.url` are masked in API responses; a value containing `******` is treated as masked and ignored on PATCH (the rule lives with the project layer, in `internal/app/project`).
- MCP mutation tools are off unless `mcp.allow_mutation_tools=true` AND the write carries `confirm=true`. The gate is **one middleware on the `secured` group** (`middleware.MCPMutationGate` in `internal/middleware/mcp_gate.go`), so it covers **every** write route under `/api/v1` — all 22 of them, minus the 2 exempt ones named below, so 20 routes are gated — rather than a hand-maintained list. That is the point: the MCP token is accepted on every `/api/v1` route, so a gate that lived in individual handlers covered only the handlers that remembered to call it, and the ones that did not (creating and deleting boards, deleting issues and projects, cancelling a running deploy, publishing a report, uploading files, editing settings) were reachable with the gate off. With the gate on the group, a write route added tomorrow is gated the day it lands. Three states: not the MCP actor → untouched (a user JWT is never asked to confirm); MCP actor with `allow_mutation_tools=false` → `403 MCP_MUTATION_DISABLED`; MCP actor with mutations on → `422 CONFIRM_REQUIRED` unless the request carries its confirmation. The confirmation travels in the JSON body (`{"confirm": true}`, what the MCP tools send) **or** in the `?confirm=true` query string — the query form is what a multipart upload uses, since its body is the file and cannot hold a JSON field. Reads are never gated, so the SSE `?access_token=` fallback still works. The gate runs before the handler, so an MCP caller asking for a resource that does not exist is refused on the gate (`403`) rather than on a missing row (`404`). `internal/handler/mcp_gate_sweep_test.go` pins this down: it reads the routes the router actually registered, works out which are writes, and sweeps all of them with the MCP token — no whitelist, so a new endpoint is covered automatically.
- **Two write routes are exempt from the MCP gate**, named as exact routes in `gateExempt` (`internal/middleware/mcp_gate.go`), never by prefix or method: `POST /api/v1/auth/logout` and `PUT /api/v1/auth/password`. Logout has **no side effect** — it answers `{"ok": true}` and revokes nothing, because the JWT is stateless and the server keeps no session — so refusing it as a "mutation" refuses a call that changes nothing. Password is a user-credential route: the MCP actor has no user id, so the handler answers `401 UNAUTHORIZED` however it is reached; gating it would protect nothing and would only replace an existing route's error code (`401 UNAUTHORIZED`) with one clients do not handle (`403 MCP_MUTATION_DISABLED`). Both answers are therefore identical to the pre-gate ones. The exemption is exact-path, so a route added under `/auth` tomorrow is gated like any other; `TestMCPGateExemptsOnlyTheHarmlessAuthRoutes` pins the exempt set to exactly these two, and the sweep asserts the gated count exactly, so a third exemption is a red test rather than a silent widening.
- The MCP server has two transports sharing one implementation (`internal/mcp`, dispatch entry `Server.HandleLine`): the `mcp` subcommand over stdio, and `POST /mcp` (Streamable HTTP, registered only when `mcp.enabled`) whose tool calls re-enter the same gin engine in process via `mcp.NewLocalServer`. `/mcp` takes the MCP token only, answers JSON (never SSE), keeps no session, and rejects an `Origin` outside `server.cors_origins`/`server.public_url`. That check (`mcpOriginAllowed` in `internal/handler/mcp.go`) is a DNS-rebinding guard: a request with no `Origin` at all is allowed, because only a browser sends one.
- Webhook verification differs by provider: GitHub requires `X-Hub-Signature-256` HMAC-SHA256 (`internal/webhook/github.go`); Gitee accepts `X-Gitee-Token` / `X-Git-Osc-Token` header (`internal/webhook/gitee.go`) or `?token=` query (`internal/handler/webhooks.go`). A failed check does not answer 401/403: the delivery is stored in `webhook_events` with `ignored_reason` and the request gets `202 Accepted` with `handled: false`. The raw payload is stored either way, so a bad-signature delivery still lands in the database.

## Frontend

```bash
npm install
npm run dev     # Vite; proxies /api → http://127.0.0.1:8088
npm run build   # tsc -b && vite build — this is the only type/compile check
```

- No test script and no lint script. `npm run build` is the only verification step.
- `components.json` (shadcn) declares `@/components` and `@/lib/utils` aliases, but those aliases are NOT configured in `tsconfig.json` or `vite.config.ts`. Existing UI components use relative imports (`../../lib/utils`). If you add shadcn components, either configure the alias or rewrite imports to relative — don't assume `@/` resolves.
