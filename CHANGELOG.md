# Changelog

版本号格式：`<上游基线>-ctf.<迭代>`。本文件只记录工作区与本项目的变更；上游 ARTEX 的变更见其自身 CHANGELOG。

## [0.4.8-ctf.1] — 2026-12-30

### Added
- CTF 数据模型：`ctf_challenges` / `ctf_challenge_files` / `ctf_challenge_flags` / `ctf_flag_submissions`；tasks 增 `challenge_id` / `attempt_no` / `terminal_reason`
- CTF API：challenge CRUD/列表/详情、附件上传下载删除、challenge.yml/json 导入、attempts 开始/列表/停止、submissions/人工确认、overview、`submit_flag`/`list_challenge_files` host tool
- 硬停止：`submit_flag` accepted → `Engine.CompleteTaskOnFlag`（CAS done + terminal_reason + cancelExec + cancelTaskRuntime + activity）；同题其它 attempt 停止；CTF 完成只认 challenge.solved_at；终态禁止复活
- Attempt 生命周期：一题一活跃（keyed mutex + PostgreSQL advisory lock）、goal seed、stop/retry、已解拒绝新 attempt
- Agent：CTF prompts（goals/planner/worker/mainagent）；12 个 ctf 技能（MIT）；chainskel 新增 crypto/misc/forensics/osint/ai；默认工具/技能收口；MainAgent/Worker/Planner sandbox 接入（bwrap，fail-closed）
- 前端：`/ctf` 题单、题目工作台、题库管理、新建/编辑；新 `components/ctf/*`；CTF 仪表盘；侧栏重排与旧渗透页折叠保留；站点标题改为 CTF 解题工作台
- 测试：CTF DB/API/硬停止/attempt/工具收口/启动顺序/沙箱/prompt；含 mock LLM 无新 planner/LLM 断言

### Changed
- 默认工具收口：worker/planner/mainagent 不再默认绑定 session/tunnel/c2/credential/reverse/stage/traffic/vps 等渗透工具（代码/工具行保留，可手动开启）
- `make test` 需 `ARTEX_PG_DSN` 指向 `artex_ctf_test`；`docs/11` 为实施依据；`docs/00-status.md` 更新为“实现完成，待验收”

### Known limitations
- 真实 LLM 端到端待操作者配置后验收
- MCP 未做 bwrap 逐工具隔离（无网时 WebFetch/WebSearch 已关闭）
- 一题一活跃未做多实例真实并发集成测试
- `state=ready` 后端允许无预期 flag（unverified 流程）；导入不支持 zip
- 静态导出下 challenge id > 200 走 `/ctf/challenges/view?id=...` 兜底路由

## [0.4.8-ctf.0] — 2026-12-30

### Added
- 工作区布局：`upstream/`（只读上游发布包）、`src/artex/`（可编辑工作副本）、`docs/`、`scripts/`、`config/`、`build/`、`run/`
- 脚本：`bootstrap-src.sh`、`check-env.sh`、`verify-workspace.sh`、`build.sh`、`test.sh`、`status.sh`、`diff-upstream.sh`、`run-local.sh`、`smoke.sh`
- Makefile 目标：bootstrap / check-env / pg-init / pg-start / pg-stop / pg-status / verify / status / diff / build / build-frontend / test / run / smoke
- 文档：`docs/README.md`（索引）、00-status、01-architecture、02-ctf-plan、03-runbook、04-handoff、05-ctf-design、06-reuse-research、07-lean-architecture、ADR 0001
- 交接机制：`docs/00-status.md`「当前工作单元」、`docs/02-ctf-plan.md` 任务清单、`make status` / `make diff`
- `VERSION`、`CHANGELOG.md`、`.env.example`、`upstream/README.md`、`upstream/SHA256SUMS`

### Changed
- 上游发布包与归档移入 `upstream/`；说明文档改为语义化文件名（00-status / 01-architecture / 02-ctf-plan / 03-runbook）
- 构建默认读取 `src/artex/`；运行目录通过符号链接引用上游 runtime 资产

### Fixed
- 环境阶段基线修复（src/artex）：
  - `session/shelltpl/php_enc.php.tpl`：V* 变量占位符补 PHP `$` 前缀（生成马体 `php -l` 通过）
  - `traffic/auth_test.go`：目录权限检查用 `.`（原把绝对路径 `dir` 当子目录）

### Environment
- 本地安装 Go 1.27.0（~/.local/go）；用户态 PostgreSQL 18（127.0.0.1:5433，run/pgdata）；`.env` 不入库
- `build/artex`（BYPASS=1、0.4.8-ctf.0）构建成功；`make run` + `make smoke` 通过；`make test` 全绿

### Research & Design
- `docs/06-reuse-research.md`：EnIGMA / D-CIPHER / CTFAgent / STRIATUM-CTF、NYU CTF Bench / Cybench / CTF-Dojo 等基准、许可证、MCP/沙箱/技能清单；精简架构证据（mini-swe-agent、Agentless、CTF Second Look、MAS 成本）；比赛系统调研（verialabs/ctf-agent、ctf-daemon）
- `docs/07-lean-architecture.md`：CTF 比赛架构 v0.2（保留 planner/worker + 任务树；删渗透子系统；补比赛层/flag）；待操作者确认
- `docs/05-ctf-design.md`：早期功能草案，仅作参考
- `docs/adr/0002-keep-artex-architecture.md`：保留 ARTEX 整体架构与 Agent 设计；精简 = CTF 默认收口，不删除架构
- `docs/07-lean-architecture.md` v0.3：目标收敛为「专精于 CTF 解题的 Agent」；赛事/平台层后置
- `docs/08-hard-stop-and-ui.md`：flag accepted 即停（代码强制；CompleteTaskOnFlag + AbortFlagAccepted）；前端 UI 方案（题单/详情/Flag 面板/侧栏）
- `docs/09-challenge-management.md`：题目管理深度调研（CTFd/GZCTF/ctfcli/NYU/Cybench/CTF-Dojo/比赛 agent）；Challenge/Attempt 分离模型；题单/工作台/题库管理 UI 设计
- `docs/10-ui-redesign.md`：前端 UI 改造确定版（/ctf 题单/工作台/题库管理/新建；任务下发 UI 流程；状态映射；组件/API/验收）
- `docs/11-implementation-plan.md`：实施改动方案（确认清单 A1–A22；DB/后端/Agent/前端文件级清单；测试/阶段/风险）

### Unchanged
- 未改动 `upstream/` 与 runtime 资产；src/artex 仅上述两处基线修复
