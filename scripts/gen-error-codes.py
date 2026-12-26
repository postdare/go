#!/usr/bin/env python3
"""Regenerate the error code table in the postdare-go-api skill.

The table in ``skills/postdare-go-api/references/endpoints.md`` is the place a
person looks to find out what a code means. ``internal/apierr`` is where the
codes are defined. Two places, one set of codes: the moment they are written
by hand, they start to disagree, and a table that lies about a status code is
worse than no table at all.

So the table is generated. This script reads

  * ``internal/apierr/apierr.go`` -- the authoritative list of codes, in the
    order and grouping the package itself uses;
  * the handler sources -- the HTTP status each code is answered with;

and writes the table into the skill's reference, between the ``## 错误码``
heading and the next heading.

The prose (what a client should do about a code) cannot be derived from the
source, so it lives here, in ``DESCRIPTIONS``. A code that is defined but has
no prose is an error, not a silently dropped row: the table must not shrink
without someone noticing.

Usage::

    python3 scripts/gen-error-codes.py           # rewrite the table
    python3 scripts/gen-error-codes.py --check   # fail if the table is stale

Only the standard library is used, like the skill's client script.
"""

from __future__ import annotations

import argparse
import os
import re
import sys

REPO_ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))

APierr_SOURCE = os.path.join(REPO_ROOT, "internal", "apierr", "apierr.go")
ENDPOINTS_DOC = os.path.join(
    REPO_ROOT, "skills", "postdare-go-api", "references", "endpoints.md"
)

SECTION_HEADING = "## 错误码"

# The group comment in apierr.go names the group ("// APP_LOG codes."). It is
# kept out of the table -- a table row per group would be a row the reader has
# to skip -- but it is used to keep the codes in the order the source uses.
GROUP_PATTERN = re.compile(r"^// ([A-Z][A-Z ]*) codes\.$")
CONST_PATTERN = re.compile(r'^\t([A-Z_]+)\s+=\s+"[A-Z_]+"$')

# util.Error(c, http.StatusFoo, apierr.CODE, ...) -- the status and the code are
# always on the same line as the call, in every handler in this repository.
#
# The code is an apierr constant reference, not a string literal: the table in
# internal/apierr is the single source of the codes, so a handler names the
# code it means and the constant carries the value. The value is read back
# from internal/apierr, so the table below still shows the code a client is
# answered with.
ERROR_PATTERN = re.compile(
    r'util\.Error\(\s*c,\s*(?:http\.Status([A-Za-z]+)|(\d+)),\s*apierr\.([A-Z_]+)'
)

# A code written as a plain string literal would be a code that bypassed the
# table. The generator refuses to run if it finds one, so a stray literal
# cannot quietly become a code the table does not know about.
LITERAL_ERROR_PATTERN = re.compile(
    r'util\.Error\(\s*c,\s*(?:http\.Status[A-Za-z]+|\d+),\s*"([A-Z_]+)"'
)

HTTP_STATUS = {
    "BadRequest": 400,
    "Unauthorized": 401,
    "Forbidden": 403,
    "NotFound": 404,
    "MethodNotAllowed": 405,
    "NotAcceptable": 406,
    "Conflict": 409,
    "Gone": 410,
    "RequestEntityTooLarge": 413,
    "UnsupportedMediaType": 415,
    "UnprocessableEntity": 422,
    "TooManyRequests": 429,
    "InternalServerError": 500,
    "NotImplemented": 501,
    "BadGateway": 502,
    "ServiceUnavailable": 503,
}

# DESCRIPTIONS is what a client should do about each code. It is the one part
# of the table that cannot be derived from the source, so it is written here --
# and a code that appears in apierr but not here is a hard error, because a
# missing row in a reference is a code nobody looks up.
DESCRIPTIONS = {
    "ASSIGNEE_NOT_FOUND": "`assignee_id` 对应的用户不存在",
    "CONFIRM_REQUIRED": "MCP token 的写操作缺确认（请求体 `confirm: true` 或 `?confirm=true`）",
    "INVALID_APP_LOG_PATH": "`app_log_path` 不是绝对路径，或解析软链后不在 `app_dir` 之内",
    "INVALID_CREDENTIALS": "用户名或密码不对（登录与改密的旧密码都走这里）",
    "INVALID_ID": "路径参数 id 不是正整数",
    "INVALID_PASSWORD": "新密码少于 8 位",
    "INVALID_PAYLOAD": "请求体不是合法 JSON，或缺少必填字段",
    "INVALID_PROJECT": "请求体不合法（400）或字段校验失败（422），看 `message`",
    "INVALID_REQUEST": "登录或改密的请求体不合法",
    "INVALID_SETTINGS": "设置请求体不是 `map[string]string`",
    "NOT_FOUND": "命中了 `/api/v1` 下的未知路径",
    "UNAUTHORIZED": "缺失或非法 bearer；JWT 过期后重新登录",
    "APP_LOG_NOT_CONFIGURED": "项目未配 `app_log_path`",
    "APP_LOG_NOT_FOUND": "应用日志不存在，或路径越界、无读权限",
    "APP_LOG_STREAM_FAILED": "应用日志的 SSE 流启动失败",
    "ATTACHMENT_EMPTY": "上传的文件是空的",
    "ATTACHMENT_MISSING": "没带 `file` 字段",
    "ATTACHMENT_NOT_FOUND": "附件不存在，或文件已被清理",
    "ATTACHMENT_TOO_LARGE": "超过 10 MiB",
    "ATTACHMENT_TYPE_UNSUPPORTED": "不是 png/jpeg/gif/webp（含 SVG）",
    "ATTACHMENT_UPLOAD_FAILED": "附件落盘失败",
    "BOARD_DELETE_FAILED": "删除看板失败",
    "BOARD_HAS_ISSUES": "看板下还有 issue，先删或移走",
    "BOARD_KEY_INVALID": "`key` 不是 2-10 位、字母开头",
    "BOARD_KEY_TAKEN": "`key` 已被占用",
    "BOARD_LIST_FAILED": "读看板列表失败",
    "BOARD_NAME_REQUIRED": "`name` 为空",
    "BOARD_NOT_FOUND": "看板 id 不存在",
    "BOARD_UPDATE_FAILED": "写看板失败",
    "COMMENT_BODY_REQUIRED": "评论正文 trim 后为空",
    "COMMENT_FORBIDDEN": "只有作者本人或管理员能改/删这条评论",
    "COMMENT_LIST_FAILED": "读评论失败",
    "COMMENT_NOT_FOUND": "评论 id 不存在",
    "COMMENT_TOO_LONG": "评论正文超过 20000 字符（`details.max_length`）",
    "COMMENT_WRITE_FAILED": "写评论失败",
    "DEPLOY_TASK_CREATE_FAILED": "建部署任务失败",
    "DEPLOY_TASK_LIST_FAILED": "读部署任务列表失败",
    "DEPLOY_TASK_NOT_CANCELABLE": "任务已到终态",
    "DEPLOY_TASK_NOT_FOUND": "部署任务 id 不存在",
    "ISSUE_LIST_FAILED": "读 issue 列表失败",
    "ISSUE_NOT_FOUND": "issue id 不存在",
    "ISSUE_PRIORITY_INVALID": "`priority` 不在允许集合里，`details.allowed` 给了全集",
    "ISSUE_STATUS_INVALID": "`status` 不在允许集合里，`details.allowed` 给了全集",
    "ISSUE_TITLE_REQUIRED": "`title` 为空",
    "ISSUE_UPDATE_FAILED": "写 issue 失败",
    "ISSUE_WRITE_FAILED": "建 issue 失败",
    "LABEL_LIST_FAILED": "读标签失败",
    "LOG_NOT_FOUND": "部署日志不存在或读不到",
    "MCP_ACCEPT_UNSUPPORTED": "`Accept` 头没有允许 `application/json`",
    "MCP_BODY_TOO_LARGE": "请求体超过 4 MiB",
    "MCP_BODY_UNREADABLE": "请求体读不出来",
    "MCP_METHOD_NOT_ALLOWED": "`/mcp` 只支持 POST",
    "MCP_MUTATION_DISABLED": "MCP token 的写操作被闸门挡下（`mcp.allow_mutation_tools=false`）",
    "MCP_ORIGIN_REJECTED": "`Origin` 不在 `server.cors_origins` / `server.public_url` 里",
    "MCP_PROTOCOL_VERSION_UNSUPPORTED": "`MCP-Protocol-Version` 不受支持",
    "MCP_TOKEN_REQUIRED": "`/mcp` 端点只收 MCP token，不收用户 JWT",
    "PASSWORD_CHANGE_REQUIRED": "先改密码",
    "PASSWORD_UPDATE_FAILED": "写密码失败",
    "PROJECT_CREATE_FAILED": "建项目失败（唯一键冲突等）",
    "PROJECT_DELETE_FAILED": "删项目失败",
    "PROJECT_DEPLOY_RUNNING": "该项目已有 pending/running 任务",
    "PROJECT_HAS_ACTIVE_TASK": "有活动任务时不允许删项目",
    "PROJECT_LIST_FAILED": "读项目列表失败",
    "PROJECT_NOT_FOUND": "项目 id 不存在（404）；看板关联的 `project_id` 不存在（422）",
    "PROJECT_UPDATE_FAILED": "写项目失败",
    "REPO_URL_NOT_CONFIGURED": "项目未配置 `repo_url`（422）；列分支/标签接口无法读取仓库",
    "INVALID_REF_TYPE": "不支持的 ref_type（400）；只接受 branch 或 tag",
    "RECENT_TASKS_FAILED": "读最近任务失败",
    "REPORT_LIST_FAILED": "读报告列表失败",
    "REPORT_LOAD_FAILED": "读报告详情失败",
    "REPORT_NOT_FOUND": "报告不存在，或分享 token 不匹配",
    "REPORT_SHARE_FAILED": "生成或轮换分享 token 失败",
    "REPORT_SHARE_REVOKE_FAILED": "撤销分享失败",
    "REPORT_TOKEN_REQUIRED": "公开报告缺 `X-Report-Token`",
    "ROLLBACK_CMD_REQUIRED": "项目 `rollback_cmd` 为空",
    "SERVICE_SHUTTING_DOWN": "服务正在停机",
    "SETTING_READ_ONLY": "该配置项只能改 config.yaml 并重启",
    "SETTING_UPDATE_FAILED": "写设置失败",
    "STAGE_LIST_FAILED": "读阶段列表失败",
    "TASK_CANCEL_FAILED": "取消任务失败",
    "TOKEN_CREATE_FAILED": "签发 JWT 失败",
    "USER_LIST_FAILED": "读用户列表失败",
    "WEBHOOK_EVENT_LIST_FAILED": "读 webhook 事件列表失败",
    "WEBHOOK_EVENT_NOT_FOUND": "webhook 事件 id 不存在",
    "WEB_UI_FILE_NOT_FOUND": "内嵌前端里没有这个文件",
    "WEB_UI_UNAVAILABLE": "内嵌前端不可用（构建产物没打进二进制）",
}


def read(path):
    with open(path, "r", encoding="utf-8") as handle:
        return handle.read()


def apierr_codes():
    """Return the codes in internal/apierr, in the order the package lists them."""
    codes = []
    for line in read(APierr_SOURCE).splitlines():
        match = CONST_PATTERN.match(line)
        if match:
            codes.append(match.group(1))
    return codes


def handler_statuses():
    """Map every code the server answers with to the status it is answered with."""
    statuses = {}
    known = set(apierr_codes())
    for root, dirs, files in os.walk(os.path.join(REPO_ROOT, "internal")):
        dirs[:] = [d for d in dirs if d != "apierr"]
        for name in files:
            if not name.endswith(".go") or name.endswith("_test.go"):
                continue
            source = read(os.path.join(root, name))
            # A code written as a literal would bypass the table, so it is a
            # hard error rather than a code the table silently omits.
            literals = LITERAL_ERROR_PATTERN.findall(source)
            if literals:
                raise SystemExit(
                    "these error codes are written as string literals instead of "
                    "referring to internal/apierr:\n  "
                    + "\n  ".join(sorted(set(literals)))
                    + "\nReplace them with the matching apierr constant."
                )
            for match in ERROR_PATTERN.finditer(source):
                named, numeric, code = match.groups()
                if code not in known:
                    raise SystemExit(
                        f"{os.path.join(root, name)} refers to apierr.{code}, "
                        "which is not defined in internal/apierr/apierr.go"
                    )
                if named:
                    status = HTTP_STATUS.get(named)
                    if status is None:
                        raise SystemExit(f"unknown HTTP status http.{named}")
                else:
                    status = int(numeric)
                statuses.setdefault(code, set()).add(status)
    return statuses


def build_section(codes, statuses):
    """Build the markdown section that replaces the hand-written table."""
    missing_status = [c for c in codes if c not in statuses]
    if missing_status:
        raise SystemExit(
            "these codes are defined in internal/apierr but no handler answers "
            "with them, so their HTTP status is unknown:\n  "
            + "\n  ".join(missing_status)
        )
    missing_prose = [c for c in codes if c not in DESCRIPTIONS]
    if missing_prose:
        raise SystemExit(
            "these codes have no description in scripts/gen-error-codes.py:\n  "
            + "\n  ".join(missing_prose)
        )
    stale_prose = sorted(set(DESCRIPTIONS) - set(codes))
    if stale_prose:
        raise SystemExit(
            "these descriptions do not match any code in internal/apierr:\n  "
            + "\n  ".join(stale_prose)
        )

    lines = [
        SECTION_HEADING,
        "",
        "本表由 `scripts/gen-error-codes.py` 从 `internal/apierr` 生成：码与 HTTP 状态",
        "都来自代码，含义是人工写的。改了错误码就重跑一次脚本，别手改这张表。",
        "",
        "| 码 | HTTP | 含义与处理 |",
        "| --- | --- | --- |",
    ]
    for code in codes:
        http = "/".join(str(s) for s in sorted(statuses[code]))
        lines.append(f"| `{code}` | {http} | {DESCRIPTIONS[code]} |")
    lines.append("")
    return "\n".join(lines)


def splice(document, section):
    """Return the document with the generated section put in place."""
    lines = document.split("\n")
    try:
        start = next(i for i, line in enumerate(lines) if line.strip() == SECTION_HEADING)
    except StopIteration:
        raise SystemExit(f"{ENDPOINTS_DOC} has no {SECTION_HEADING!r} heading")
    end = start + 1
    while end < len(lines) and not lines[end].startswith("## "):
        end += 1
    replacement = section.rstrip("\n").split("\n")
    return "\n".join(lines[:start] + replacement + [""] + lines[end:])


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument(
        "--check",
        action="store_true",
        help="do not write; exit non-zero if the table in the document is stale",
    )
    args = parser.parse_args()

    codes = apierr_codes()
    if not codes:
        raise SystemExit(f"no error codes found in {APierr_SOURCE}")
    section = build_section(codes, handler_statuses())
    document = read(ENDPOINTS_DOC)
    updated = splice(document, section)

    if args.check:
        if updated != document:
            print(
                "the error code table in "
                f"{os.path.relpath(ENDPOINTS_DOC, REPO_ROOT)} is stale; "
                "run: python3 scripts/gen-error-codes.py"
            )
            return 1
        print(f"error code table is up to date ({len(codes)} codes)")
        return 0

    if updated != document:
        with open(ENDPOINTS_DOC, "w", encoding="utf-8") as handle:
            handle.write(updated)
        print(f"wrote {len(codes)} error codes to {os.path.relpath(ENDPOINTS_DOC, REPO_ROOT)}")
    else:
        print(f"error code table already up to date ({len(codes)} codes)")
    return 0


if __name__ == "__main__":
    sys.exit(main())
