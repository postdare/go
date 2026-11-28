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
make check                   # THE verification gate: every guardrail, one command
```

### The verification gate

`make check` is the whole gate. It runs every guardrail the repository has, in the order that fails fastest:

| Step | Target | What it answers |
| --- | --- | --- |
| 1 | `vet` | Does it compile and vet cleanly? (`go vet ./...`) |
| 2 | `test` | Do the tests pass? (`go test ./...`) |
| 3 | `test-race` | Is there a data race? (`go test -race -count=1 ./...`, every package) |
| 4 | `arch-guardrails` | Do the architecture constraints still bite? (`bash scripts/prove-arch-guardrails.sh` — 18 cases, each one breaks a rule on purpose and checks the guardrail goes red) |
| 5 | `error-codes` | Is the generated error code table still what the code says? (`python3 scripts/gen-error-codes.py --check`) |
| 6 | `web-test` | Do the front-end rules still hold? (`cd web && npm run test` — vitest) |

- **`make check` is the complete gate.** There is no other verification step. If a change has not been through `make check`, it has not been verified.
- **CI is not enabled yet.** There is no `.github/workflows/` in this repository — the operator has not decided on it yet, deliberately. So the guardrails currently run **only when a person runs them**, and that person is you. This is the one gap in the gate: a rule that is only checked when someone checks it is a rule that decays quietly between the times someone remembers. Until CI exists, `make check` is the only thing standing between a broken rule and a merged change.
- **Changed code without `make check` = not verified.** Do not report a change as done, and do not open a PR for it, until `make check` has run green against the change as it stands. A change that was green before your edit is not evidence about the change after your edit.
- `make test` and `make test-race` are still there as the individual steps, and `make test` remains the fast loop to run while working. `make check` is the gate, not the loop.
- The `arch-guardrails` step restores the files it breaks from a snapshot, so it is safe to run on a dirty tree — run it before committing, not only after.
- **The architecture checks read the module's types, so they need the Go toolchain at run time.** `internal/archtest` builds its type information from `go list -export -deps` — the export data the toolchain has already written — and then answers "what type is this receiver?" from `go/types`. That is what lets the database check judge a call by the receiver's *type* rather than by a list of method names (gorm publishes 77 methods on `*DB`; a name list covers a third of them and misses the rest). The cost is that `internal/archtest` now takes ~0.4s instead of ~0.1s (~3s under `-race`), so `make check` is a little slower. Nothing has to be assembled by hand: no `GOPATH` layout, no network, no extra dependency — `env -u GOPATH go test ./internal/archtest/` works. If the type information cannot be built the checks fall back to a weaker source-shape reading rather than stopping; that fallback is silent, so a broken build cache makes the database check weaker without saying so.
- The `error-codes` step needs `python3`. Python is not a build dependency, so the step skips itself with a message when `python3` is absent; the same check also runs as a Go test in `scripts/error_codes_test.go`, which skips too.
- **The `web-test` step needs `web/node_modules`.** Unlike `error-codes`, it does *not* skip itself when the dependency is missing: a missing `node_modules` makes the step **fail** with the command to fix it (`cd web && npm ci`). The difference is deliberate. A missing Python interpreter means a generated table nobody can check; a missing `node_modules` on a machine that is supposed to have one is a broken checkout, and a gate that quietly stops checking is the same as no gate. If the front end genuinely cannot be checked on this machine, say so out loud with `SKIP_WEB_TESTS=1 make check` — that prints a warning naming what was not checked, so the skip is visible in the output rather than implied by silence.

## Frontend

`web/` is a Vite + React + TS SPA. It has its own test runner (vitest) and its own gate.

```bash
cd web && npm ci        # once: installs node_modules (also installs vitest)
cd web && npm run test  # vitest run -- the front-end tests
cd web && npm run build # tsc -b && vite build
```

- **The front-end tests are vitest, in Node, with no DOM.** `web/vitest.config.ts` is separate from `web/vite.config.ts` on purpose: the vite config belongs to the dev server (its port, its `/api` proxy), and the tests want neither. `environment: "node"`, no jsdom.
- **What the tests cover, and why those three files.** The front end had no tests at all before this, so the tests start where the rules are decided in one place: `src/lib/utils.ts` (the only time formatting and the only `shortCommit` in the tree), `src/components/ui/badge.tsx` (`statusTone`, the only status→tone mapping), and `src/api/client.ts` (`apiRequest`'s error branches and the 401 redirect). A rule that lives in one file is worth locking; a rule scattered across twenty files is not yet a rule.
- **Test files live next to the code they test** (`foo.ts` → `foo.test.ts`). `web/tsconfig.json` includes `src`, so `tsc -b` type-checks the test files too — a test with a type error fails the build, not just the test run. Test files never reach the production bundle: `vite build` only bundles what the app imports, and no app code imports a test.
- **The time tests pin the timezone and assert on numbers, not on words.** `formatDate` renders in the local timezone and in the process locale, so a test that hard-codes `"Sep 12, 03:04 AM"` passes on an English machine and fails on a German one. `src/lib/utils.test.ts` sets `process.env.TZ = "UTC"` and asserts the digits, which are the same under any locale. The locale itself cannot be pinned at runtime (Node fixes it when the process starts), which is why the assertions avoid it.
- **The client tests stub the browser instead of emulating it.** `src/test/setup.ts` installs a `localStorage` (a map) and a `window` (one object with a `location`) before any module is imported — the auth store resolves its storage at import time, so a setup file is the only thing early enough. `window.location.assign` is a spy: the thing worth locking down is the decision to go to the login page, not a browser navigating.


- Config path override: `POSTDARE_GO_CONFIG=/path/to/config.yaml`.
- `go test ./...` is safe to run anywhere — tests use in-memory/temp sqlite, never MySQL. Don't skip backend tests assuming a DB is required.
- No CI workflows, linter config, or pre-commit hooks. The verification gate is `make check`; see above for why that matters more than it used to.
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
- **A deploy runs on a goroutine of its own, so anything that tears the world down has to wait for it.** `TaskService.Shutdown` stops the tasks in flight and waits for them; `wire.Server.Shutdown` is the same thing one level up, so a caller that owns a `wire.Server` (the command line, or a test) has one call that ends the background work. A test that starts a deploy must call it before closing the database or removing a temporary directory — otherwise the deploy goroutine is still querying a closed database and writing log files into a directory that is being deleted, and the failure lands on the *cleanup*, where it looks like a flaky test rather than a race. This was the cause of a ~2% flake in `TestMCPWriteIsLetThroughWithConfirmation`.
- **The task row is the only place "was this canceled?" is answered from, so a row that cannot be read is an error, not a "no".** `isCanceled` returns `(bool, error)`; a read that failed is reported, and the stage stops rather than carrying on with a guess. Answering "not canceled" to a failed read would silently keep a command running for a task the operator may already have stopped.
- **The environment every command stage runs with belongs to the deploy layer** (`internal/app/task/env.go`): `TaskService.CommandEnv` builds it and `TaskService.CommitRange` computes the range it carries. The env names the task id, the trigger type, the project directory and the commit range — the deploy's own context — and the commit ids are columns of the task's own row. The report layer needs both (a report says what a deploy changed, and its capture script runs in the deploy's environment), so it asks through the `report.Deploy` port, the same way it asks the task layer to open a deploy stage through `report.Stages`. The port is declared on the report side and the dependency runs one way, so `internal/app/task` does **not** import `internal/app/report` — the architecture guardrails' list of application-layer import exceptions is empty, and `TestAppLayerPairExceptionsStillMatchTheirImports` keeps it that way.

### Response shapes

- Every `/api/v1` answer carries the envelope `{"data": ..., "request_id": ...}`, written by the `util.OK` / `util.Created` / `util.Accepted` / `util.List` helpers.
- **`GET /api/v1/version` is the one exception, and it is deliberately flat**: it answers `{"version": ..., "go": ...}` with no `data` wrapper. It is the only endpoint that needs no credentials — it is the probe endpoint — so clients read its top-level `version` field (`curl /api/v1/version | jq -r .version`). Wrapping it would answer `null` to every such client, which is a contract break, not a style choice. The exception is declared in `internal/handler/response_envelope_test.go`'s `directResponseAllowlist` and the shape is pinned by `internal/handler/version_test.go`; do not move this endpoint into the envelope without treating it as a breaking change.

### Security constraints enforced in code

- Deploy/build/test commands come ONLY from project config — the deployed command is read from the project's `deploy_stages`, never from the deploy request. The web UI edits that command in the project form (`web/src/components/ProjectFields.tsx`), but the deploy request itself carries no command: `POST /api/v1/projects/{id}/deploy-tasks` takes an empty body. The command that runs is whatever `deploy_stages` already holds, so whoever may write project config may write a command.
- `app_log_path` must be absolute and resolve under the project's `app_dir` (symlinks resolved when the target exists). Deploy-log reads are likewise confined under `deploy.log_dir`. See `util.SafePathInDir` in `internal/util/path.go`.
- `util.SanitizeLogText` strips ANSI escapes and invalid UTF-8 from every tailed log and SSE log stream. It lives in `internal/util/logs.go`, next to `util.TailFile` and `util.TailFileInDir`; the project layer's own `project.TailProjectAppLog` (`internal/app/project/validate.go`) is the one place that resolves a project's log path before it is tailed.
- SSE `/stream` endpoints accept `?access_token=<jwt or mcp token>` as a fallback because `EventSource` can't set headers.
- `webhook_secret` and the outbound webhook stage's `config.url` are masked in API responses; a value containing `******` is treated as masked and ignored on PATCH (the rule lives with the project layer, in `internal/app/project`). A project that reaches the wire **inside a deploy task** is masked by the same rule: `project.MaskTask` / `project.MaskTasks` sit beside `MaskProject` / `MaskProjects` in `internal/app/project/mask.go`, and the task layer does not mask its own projects — the secret is the project's, so the rule is the project's.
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
