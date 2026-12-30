# 交接协议（跨会话 / 跨 Agent）

目的：任何新会话在不读旧对话的情况下，只凭仓库就能判断「现在做到哪一步、下一步做什么、怎么验证」。

## 唯一真源

| 内容 | 位置 |
| --- | --- |
| 状态 / 进度 / WIP | `docs/00-status.md`（「当前工作单元」「验证记录」「下一步」） |
| 计划 / 任务清单 | `docs/02-ctf-plan.md`（勾选式任务清单） |
| 当前离线改动 | `make diff`（`src/artex` 对 `upstream/…/source`） |
| 决策 | `docs/adr/` |
| 构建 / 运行 / 验证命令 | `docs/03-runbook.md`、`Makefile` |

> 本工作区按约定不自动 commit；「改了什么」以 `make diff` 对照上游基线为准，不依赖 git diff。

## 停止前检查清单（5 分钟）

- [ ] `docs/00-status.md`「当前工作单元」：状态改为 `进行中`；写清任务 ID、目标 / 验收、进度（已完成 / 进行中 / 未开始）、已修改文件、验证结果、阻塞、接手第一步。
- [ ] `docs/02-ctf-plan.md`：已完成任务勾选；确认下一个未勾选项。
- [ ] 新决策（选型 / 边界 / 取舍）写一条 `docs/adr/NNNN-*.md`。
- [ ] `make verify` 通过；失败则把失败项写进「验证记录」。
- [ ] `make diff` 与 WIP 描述一致；有未登记的改动要写清原因。
- [ ] `make status` 输出能自洽反映上述状态。
- [ ] 默认不 commit；如需提交，由操作者明确指示。

## 新会话接手顺序

1. AGENTS.md（DSH 自动加载）→ 按「先读」打开 `docs/00-status.md`。
2. `make status`：版本 / 环境 / 与上游差异 / 当前 WIP / 下一步。
3. `make diff`：确认改动范围。
4. `make verify`：确认工作区没有漂移。
5. 按 `docs/00-status.md`「当前工作单元 → 接手第一步」继续；没有 WIP 时按「下一步」选第一项。
6. 开工第一步：把「当前工作单元」状态改成 `进行中` 再动手。

## 当前工作单元填写示例

```md
> 状态：**进行中** · 最后更新：2026-12-30 17:30

| 字段 | 内容 |
| --- | --- |
| 任务 | M2.2 新增 `submit_flag` 工具 |
| 里程碑 | M2 任务模型 |
| 目标 / 验收 | worker 可在任务内调用 submit_flag，flag 入库、可经 list_flags 查询 |
| 进度 | 已完成 flags 表与迁移；进行中工具 handler；未开始 tools 种子与 agent 绑定 |
| 已修改文件 | `src/artex/db/schema.sql`、`src/artex/agent/tools.go`（`make diff` 可复核） |
| 验证 | `make build` 通过；`make test` 未运行 |
| 阻塞 / 风险 | 无 |
| 接手第一步 | 在 `src/artex/agent/tools_insert.go` 的 WorkerTools 里加入 submitFlag()，然后补 tools 种子与绑定 |
```

## 上下文丢失时的恢复

- 不依赖对话：所有状态在 `docs/00-status.md`；改动范围看 `make diff`。
- 若 `src/artex` 被改坏：`make bootstrap FORCE=1` 回到上游基线（会丢弃全部 src 改动；先看 diff 确认不保留）。
- 不确定改了什么：`make diff`；不要凭记忆改文件。

## 反例（不要做）

- 只把进度留在对话里。
- 改了 `src/artex` 但不更新 WIP，或 `make diff` 无法解释改动。
- 在 `upstream/` 上改文件。
- 把 `.env` / `config.json` / `jwt.key` 等本地密钥写进文档或提交。
