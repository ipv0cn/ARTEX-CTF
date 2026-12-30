# 项目状态

> 更新：2026-12-30 · 维护规则：每完成一步就更新「当前工作单元 / 阶段 / 下一步 / 验证记录」。

## 当前工作单元（WIP）

> 状态：**实现完成，待操作者验收**（无进行中的代码改动）· 最后更新：2026-12-30
> 交接规则见 `docs/04-handoff.md`；停止前按该清单填写本节。

| 字段 | 内容 |
| --- | --- |
| 任务 | CTF 解题 Agent 实施（docs/11 P1–P8） |
| 里程碑 | 实现完成 / 验收 |
| 目标 / 验收 | 按 docs/11 全面落地；构建、测试、冒烟通过；真实 LLM 题待操作者验收 |
| 进度 | P1–P8 已完成；全量测试、构建、前端构建、smoke 通过 |
| 已修改文件 | `src/artex`：DB/CTF 表与 store、server CTF API/硬停止/沙箱接线、Agent 提示词/技能/chainskel/sandbox、前端 `/ctf`；脚本 run-local；文档 docs/05–11、ADR 0002；明细见 `make diff` 与 docs/11 |
| 验证 | 见「验证记录」；`make verify` 通过 |
| 阻塞 / 风险 | 无硬阻塞；已知限制与真实 LLM 验收见下 |
| 接手第一步 | 读本文件 + `docs/11-implementation-plan.md` §11；打开 `http://127.0.0.1:8787/ctf` 验收；配置 LLM 后做真实题 |

## 目标

把 ARTEX 0.4.8 改造成专精 CTF 解题的 Agent：输入题面 / 附件 / 靶场，产出可校验 flag，全过程留痕。

## 阶段

- [x] 阶段 0 — 源码与资产调研（2026-12-30）
- [x] 阶段 1 — 工作区工程化（2026-12-30）
- [x] 阶段 1.1 — 目录二次重构（2026-12-30）
- [x] 阶段 2 — 环境就绪 + 编译测试通过（2026-12-30）
- [x] 调研 — CTF agent 可复用资产与技术调研（docs/06）
- [x] 设计 — CTF 解题架构 v0.3（docs/07）+ 硬停止（docs/08）+ 题目管理（docs/09）+ UI 确定版（docs/10）+ 实施改动方案（docs/11）
- [x] 阶段 3 — CTF 任务模型 / flag / 提示词 / 技能 / 沙箱 / API / 前端实现
- [x] 阶段 4 — 自动验收（单元 / 集成 / mock 硬停止 / 构建 / smoke）
- [x] 阶段 5 — 前端与打包收尾（dist 同步、二进制构建、smoke）
- [ ] 真实 LLM 端到端验收（web / pwn / rev / crypto / misc 各 1 题；需操作者配置 LLM）

## 已核实事实（2026-12-30）

- 上游源码 808 个 `.go` / 201,564 行（不含 `_reverse`）；PostgreSQL 67 张表（`db/schema.sql`）
- 本机环境：Go 1.27.0（`~/.local/go`，`~/.local/bin/go` 软链）；用户态 PostgreSQL 18 运行于 127.0.0.1:5433（数据 `run/pgdata`，库 `artex_ctf` / `artex_ctf_test`）；Node 24.24.0 / pnpm 12.26.0；Python 3.14.10
- 本地 `.env` 已生成（不入库）：`ARTEX_PG_DSN`、`ARTEX_PG_PASSWORD`、`ARTEX_USER` / `ARTEX_PASS`（管理员已初始化）
- 当前实现：CTF 4 张表（challenges/files/flags/submissions）+ tasks 的 `challenge_id/attempt_no/terminal_reason`；Challenge/Attempt 分离；一题一活跃（advisory lock）；flag 只存 SHA-256；`submit_flag` → `CompleteTaskOnFlag` 硬停止；同题其它 attempt 停止；unverified 人工确认；attempt 停止/重试；CTF prompts + 12 个 ctf 技能 + chainskel 5 新类别；bwrap 沙箱（MainAgent/Worker/Planner 接入，fail-closed）；`/ctf` 题单/工作台/题库管理/新建编辑；旧渗透页面保留但默认隐藏
- 默认工具收口：worker/planner/mainagent 不再默认绑定 session/tunnel/c2/credential/reverse/stage/traffic/vps 等渗透工具；`submit_flag` 绑 worker/planner/mainagent；`list_challenge_files` 绑 worker/planner
- 站点标题：`ARTEX — CTF 解题工作台`；`run/skills` 为组合目录（77 项，含 12 个 CTF 技能）
- 当前构建 `build/artex` 约 78MB（BYPASS=1，版本 `0.4.8-ctf.1`，内嵌前端 dist）；运行于 `127.0.0.1:8787`，`make smoke` 通过
- `make test` 需 `ARTEX_PG_DSN` 指向 `artex_ctf_test`（否则测试拒绝运行）；`scripts/test.sh` 只注入 releaseBypass ldflags，不自动改 DSN
- 基线修复（环境阶段）：`session/shelltpl/php_enc.php.tpl`（PHP `$` 前缀）、`traffic/auth_test.go`（目录权限检查 `.`）

### 已知限制（验收时知悉）

- 真实 LLM 端到端未跑（当前 `llm_configured=false`）；自动测试用 mock/单元/集成覆盖硬停止与 API。
- MCP 工具未做 bwrap 逐工具隔离（沙箱无网时 WebFetch/WebSearch 已关闭；MCP 为主机侧工具）。
- 一题一活跃使用进程内 keyed mutex + PostgreSQL advisory lock；未做多实例真实并发集成测试。
- mainagent 的 `add_intent`/`set_goals` 在 CTF 终态时由服务端阻止复活并以 activity 提示，但工具返回值仍是成功文案（未改 ToolSet 回调签名）。
- **预期 flag 可选**：第一次见到的赛题/未知 flag 留空即可；无预期 flag 时 Agent 提交候选 → unverified → 工作台人工确认。平台 API 自动校验（CTFd/GZCTF）尚未接入。
- 静态导出下 challenge id > 200 走 `/ctf/challenges/view?id=<id>` 兜底路由；1..200 用规范动态路由。
- 导入 v1 仅支持 `challenge.yml` / `challenge.json` + multipart 附件（不支持 zip；UI 已移除 zip 宣称）。
- 平台校验 API（CTFd/GZCTF）v1 未接；无预期 flag 走人工确认。
- 沙箱构造失败时 attempt 仍会创建，但 shell/文件工具 fail-closed 被拦；修复题目后可新建 attempt。
- 既有测试 `TestTaskProxyLifecycle` 偶发端口竞态（单独/复跑通过，与本轮改动无关）。

## 下一步（按序）

0. **操作者验收**：打开 `http://127.0.0.1:8787/ctf`，确认题单/工作台/题库管理/新建/仪表盘；用已有账号登录（见 `.env`）。
1. **真实 LLM 验收**：在系统配置中配置 LLM profile；建 1 道题（附件；预期 flag 可选，未知 flag 可留空）→ 开始解题 → 确认 worker/planner 在沙箱内执行、submit_flag accepted 后任务立即停止且无新活动；按 web/pwn/rev/crypto/misc 各一题扩展。
2. 如遇缺口：按 docs/11 §7 的验收项定位；硬停止/API/沙箱回归用 `cd src/artex && ARTEX_PG_DSN=…artex_ctf_test go test ./server ./db ./agent`。
3. 后续可选：MCP 沙箱化、zip 导入、跨进程并发集成测试、mainagent 工具返回文案修正。

## 验证记录

| 日期 | 命令 | 结果 |
| --- | --- | --- |
| 2026-12-30 | `make verify` | 通过（结构/语法/配置/版本/上游资产/校验和/工作副本/文档链接/git 忽略/交接结构） |
| 2026-12-30 | `make test`（`ARTEX_PG_DSN=…/artex_ctf_test`） | EXIT 0；agent/db/server 等全部 ok（含 CTF 硬停止、attempt、工具收口、沙箱测试） |
| 2026-12-30 | `go build ./...` | 通过 |
| 2026-12-30 | `scripts/build.sh --frontend --bypass` | 通过；pnpm build:static 445 页；dist 同步；build/artex 约 78MB |
| 2026-12-30 | `make run` + `make smoke` | 通过（health/auth/login/stats/tasks） |
| 2026-12-30 | CTF API 冒烟 | `GET /api/ctf/challenges`、`GET /api/ctf/overview` 正常；创建 draft → 读取 → 删除成功；响应不含预期 flag/hash |
| 2026-12-30 | 工具绑定检查 | `session_exec=[exploit,cloud,avevasion,pentest]`；`submit_flag=[worker,planner,mainagent]`；`list_challenge_files=[worker,planner]` |
| 2026-12-30 | `/ctf` 页面 title | `ARTEX — CTF 解题工作台` |
| 2026-12-31 | 预期 flag 可选项修复 | 前端不再阻塞“必须设置预期 flag”；无 flag 可保存草稿/开始解题；后端测试 `TestCTFReadyWithoutExpectedFlagsAllowed` / `TestCTFNoExpectedFlagEndToEndVerifyFlow` 通过；构建/重启/smoke 通过 |
| 2026-12-31 | 工作台两栏底部对齐 | 外层 `xl:items-stretch`，左右列 `xl:h-full`；Tabs 卡与尝试历史卡加 `xl:mt-auto`，使左侧任务树/对话卡底部与右侧尝试历史底部对齐（不拉伸卡片内容）；tsc/build:static、dist 同步、二进制重启、smoke 通过 |
| 2026-12-31 | Flag 一键复制 + 侧栏宽度/排版 | Flag 面板 accepted flag 与提交历史增加复制按钮（复制后按钮变「已复制」并 toast「已复制 flag」）；提交历史改为两行排版、减少挤压；工作台侧栏宽度调为 `minmax(360px,420px)`；tsc/build:static、dist 同步、二进制重启、smoke 通过；浏览器实测 2 个复制按钮、点击成功 |
| 2026-12-31 | 工作台卡片布局重排 | 改为宽主栏（题目信息 + 任务树/对话/报告 Tabs）+ 窄侧栏（当前尝试/留言 → Flag → 尝试历史）；`xl:grid-cols-[minmax(0,1fr)_minmax(320px,380px)]`；小屏 order 题目信息→当前尝试→Flag→尝试历史→Tabs；Tabs 仍 520px 内滚、留言框 96px；tsc/build:static、dist 同步、二进制重启、smoke 通过 |
| 2026-12-31 | 工作台留言框固定高度 | `给 Agent 留言` Textarea 固定 96px，超出内容在框内滚动（实测 scrollHeight=1616、clientHeight=94、overflow-y=auto）；tsc/build:static、dist 同步、二进制重启、smoke 通过 |
| 2026-12-31 | 会话主界面题目卡片 + 题目隔离 | `/chat` 默认显示题目卡片（非 archived）；点击卡片进入 `?ctfChallenge=` 隔离视图：仅列该题 attempt 与该题专家会话（按 task_id 关联），点击 attempt 只显示该 task Transcript，点击专家只显示该 ChatView；`?ctfTask=` 直达并解析题目；`?chats=1` 保留普通对话；不显示全局 Agent 分组；tsc/build:static、dist 同步、二进制重启、smoke 通过；浏览器实测 WriteShell 仅显示 1 attempt + 3 专家 |
| 2026-12-31 | 工作台 Tab 切页滚动修复 | 任务树/对话/报告 TabsContent 固定高度 + 受控 Tabs 恢复 scrollY；**后续修复：TabsContent 被 `flex-1` 覆盖导致 h-[520px] 失效，现加 `flex-none` + max-h；实测对话面板 520px、Viewport 502px、scrollHeight 1498px，滚动在框内**；tsc/build:static、dist 同步、二进制重启、smoke 通过 |
| 2026-12-31 | 侧栏高亮修复 | `/ctf` 只亮题单；`/ctf/challenges/...` 题单；`/ctf/manage` 只亮题库管理；`/ctf/new` 只亮新建；tsc/build:static 通过；重新构建 dist/二进制，smoke 通过 |
| 2026-12-30 | 连续重启两次后的工具绑定检查 | `session_exec/session_read/session_write=[exploit,cloud,avevasion,pentest]`；`generate_webshell=[pentest]`；`tunnel_probe=[pentest]`；`c2_list_sessions=[]`；无 worker/planner/mainagent；`submit_flag=[worker,planner,mainagent]`；`list_challenge_files=[worker,planner]`；`make smoke` 通过 |
| 2026-12-30 | `make verify`（最终） | 通过 |
| 2026-12-30 | 独立审查 review-audit | 已修复 P0/P1；已知限制见上 |

## 变更日志

- 2026-12-30：工作区建立 / 环境就绪 / 调研 / 设计（docs/05–11）
- 2026-12-30：**实施完成**：CTF DB/API、硬停止、attempt 生命周期、CTF 提示词、12 技能、chainskel、bwrap 沙箱、`/ctf` 前端；全量测试/构建/smoke 通过
