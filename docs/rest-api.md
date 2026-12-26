# REST API

All management endpoints use JWT or the configured MCP API token:

```http
Authorization: Bearer TOKEN
```

Successful response:

```json
{
  "data": {},
  "request_id": "req_xxx"
}
```

List response:

```json
{
  "data": [],
  "pagination": {
    "page": 1,
    "page_size": 20,
    "total": 100
  },
  "request_id": "req_xxx"
}
```

Error response:

```json
{
  "error": {
    "code": "PROJECT_NOT_FOUND",
    "message": "Project not found",
    "details": {}
  },
  "request_id": "req_xxx"
}
```

## Version

| Method | Path | Description |
| --- | --- | --- |
| GET | `/api/v1/version` | Build version and Go runtime version |

`GET /api/v1/version` is the one endpoint that answers flat, not in the
envelope. It is the only endpoint that needs no credentials, so a probe is
likely to read it, and the top-level `version` and `go` fields are an
existing contract:

```json
{
  "version": "dev",
  "go": "go1.27.4"
}
```

## Auth

| Method | Path | Description |
| --- | --- | --- |
| POST | `/api/v1/auth/login` | Login |
| GET | `/api/v1/auth/me` | Current user |
| POST | `/api/v1/auth/logout` | Logout |
| PUT | `/api/v1/auth/password` | Change current user's password |

`POST /auth/login` and `GET /auth/me` include `must_change_password`. When it is `true`, secured endpoints except `GET /auth/me`, `POST /auth/logout`, and `PUT /auth/password` return:

```json
{
  "error": {
    "code": "PASSWORD_CHANGE_REQUIRED",
    "message": "Password change is required before continuing"
  }
}
```

Change password request:

```json
{
  "old_password": "current-password",
  "new_password": "new-password"
}
```

The new password must be at least 8 characters.

## Projects

| Method | Path | Description |
| --- | --- | --- |
| GET | `/api/v1/projects` | List projects |
| POST | `/api/v1/projects` | Create project |
| GET | `/api/v1/projects/{project_id}` | Get project |
| PATCH | `/api/v1/projects/{project_id}` | Update project |
| DELETE | `/api/v1/projects/{project_id}` | Delete project and related database records |
| POST | `/api/v1/projects/{project_id}/deploy-tasks` | Trigger deploy, returns `202 Accepted`. Optional body `{"branch":"..."}` overrides the project's default branch for this run |
| GET | `/api/v1/projects/{project_id}/branches` | List the project's repository branches (`?ref_type=tag` lists tags). Requires the project's `repo_url`. Returns `422 REPO_URL_NOT_CONFIGURED` if missing |
| POST | `/api/v1/projects/{project_id}/rollback-tasks` | Trigger rollback, returns `202 Accepted` |
| GET | `/api/v1/projects/{project_id}/app-logs` | Read app log tail |
| GET | `/api/v1/projects/{project_id}/app-logs/stream` | Stream app log over SSE |

Project deletion is destructive for database records: it removes the project, related deploy tasks, related deploy task stages, deploy task reports, and webhook events associated with the project. Boards that were linked to the project keep their issues and are unlinked. It returns `409 Conflict` if the project has a `pending` or `running` deploy or rollback task. Physical deploy log files and application log files are not removed.

## Deploy Tasks

| Method | Path | Description |
| --- | --- | --- |
| GET | `/api/v1/deploy-tasks` | List tasks |
| GET | `/api/v1/deploy-tasks/{task_id}` | Task detail |
| GET | `/api/v1/deploy-tasks/{task_id}/stages` | Task stages |
| GET | `/api/v1/deploy-tasks/{task_id}/logs` | Deploy log tail |
| GET | `/api/v1/deploy-tasks/{task_id}/logs/stream` | Stream deploy log over SSE |
| POST | `/api/v1/deploy-tasks/{task_id}/cancel` | Mark pending/running task canceled |
| GET | `/api/v1/deploy-tasks/{task_id}/analysis` | Rule-based failure analysis |
| GET | `/api/v1/deploy-tasks/{task_id}/reports` | Reports the task captured |

## Reports

A report is the structured artifact a deploy stage captures with `capture_as` (today `ai_review`). One task captures at most one report per type.

| Method | Path | Description |
| --- | --- | --- |
| GET | `/api/v1/deploy-tasks/{task_id}/reports` | List the reports a deploy task captured |
| GET | `/api/v1/reports/{report_id}` | Get one report with its issues and markdown |
| POST | `/api/v1/reports/{report_id}/share` | Enable sharing and rotate the share token |
| DELETE | `/api/v1/reports/{report_id}/share` | Revoke the share link |
| GET | `/api/v1/public/reports/{report_id}` | Read a shared report without a session |

The first four need a bearer token like any other management endpoint. The last one is public: it authenticates with the share token in the `X-Report-Token` header instead of a session.

Report shape:

```json
{
  "data": {
    "id": 12,
    "type": "ai_review",
    "project_id": 1,
    "project_name": "my-app",
    "task_id": 42,
    "trigger_type": "manual",
    "branch": "main",
    "commit_id": "abc123",
    "before_commit_id": "def456",
    "deploy_status": "success",
    "status": "success",
    "conclusion": "issues_found",
    "summary": "One high severity finding.",
    "issues": [
      {
        "severity": "high",
        "title": "Unbounded read",
        "location": "internal/handler/logs.go:173",
        "trigger": "a path outside app_dir",
        "impact": "reads a file the project should not see",
        "suggestion": "keep the path under app_dir",
        "diff_hunk": "@@ -173,6 +173,10 @@ func safePathInDir(...)"
      }
    ],
    "markdown": "# AI review\n...",
    "share_enabled": false,
    "created_at": "2026-09-14T10:01:35Z",
    "updated_at": "2026-09-14T10:01:35Z"
  },
  "request_id": "req_xxx"
}
```

`issues` is always an array, empty when the report found nothing. `error_message` appears only on a failed report. Each issue carries the excerpt of the reviewed diff it refers to in `diff_hunk`, so a reader can check a finding against the code that was actually committed.

`status` is `success`, `failed` or `skipped`. `deploy_status` is the status of the deploy task that produced it, so a report can outlive the task's own outcome.

Sharing rotates the token: `POST /reports/{report_id}/share` draws a fresh one, and every link handed out earlier stops working. The response carries the raw token and the link:

```json
{
  "data": {
    "report_id": 12,
    "token": "s0m3-sh4r3-t0k3n",
    "url": "https://go.postdare.com/reports/12#token=s0m3-sh4r3-t0k3n"
  },
  "request_id": "req_xxx"
}
```

The raw token is never stored: it is derived from the report's own salt and the server secret, so a copy of the database yields no working link, and rotating `jwt.secret` invalidates every link at once. `DELETE /reports/{report_id}/share` revokes the link and answers `204`.

A shared report exposes its `diff_hunk` excerpts to whoever holds the link. Revoke a link that has spread further than you intend.

Errors:

| Code | HTTP | Meaning |
| --- | --- | --- |
| `DEPLOY_TASK_NOT_FOUND` | 404 | No deploy task with that id |
| `REPORT_NOT_FOUND` | 404 | No report with that id, or the share token does not match |
| `REPORT_LOAD_FAILED` | 500 | The report row exists but its task or project could not be read |
| `REPORT_LIST_FAILED` | 500 | The reports of the task could not be listed |
| `REPORT_SHARE_FAILED` | 500 | The share token could not be drawn or stored |
| `REPORT_SHARE_REVOKE_FAILED` | 500 | The share could not be revoked |
| `REPORT_TOKEN_REQUIRED` | 401 | `GET /public/reports/{report_id}` was called without `X-Report-Token` |

## Boards and Issues

| Method | Path | Description |
| --- | --- | --- |
| GET | `/api/v1/boards` | List boards with linked project name and per-column issue counts |
| POST | `/api/v1/boards` | Create board |
| GET | `/api/v1/boards/{board_id}` | Get board |
| PATCH | `/api/v1/boards/{board_id}` | Update name, description, or linked project |
| DELETE | `/api/v1/boards/{board_id}` | Delete a board that has no issues |
| GET | `/api/v1/boards/{board_id}/issues` | List the board's issues |
| POST | `/api/v1/boards/{board_id}/issues` | Create an issue |
| GET | `/api/v1/boards/{board_id}/labels` | Distinct labels the board already uses |
| GET | `/api/v1/boards/{board_id}/stream` | Stream issue changes over SSE |
| GET | `/api/v1/issues/meta` | Accepted statuses and priorities |
| GET | `/api/v1/issues/{issue_id}` | Get issue |
| PATCH | `/api/v1/issues/{issue_id}` | Update issue |
| DELETE | `/api/v1/issues/{issue_id}` | Delete issue |
| POST | `/api/v1/issues/{issue_id}/move` | Move the issue to a column and position |
| GET | `/api/v1/issues/{issue_id}/comments` | List the issue's comment thread |
| POST | `/api/v1/issues/{issue_id}/comments` | Post a comment |
| PATCH | `/api/v1/issue-comments/{comment_id}` | Edit a comment's body |
| DELETE | `/api/v1/issue-comments/{comment_id}` | Delete a comment |

A board is a stream of work and a project is a deployable service; a board's `project_id` is the optional bridge between the two. Boards and issues are returned whole rather than paged, because a kanban view has to place every card.

Create board:

```json
{
  "name": "Engineering",
  "key": "ENG",
  "description": "optional",
  "project_id": 1
}
```

`key` is 2-10 characters, starts with a letter, and is fixed after creation: it is baked into the issue identifiers, such as `ENG-42`, that commit messages reference. `PATCH` accepts `name`, `description`, `project_id` and `clear_project`.

Create issue:

```json
{
  "title": "Deploy log tail is empty",
  "description": "Markdown, may embed uploaded images",
  "status": "todo",
  "priority": "high",
  "assignee_id": 1,
  "labels": ["bug"]
}
```

Statuses are `backlog`, `todo`, `in_progress`, `done` and `canceled`; priorities are `urgent`, `high`, `medium`, `low` and `none`. An issue created or moved into `done` or `canceled` gets `completed_at` set.

`PATCH /issues/{issue_id}` writes only the fields present in the body: `title`, `description`, `status`, `priority`, `assignee_id`, `clear_assignee` and `labels`. A status change goes through the move path, so the card gets a valid position key in its new column.

`POST /issues/{issue_id}/move` takes the target column plus the two neighbours the card was dropped between:

```json
{
  "status": "in_progress",
  "after_id": 12,
  "before_id": 0
}
```

Neighbours rather than an index, so a board that changed underneath the client still resolves the drop to the slot the user aimed at. `0` means there is no neighbour on that side.

`DELETE /api/v1/boards/{board_id}` returns `409 Conflict` with `BOARD_HAS_ISSUES` while the board still has issues, so a board cannot silently discard work.

`GET /boards/{board_id}/issues` filters on `status`, `priority`, `assignee_id` (`none` selects the unassigned) and `q` (case-insensitive match on title and description). Each issue carries `comment_count`, so a card can show that a conversation is happening on it without the board fetching every thread.

### Comments

A comment is markdown in the same dialect as the description, including the `/api/v1/attachments/{id}` URLs a pasted screenshot produces. Post one with a single field:

```json
{ "body": "Reproduced on staging — see the screenshot." }
```

A body that is empty after trimming is refused with `422 COMMENT_BODY_REQUIRED`, and one longer than 20000 characters with `422 COMMENT_TOO_LONG`. The response carries `author_name` and `edited`, which says the body was rewritten after it was posted.

Threads are returned whole, oldest first: a page of a conversation hides the remark that the next one answers. Only the author of a comment, or an admin, may `PATCH` or `DELETE` it — anyone else gets `403 COMMENT_FORBIDDEN`, because a remark is attributed and rewriting someone else's would put words in their name. Images referenced by a comment are bound to the issue, so deleting the issue takes the thread and its screenshots with it.

## Attachments

| Method | Path | Description |
| --- | --- | --- |
| POST | `/api/v1/attachments` | Upload one image as `multipart/form-data`, file part named `file` |
| GET | `/api/v1/attachments/{attachment_id}` | Serve an uploaded image |

Attachments are the images pasted into an issue description. The issue is not known at upload time, so an upload stands alone until a saved description references its URL:

```json
{
  "data": {
    "id": 7,
    "filename": "screenshot.png",
    "content_type": "image/png",
    "size": 20480,
    "url": "/api/v1/attachments/7"
  },
  "request_id": "req_xxx"
}
```

The cap is 10 MiB, and only `image/png`, `image/jpeg`, `image/gif` and `image/webp` are accepted. SVG is refused because it can run script from this origin. The stored bytes are sniffed rather than trusted from the declared type, are served with `X-Content-Type-Options: nosniff` and `Content-Security-Policy: default-src 'none'; sandbox`, and are given a server-generated filename that never comes from the client. An upload no saved description references is swept 24 hours after it was made.

## Users

| Method | Path | Description |
| --- | --- | --- |
| GET | `/api/v1/users` | List users for the assignee picker: `id`, `username`, `role` |

## Webhook Events

| Method | Path | Description |
| --- | --- | --- |
| GET | `/api/v1/webhook-events` | List webhook deliveries |
| GET | `/api/v1/webhook-events/{event_id}` | Delivery detail |

## Webhook Callback

| Method | Path | Description |
| --- | --- | --- |
| POST | `/api/v1/webhooks/gitee/{project_key}` | Gitee callback |
| POST | `/api/v1/webhooks/github/{project_key}` | GitHub callback |

## Dashboard and Settings

| Method | Path | Description |
| --- | --- | --- |
| GET | `/api/v1/dashboard/summary` | Summary metrics |
| GET | `/api/v1/dashboard/recent-deploy-tasks` | Recent deployments |
| GET | `/api/v1/settings` | Runtime settings |
| PATCH | `/api/v1/settings` | Save non-runtime metadata settings |

Lists support `page`, `page_size`, `sort`, and resource-specific filters such as `project_id`, `status`, and `provider`.

`PATCH /settings` does not change live runtime configuration such as `jwt.secret`, `mcp.api_token`, deploy timeouts, or database settings. Runtime and secret settings are managed by environment variables, optional `config.yaml`, and generated `secrets.yaml`; changes require a backend restart.

## MCP Endpoint

| Method | Path | Description |
| --- | --- | --- |
| POST | `/mcp` | MCP Streamable HTTP transport |

`/mcp` sits next to the REST API rather than under `/api/v1`, because an MCP client is pointed at one URL. It exists only when `mcp.enabled` is true, takes the MCP API token only (a user JWT is refused), and answers JSON rather than an SSE stream. See `docs/mcp.md`.

### Writes with the MCP token

The MCP API token is accepted on every `/api/v1` route, so every write route is behind the mutation gate — not only the ones the MCP tools expose.

| Condition | Answer |
| --- | --- |
| `mcp.allow_mutation_tools=false` | `403` with code `MCP_MUTATION_DISABLED`; nothing is written |
| `mcp.allow_mutation_tools=true`, no confirmation | `422` with code `CONFIRM_REQUIRED`; nothing is written |
| `mcp.allow_mutation_tools=true`, confirmation given | The request reaches the handler |

The confirmation is `{"confirm": true}` in a JSON body, or `?confirm=true` in the query string. The query form is what `POST /attachments` uses: it is a multipart upload, so its body is the file and cannot carry a JSON field.

```http
POST /api/v1/attachments?confirm=true
```

A signed-in person is never asked for a confirmation. Reads are never gated, including the SSE endpoints that take the token as `?access_token=`.
