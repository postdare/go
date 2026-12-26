# Postdare Go REST API 参考

面向"要自己写集成"的场景：完整路由、请求体、约束与错误码。日常调用请直接用 `scripts/postdare.py`。

- [信封与分页](#信封与分页)
- [鉴权](#鉴权)
- [路由表](#路由表)
- [看板与 issue](#看板与-issue)
- [项目对象](#项目对象)
- [deploy_stages 结构](#deploy_stages-结构)
- [错误码](#错误码)
- [curl 速查](#curl-速查)

## 信封与分页

成功：

```json
{ "data": {}, "request_id": "req_xxx" }
```

列表额外带 `pagination`：

```json
{ "data": [], "pagination": {"page": 1, "page_size": 20, "total": 100}, "request_id": "req_xxx" }
```

错误：

```json
{ "error": {"code": "PROJECT_NOT_FOUND", "message": "Project not found", "details": {}}, "request_id": "req_xxx" }
```

`request_id` 也会出现在响应头 `X-Request-ID` 和后端日志里；报障时带上它能直接定位到那一条请求。请求方可以自己传 `X-Request-ID` 做全链路串联。

分页参数 `page`（默认 1）、`page_size`（默认 20，**服务端硬上限 100**，超过按 100 处理）。排序 `sort=<field>:<asc|desc>`，字段白名单：项目 `created_at|updated_at|name`，任务 `created_at|updated_at|started_at|finished_at`；非法值静默回落到默认排序，不报错。

## 鉴权

```http
Authorization: Bearer <token>
```

两种 token 走同一个中间件，先比对 MCP token（constant-time），不匹配再按 JWT 解析：

- **MCP token** —— `mcp.api_token`。仅当 `mcp.enabled: true` 时被接受。actor = `mcp`，**所有写接口**（不只是 MCP 工具暴露的那几个）都受 `mcp.allow_mutation_tools` 与确认 `confirm: true` 双重限制（读接口不受限）。闸门是 secured 组上的一个中间件，所以不存在“某个 handler 忘了调用”的漏网之鱼。
- **用户 JWT** —— `POST /auth/login` 换取，有效期 `jwt.expire_hours`（默认 72h）。actor = `user`，不受 mutation 闸门限制。

确认有两种写法，二选一：

- 请求体 JSON 字段 `{"confirm": true}` —— MCP 工具用的就是这种；
- 查询参数 `?confirm=true` —— `POST /attachments` 是 multipart 上传，body 就是文件，装不下 JSON 字段，只能走这里。

`postdare.py` 对每个写请求自动带上查询参数形式的确认，所以一条命令在 MCP token 和 JWT 下都能用。

SSE 的 `/stream` 路由允许把 token 放在 `?access_token=`，因为浏览器 `EventSource` 不能设置请求头。

`must_change_password` 为 true 时，除 `GET /auth/me`、`POST /auth/logout`、`PUT /auth/password` 外的受保护路由全部返回 `403 PASSWORD_CHANGE_REQUIRED`。

## 路由表

前缀 `/api/v1`。

### 公开

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/version` | 构建版本与 Go 版本 |
| POST | `/auth/login` | `{username, password}` → `{token, expires_at, user}` |
| POST | `/webhooks/gitee/{project_key}` | Gitee 回调，token 校验 |
| POST | `/webhooks/github/{project_key}` | GitHub 回调，`X-Hub-Signature-256` 校验 |
| GET | `/public/reports/{report_id}` | 分享页，token 放 `X-Report-Token` 头 |

### 认证

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/auth/me` | 当前身份，含 `actor` 与 `must_change_password` |
| POST | `/auth/logout` | 无状态，仅返回 ok |
| PUT | `/auth/password` | `{old_password, new_password}`，新密码 ≥ 8 位 |

### 项目

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/projects` | 过滤 `provider`；`sort` |
| POST | `/projects` | 创建，`201` |
| GET | `/projects/{id}` | 详情（secret 脱敏） |
| PATCH | `/projects/{id}` | 部分更新，白名单字段见下 |
| DELETE | `/projects/{id}` | `204`；连带删任务、阶段、webhook 事件 |
| POST | `/projects/{id}/deploy-tasks` | 触发部署，`202`；body `{"branch":"..."}` 可选，缺省用项目默认分支 |
| GET | `/projects/{id}/branches` | 列仓库分支；`?ref_type=tag` 列标签；需项目配置 `repo_url` |
| POST | `/projects/{id}/rollback-tasks` | 触发回滚，`202` |
| GET | `/projects/{id}/app-logs` | `?lines=` 默认 500，上限 5000 |
| GET | `/projects/{id}/app-logs/stream` | SSE |

PATCH 白名单：`name`、`project_key`、`git_provider`、`branch`、`app_dir`、`rollback_cmd`、`deploy_stages`、`app_log_path`、`webhook_secret`、`auto_deploy_enabled`。**白名单外的键被静默忽略**（不是报错），所以字段名写错时表现为"改了没生效"。

含 `******` 的 `webhook_secret` 和出站 webhook `config.url` 在 PATCH 时被视为掩码并保留原值，因此可以整体回传读到的对象。

DELETE 在项目还有 `pending`/`running` 任务时返回 `409`；物理的部署日志文件和应用日志文件不会被删。

### 部署任务

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/deploy-tasks` | 过滤 `project_id`、`status`；`sort` |
| GET | `/deploy-tasks/{id}` | 详情，含 `project` 与 `stages` |
| GET | `/deploy-tasks/{id}/stages` | 仅阶段列表，按 id 升序 |
| GET | `/deploy-tasks/{id}/logs` | `?lines=` |
| GET | `/deploy-tasks/{id}/logs/stream` | SSE，先回放最后 100 行再续流 |
| POST | `/deploy-tasks/{id}/cancel` | `202`；非 pending/running 返回 `409` |
| GET | `/deploy-tasks/{id}/analysis` | 规则化失败分析；**不校验任务状态** |
| GET | `/deploy-tasks/{id}/reports` | 该任务捕获的报告 |

任务状态：`pending`、`running`、`success`、`failed`、`canceled`、`rollbacked`。
触发类型：`manual`、`webhook`、`rollback`、`mcp`。
阶段状态：`pending`、`running`、`success`、`failed`、`skipped`。

日志文本在返回前会剥掉 ANSI 转义并把非法 UTF-8 替换掉，所以拿到的是干净文本。

### 报告

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/reports/{id}` | 详情，含 `issues[].diff_hunk` |
| POST | `/reports/{id}/share` | 生成/**轮换** 分享 token，返回 `{token, url}` |
| DELETE | `/reports/{id}/share` | 撤销分享 |

原始 token 不入库：由每份报告的随机 salt 加 `jwt.secret` 派生，所以拿到数据库副本也复原不出可用链接；反过来，轮换 `jwt.secret` 会让所有旧链接失效。

### 看板与 issue

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/boards` | 全部看板，含 `project_name` 与 `issue_counts`；**不分页，整块返回** |
| POST | `/boards` | `{name, key, description, project_id}`，`201` |
| GET | `/boards/{id}` | 详情 |
| PATCH | `/boards/{id}` | 白名单：`name`、`description`、`project_id`、`clear_project`；**`key` 创建后不可改** |
| DELETE | `/boards/{id}` | `204`；看板下还有 issue 时 `409 BOARD_HAS_ISSUES` |
| GET | `/boards/{id}/issues` | 过滤 `status`、`priority`、`assignee_id`（`none` = 未分配）、`q`（标题+描述模糊）；**不分页** |
| POST | `/boards/{id}/issues` | 创建 issue，`201` |
| GET | `/boards/{id}/labels` | 该看板 issue 已用过的去重标签 |
| GET | `/boards/{id}/stream` | SSE，issue 变更时推一行 |
| GET | `/issues/meta` | 服务端接受的 `statuses` 与 `priorities` |
| GET | `/issues/{id}` | 详情，含 `identifier`、`board_key`、`comment_count` |
| PATCH | `/issues/{id}` | 只写请求体里出现的字段 |
| DELETE | `/issues/{id}` | `204` |
| POST | `/issues/{id}/move` | `{status, after_id, before_id}` |
| GET | `/issues/{id}/comments` | 评论线程，整条返回、最旧在前 |
| POST | `/issues/{id}/comments` | `{body}`，`201` |
| PATCH | `/issue-comments/{id}` | 改评论正文；仅作者或管理员，否则 `403 COMMENT_FORBIDDEN` |
| DELETE | `/issue-comments/{id}` | `204`；仅作者或管理员 |

**issue 不再关联部署任务**：`POST /issues/{id}/deploy-links` 与 `DELETE /issues/{id}/deploy-links/{task_id}` 已从服务端删除（commit message 里的 `fix ENG-42` 不再自动关联、也不再自动关卡片）。要关卡片就 `PATCH /issues/{id}` 改 `status`；要看发布就用 `/deploy-tasks/{id}`。

### 附件与用户

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| POST | `/attachments` | `multipart/form-data`，文件字段名 `file`，`201` 返回 `{id, filename, content_type, size, url}` |
| GET | `/attachments/{id}` | 返回图片字节，带 `nosniff` 与长缓存 |
| GET | `/users` | `{id, username, role}` 列表，供指派选择器用 |

### 其他

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/webhook-events` | 过滤 `provider`、`project_id`；看 `ignored_reason` |
| GET | `/webhook-events/{id}` | 含 `raw_payload` |
| GET | `/dashboard/summary` | 今日总数/成功/失败、成功率、最近失败任务 |
| GET | `/dashboard/recent-deploy-tasks` | `?limit=` 默认 10，上限 50 |
| GET | `/settings` | 运行时配置快照（token 脱敏）+ 自定义元数据 |
| PATCH | `/settings` | 仅自由元数据，值必须是字符串 |

## 看板与 issue

看板（board）是“工作流”，项目（project）是“可发布的服务”，`board.project_id` 是两者之间可选的桥。看板与 issue 都是**整块返回、不分页**：看板视图必须把每张卡片都摆到列里，翻页会把列摆错。

创建看板：

```json
{"name": "Engineering", "key": "ENG", "description": "可选", "project_id": 1}
```

`key` 为 2-10 位、首字符是字母，创建后**不可修改**：它已经烧进 `ENG-42` 这种 issue 标识里，而 commit message 里写的正是这个标识。

创建 issue：

```json
{
  "title": "部署日志尾巴是空的",
  "description": "Markdown，可内嵌上传的图片",
  "status": "todo",
  "priority": "high",
  "assignee_id": 1,
  "labels": ["bug"]
}
```

`status` ∈ {`backlog`,`todo`,`in_progress`,`done`,`canceled`}；`priority` ∈ {`urgent`,`high`,`medium`,`low`,`none`}。创建或移动进 `done`/`canceled` 时自动写 `completed_at`。

`PATCH /issues/{id}` 只写请求体里**出现过的**字段（`title`、`description`、`status`、`priority`、`assignee_id`、`clear_assignee`、`labels`），没出现的字段保持原值——所以想清空 description 要显式传 `""`，想取消指派要传 `clear_assignee: true`（传 `assignee_id: null` 不生效）。改 `status` 会走 move 路径，让卡片在新列里拿到合法的排序 key。

`POST /issues/{id}/move` 传的是**落点的两个邻居**而不是下标：

```json
{"status": "in_progress", "after_id": 12, "before_id": 0}
```

这样即使看板在拖拽期间被别人改过，落点仍会解析成用户瞄准的那个位置；`0` 表示那一侧没有邻居。

附件是粘贴到 issue 描述里的图片。上传时 issue 还不存在，所以上传是独立的，直到某个已保存的描述引用了它的 `url` 才被绑定；24 小时仍未被引用的上传会被清理。上限 10 MiB，只收 `image/png`、`image/jpeg`、`image/gif`、`image/webp`——**SVG 被拒**，因为它能在本域执行脚本。落盘类型以嗅探结果为准（不信客户端声明），文件名由服务端生成，下载响应带 `X-Content-Type-Options: nosniff` 与 `Content-Security-Policy: default-src 'none'; sandbox`。

## 项目对象

```json
{
  "id": 1,
  "name": "my-app",
  "project_key": "my-app",
  "git_provider": "github",
  "branch": "main",
  "app_dir": "/data/apps/my-app",
  "rollback_cmd": "bash /data/apps/my-app/rollback.sh",
  "deploy_stages": [],
  "app_log_path": "/data/apps/my-app/logs/app.log",
  "webhook_secret": "s3c******ere",
  "auto_deploy_enabled": true
}
```

创建时的校验：`name` 与 `project_key` 非空；`git_provider` ∈ {`gitee`,`github`}（缺省 `gitee`）；`branch` 非空（缺省 `main`）；`app_dir` 非空且**必须是绝对路径**；`app_log_path` 若非空必须是绝对路径且解析软链后仍在 `app_dir` 内。校验失败返回 `422 INVALID_PROJECT`，`message` 会指明是哪个字段（含 `deploy_stages[i]` 下标）。

## deploy_stages 结构

```json
{
  "name": "unit_test",
  "type": "command",
  "enabled": true,
  "run_when": "",
  "continue_on_error": false,
  "config": {}
}
```

`type` 决定 `config` 的形状：

| type | config |
| --- | --- |
| `command` | `{"command": "...", "capture_as": "ai_review"}` — `capture_as` 可选，目前只有 `ai_review`（旧写法 `report` 仍兼容） |
| `health_check` | `{"url": "http://127.0.0.1:8080/actuator/health"}` |
| `outbound_webhook` | `{"url": "...", "template": "feishu_report_card", "message_template": "..."}` |

`run_when` 为 `""` 表示主流程；`success` / `failed` / `always` 表示任务到终态后运行。`enabled: true` 的 stage 其必填 config 字段为空会被拒；`enabled: false` 则不校验。出站 webhook 的 `template` 取值：`dingtalk_text`、`wecom_text`、`feishu_text`、`feishu_report_card`、`generic_json`。

## 错误码

本表由 `scripts/gen-error-codes.py` 从 `internal/apierr` 生成：码与 HTTP 状态
都来自代码，含义是人工写的。改了错误码就重跑一次脚本，别手改这张表。

| 码 | HTTP | 含义与处理 |
| --- | --- | --- |
| `ASSIGNEE_NOT_FOUND` | 422 | `assignee_id` 对应的用户不存在 |
| `CONFIRM_REQUIRED` | 422 | MCP token 的写操作缺确认（请求体 `confirm: true` 或 `?confirm=true`） |
| `INVALID_APP_LOG_PATH` | 422 | `app_log_path` 不是绝对路径，或解析软链后不在 `app_dir` 之内 |
| `INVALID_CREDENTIALS` | 401 | 用户名或密码不对（登录与改密的旧密码都走这里） |
| `INVALID_ID` | 400 | 路径参数 id 不是正整数 |
| `INVALID_PASSWORD` | 400 | 新密码少于 8 位 |
| `INVALID_PAYLOAD` | 400 | 请求体不是合法 JSON，或缺少必填字段 |
| `INVALID_PROJECT` | 400/422 | 请求体不合法（400）或字段校验失败（422），看 `message` |
| `INVALID_REQUEST` | 400 | 登录或改密的请求体不合法 |
| `INVALID_SETTINGS` | 400 | 设置请求体不是 `map[string]string` |
| `NOT_FOUND` | 404 | 命中了 `/api/v1` 下的未知路径 |
| `UNAUTHORIZED` | 401 | 缺失或非法 bearer；JWT 过期后重新登录 |
| `APP_LOG_NOT_CONFIGURED` | 422 | 项目未配 `app_log_path` |
| `APP_LOG_NOT_FOUND` | 404 | 应用日志不存在，或路径越界、无读权限 |
| `APP_LOG_STREAM_FAILED` | 500 | 应用日志的 SSE 流启动失败 |
| `ATTACHMENT_EMPTY` | 422 | 上传的文件是空的 |
| `ATTACHMENT_MISSING` | 400 | 没带 `file` 字段 |
| `ATTACHMENT_NOT_FOUND` | 404 | 附件不存在，或文件已被清理 |
| `ATTACHMENT_TOO_LARGE` | 413 | 超过 10 MiB |
| `ATTACHMENT_TYPE_UNSUPPORTED` | 415 | 不是 png/jpeg/gif/webp（含 SVG） |
| `ATTACHMENT_UPLOAD_FAILED` | 500 | 附件落盘失败 |
| `BOARD_DELETE_FAILED` | 500 | 删除看板失败 |
| `BOARD_HAS_ISSUES` | 409 | 看板下还有 issue，先删或移走 |
| `BOARD_KEY_INVALID` | 422 | `key` 不是 2-10 位、字母开头 |
| `BOARD_KEY_TAKEN` | 409 | `key` 已被占用 |
| `BOARD_LIST_FAILED` | 500 | 读看板列表失败 |
| `BOARD_NAME_REQUIRED` | 422 | `name` 为空 |
| `BOARD_NOT_FOUND` | 404 | 看板 id 不存在 |
| `BOARD_UPDATE_FAILED` | 500 | 写看板失败 |
| `COMMENT_BODY_REQUIRED` | 422 | 评论正文 trim 后为空 |
| `COMMENT_FORBIDDEN` | 403 | 只有作者本人或管理员能改/删这条评论 |
| `COMMENT_LIST_FAILED` | 500 | 读评论失败 |
| `COMMENT_NOT_FOUND` | 404 | 评论 id 不存在 |
| `COMMENT_TOO_LONG` | 422 | 评论正文超过 20000 字符（`details.max_length`） |
| `COMMENT_WRITE_FAILED` | 500 | 写评论失败 |
| `DEPLOY_TASK_CREATE_FAILED` | 500 | 建部署任务失败 |
| `DEPLOY_TASK_LIST_FAILED` | 500 | 读部署任务列表失败 |
| `DEPLOY_TASK_NOT_CANCELABLE` | 409 | 任务已到终态 |
| `DEPLOY_TASK_NOT_FOUND` | 404 | 部署任务 id 不存在 |
| `ISSUE_LIST_FAILED` | 500 | 读 issue 列表失败 |
| `ISSUE_NOT_FOUND` | 404 | issue id 不存在 |
| `ISSUE_PRIORITY_INVALID` | 422 | `priority` 不在允许集合里，`details.allowed` 给了全集 |
| `ISSUE_STATUS_INVALID` | 422 | `status` 不在允许集合里，`details.allowed` 给了全集 |
| `ISSUE_TITLE_REQUIRED` | 422 | `title` 为空 |
| `ISSUE_UPDATE_FAILED` | 500 | 写 issue 失败 |
| `ISSUE_WRITE_FAILED` | 500 | 建 issue 失败 |
| `LABEL_LIST_FAILED` | 500 | 读标签失败 |
| `LOG_NOT_FOUND` | 404 | 部署日志不存在或读不到 |
| `MCP_ACCEPT_UNSUPPORTED` | 406 | `Accept` 头没有允许 `application/json` |
| `MCP_BODY_TOO_LARGE` | 413 | 请求体超过 4 MiB |
| `MCP_BODY_UNREADABLE` | 400 | 请求体读不出来 |
| `MCP_METHOD_NOT_ALLOWED` | 405 | `/mcp` 只支持 POST |
| `MCP_MUTATION_DISABLED` | 403 | MCP token 的写操作被闸门挡下（`mcp.allow_mutation_tools=false`） |
| `MCP_ORIGIN_REJECTED` | 403 | `Origin` 不在 `server.cors_origins` / `server.public_url` 里 |
| `MCP_PROTOCOL_VERSION_UNSUPPORTED` | 400 | `MCP-Protocol-Version` 不受支持 |
| `MCP_TOKEN_REQUIRED` | 403 | `/mcp` 端点只收 MCP token，不收用户 JWT |
| `PASSWORD_CHANGE_REQUIRED` | 403 | 先改密码 |
| `PASSWORD_UPDATE_FAILED` | 500 | 写密码失败 |
| `PROJECT_CREATE_FAILED` | 409 | 建项目失败（唯一键冲突等） |
| `PROJECT_DELETE_FAILED` | 500 | 删项目失败 |
| `PROJECT_DEPLOY_RUNNING` | 409 | 该项目已有 pending/running 任务 |
| `PROJECT_HAS_ACTIVE_TASK` | 409 | 有活动任务时不允许删项目 |
| `PROJECT_LIST_FAILED` | 500 | 读项目列表失败 |
| `PROJECT_NOT_FOUND` | 404/422 | 项目 id 不存在（404）；看板关联的 `project_id` 不存在（422） |
| `PROJECT_UPDATE_FAILED` | 409 | 写项目失败 |
| `REPO_URL_NOT_CONFIGURED` | 422 | 项目未配置 `repo_url`（422）；列分支/标签接口无法读取仓库 |
| `INVALID_REF_TYPE` | 400 | 不支持的 ref_type（400）；只接受 branch 或 tag |
| `RECENT_TASKS_FAILED` | 500 | 读最近任务失败 |
| `REPORT_LIST_FAILED` | 500 | 读报告列表失败 |
| `REPORT_LOAD_FAILED` | 500 | 读报告详情失败 |
| `REPORT_NOT_FOUND` | 404 | 报告不存在，或分享 token 不匹配 |
| `REPORT_SHARE_FAILED` | 500 | 生成或轮换分享 token 失败 |
| `REPORT_SHARE_REVOKE_FAILED` | 500 | 撤销分享失败 |
| `REPORT_TOKEN_REQUIRED` | 401 | 公开报告缺 `X-Report-Token` |
| `ROLLBACK_CMD_REQUIRED` | 422 | 项目 `rollback_cmd` 为空 |
| `SERVICE_SHUTTING_DOWN` | 503 | 服务正在停机 |
| `SETTING_READ_ONLY` | 422 | 该配置项只能改 config.yaml 并重启 |
| `SETTING_UPDATE_FAILED` | 500 | 写设置失败 |
| `STAGE_LIST_FAILED` | 500 | 读阶段列表失败 |
| `TASK_CANCEL_FAILED` | 500 | 取消任务失败 |
| `TOKEN_CREATE_FAILED` | 500 | 签发 JWT 失败 |
| `USER_LIST_FAILED` | 500 | 读用户列表失败 |
| `WEBHOOK_EVENT_LIST_FAILED` | 500 | 读 webhook 事件列表失败 |
| `WEBHOOK_EVENT_NOT_FOUND` | 404 | webhook 事件 id 不存在 |
| `WEB_UI_FILE_NOT_FOUND` | 404 | 内嵌前端里没有这个文件 |
| `WEB_UI_UNAVAILABLE` | 500 | 内嵌前端不可用（构建产物没打进二进制） |

## curl 速查

```bash
BASE=https://go.postdare.com   # 换环境：本机 serve 就是 http://127.0.0.1:8088
TOKEN=$(curl -s -X POST $BASE/api/v1/auth/login \
  -H 'Content-Type: application/json' \
  -d '{"username":"admin","password":"..."}' | python3 -c 'import json,sys;print(json.load(sys.stdin)["data"]["token"])')

curl -s $BASE/api/v1/projects -H "Authorization: Bearer $TOKEN"

# 触发部署；confirm 对 JWT 无害，对 MCP token 必需
curl -s -X POST $BASE/api/v1/projects/1/deploy-tasks \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"confirm":true}'

# SSE 跟部署日志（token 走 query，因为 EventSource 不能带 header）
curl -N "$BASE/api/v1/deploy-tasks/1/logs/stream?access_token=$TOKEN"

# 看板与 issue（看板可以用 id 或 key）
curl -s $BASE/api/v1/boards -H "Authorization: Bearer $TOKEN"
curl -s -X POST $BASE/api/v1/boards/1/issues \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"title":"部署日志尾巴是空的","priority":"high"}'
curl -s "$BASE/api/v1/boards/1/issues?status=todo&q=日志" -H "Authorization: Bearer $TOKEN"
curl -s -X POST $BASE/api/v1/issues/1/move \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"status":"done"}'

# 上传一张粘进描述的图
curl -s -X POST $BASE/api/v1/attachments \
  -H "Authorization: Bearer $TOKEN" -F file=@screenshot.png
```

MCP 的 Streamable HTTP 端点不在 `/api/v1` 之下，且只认 MCP token：

```bash
curl -s -X POST $BASE/mcp \
  -H "Authorization: Bearer $MCP_TOKEN" \
  -H 'Content-Type: application/json' \
  -H 'Accept: application/json, text/event-stream' \
  -d '{"jsonrpc":"2.0","id":1,"method":"tools/list"}'
```
