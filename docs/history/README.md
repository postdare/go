# 历史文档

这个目录放**已经做完的历史规划记录**。它们记录的是「当时为什么这么改」，
**不是**「今天代码该长什么样」。

## 这些文档是什么

| 文件 | 内容 | 时间 |
|------|------|------|
| [plan-1.md](plan-1.md) | 轻量化交付改造:SQLite 做默认数据库、`go:embed` 单二进制、首启安全初始化 | 2026-07 |
| [plan-2.md](plan-2.md) | Plan 1 收尾修复 + 仓库结构重构(module 提根、cmd 合并、大文件拆分) | 2026-07 |

每个文件开头都有一行**存档声明**,说明它描述的结构已不存在。

## 它们描述的结构已经不存在

这两份计划里的目录结构早已改掉:

| 计划里写的 | 今天实际是 |
|-----------|-----------|
| `backend/`(Go module 根) | 仓库根就是 Go module 根 |
| `backend/cmd/server`、`backend/cmd/mcp-server` | 仓库根 `main.go`,子命令 `serve` / `mcp` / `version` |
| `backend/cmd/copydb` | 已删除(一次性 MySQL→SQLite 迁移工具) |
| `backend/internal/` | `internal/` |
| `backend/migrations/`(SQL 迁移脚本) | 已删除;schema 由 `AutoMigrate` 建 |
| `frontend/` | `web/` |
| `backend/internal/webui/dist` | `internal/webui/dist`(由 `web/dist` 拷贝而来) |

## 请勿把它们当作现行规范

这两份文件里的路径、命令和文件清单**都是当时的快照**,照着做会出错:

- `cd backend && go run ./cmd/server` → 今天是仓库根 `go run . serve`
- `postdare-go copydb` → 已经没有这个子命令了
- `ls cmd/` → 没有 `cmd/` 目录了

要了解**现在**的结构,看这两处:

- 仓库根目录的 [`AGENTS.md`](../../AGENTS.md) —— 布局、约定、验证命令的权威来源
- [`docs/`](../) 下的其余文档 —— `rest-api.md`、`mcp.md`、`webhooks.md`、`deployment.md`
  描述的是当前的接口与部署方式

## 存档时核实过的事

两份文件末尾各有一份**逐条核实的验收清单现状**表(存档于 2026-11-28),
写明每个 PR / Step 到底做完没有:

- `plan-1.md`:PR 1–3 **全部完成**(每一条能实测的都实测了)。
- `plan-2.md`:Step 0–3 **全部完成**;Step 4(包重命名归拢)**按原计划保留、未执行**。

保留这份核实结果,是为了让「没做的事」也留在记录里 —— 一份只写完成项的档案
会让人以为每件事都做完了。
