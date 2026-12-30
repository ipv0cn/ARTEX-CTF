# 04a — `web/` 面板审阅笔记

> 审阅范围：`/data/ARTEX-CTF/web/`（Next.js 面板，约 438 文件）
> 只读审阅；唯一写入本文件。审阅人：r-web（task-9）

## 1. 一句话总述

`web/` 是 ARTEX 的 **Next.js 16（React 19、App Router）单页管理面板**：用 `NEXT_EXPORT=1 next build` 静态导出到 `web/out`，再经 `NEXT_EXPORT` 产物复制到 `server/webui/dist`，由 Go 以 `-tags embedui` 通过 `//go:embed all:webui/dist` 内嵌（`server/webui_embed.go:18`）并由 `webuiHandler` 提供；面板本身不实现业务逻辑，所有数据经 `/api/*`（开发期由 Next rewrite 反代到 Go :8787，生产由 Go 直接服务）调后端，UI 侧重状态编排、流式展示与证据审阅。

## 2. 页面/路由簇与组件簇

| 簇名 | 作用 | 代表性文件 | 是否 CTF 核心 |
| --- | --- | --- | --- |
| 认证 `(auth)` | 登录 / 首次初始化（setup）；登录用户名硬编码 `ARTEX` | `web/src/app/(auth)/login/page.tsx`、`setup/page.tsx` | 是（认证必须保留） |
| 主壳 `(main)` | 侧边栏、搜索、公司(company)切换、target-gate 状态横幅 | `web/src/app/(main)/layout.tsx`、`_components/sidebar/*` | 是 |
| Dashboard | 总览统计、token 图表、活动流 | `web/src/app/(main)/dashboard/page.tsx` | 部分 |
| Chat | 与 agent 对话、@ 提及、附件上传、会话列表、side-questions | `web/src/app/(main)/chat/page.tsx` | 是 |
| Tasks | 任务列表/分类/模板/归档概览、创建任务、并发与 worker 内存配置 | `web/src/app/(main)/function/tasks/page.tsx` | 是 |
| Task Detail | 单任务多标签：概览/assets/凭证/sessions/findings/graph/coverage/retest/intercept/broadcast/report | `web/src/app/(main)/function/tasks/detail/page.tsx`、`_tabs/*` | 是 |
| Findings | finding 列表、资产树、详情（POC、证据、retest、traffic 关联）、批量操作 | `web/src/app/(main)/function/findings/page.tsx`、`detail/page.tsx` | 是 |
| Assets | 资产列表/筛选 | `web/src/app/(main)/function/assets/page.tsx` | 是 |
| Traffic | 流量列表、详情、回放、流式消息、tamper hooks、导出 HAR | `web/src/app/(main)/function/traffic/page.tsx`、`_components/*` | 是 |
| Browser | 共享浏览器控制（start/status/control/input + SSE） | `web/src/app/(main)/function/browser/page.tsx` | 部分（CTF 可选） |
| Commands | 工具执行记录（命令审计） | `web/src/app/(main)/function/commands/page.tsx` | 是 |
| Workspace | 任务工作区文件浏览/预览/上传下载 | `web/src/app/(main)/function/workspace/page.tsx` | 是 |
| LLM Records | LLM 调用录制审阅 | `web/src/app/(main)/function/llm-records/page.tsx` | 部分（调试/审计） |
| Sync | ScopeSentry 资产同步 | `web/src/app/(main)/function/sync/page.tsx` | 否（外部系统集成） |
| System / LLM | 模型配置档、模型目录、重试策略、池状态 | `web/src/app/(main)/system/llm/page.tsx` | 是（需要模型接入） |
| System / Agents | 自定义 agent、版本、触发器 | `web/src/app/(main)/system/agents/page.tsx` | 是 |
| System / Skills | 技能启用/上传/可见性 | `web/src/app/(main)/system/skills/page.tsx` | 是 |
| System / Tools | 内置/自定义工具、编辑器、连通测试 | `web/src/app/(main)/system/tools/page.tsx` | 是 |
| System / MCP | MCP 服务器与工具配置 | `web/src/app/(main)/system/mcp/page.tsx` | 部分 |
| System / Intercept | 拦截规则、审批记录、资产拦截、judge 配置 | `web/src/app/(main)/system/intercept/page.tsx`、`approvals/page.tsx`、`assets/page.tsx` | 是（安全边界，不可删） |
| System / Notify | 通知渠道、投递记录 | `web/src/app/(main)/system/notify/page.tsx` | 否（CTF 可精简） |
| System / Chat Bridge | IM 机器人桥接状态 | `web/src/app/(main)/system/chat-bridge/page.tsx` | 否（CTF 可精简） |
| System / Logs | 实时日志（SSE） | `web/src/app/(main)/system/logs/page.tsx` | 部分 |
| System / Settings | 代理池、噪声配置、SSRF 验证等系统设置 | `web/src/app/(main)/system/settings/page.tsx` | 是（安全设置不可删） |
| 通用组件 | 证据查看、POC、审批卡、图（G6/xyflow）、markdown、ui 基础件（shadcn 风格） | `web/src/components/*`、`components/ui/*` | 是 |
| mock 模式 | NEXT_PUBLIC_MOCK=1 时的全前端演示数据/处理器 | `web/src/lib/mock/*` | 否（可删） |

状态管理：
- `web/src/stores/` 只有 3 个真正 store：`company-store.ts`（当前选中公司，持久化 `artex-active-company`）、`preferences-store.ts` + `preferences-provider.tsx`（主题/字体/布局偏好）。
- 页面内状态一律用 **`useReducer` + `_state/*.reducer.ts`**（与页面同目录，配套 `.test.mjs` 单测），再加 React Query（`lib/query/*`）做服务端数据缓存。没有全局业务 store。

## 3. 关键入口文件

- `web/src/app/layout.tsx` — 根布局（主题/偏好/方向 Provider）。
- `web/src/app/(main)/layout.tsx` — 主壳（侧边栏 + main content）；`:32-48` 为客户端 auth gate（无 token 跳 `/login`，确认前不渲染受保护 UI，并处理 cookie/localStorage 不一致）。
- `web/src/proxy.ts:6` — Next 路由守卫 middleware（检查 `artex_token` cookie 是否存在；`NEXT_PUBLIC_MOCK=1` 时放行；未登录跳 `/login`，已登录访问 auth 页跳 `/function/tasks`）。仅检查存在性；**静态导出（`output: "export"`）下 middleware 不生效**，实际由 `(main)/layout.tsx` 的客户端 auth gate 代替。
- `web/src/lib/api-fetch.ts:34` — 所有 API 请求统一入口：拼 `/api` 前缀 + `Authorization: Bearer` + 401 清会话 / 403 抛 ForbiddenError。
- `web/src/lib/api.ts` — 后端 API 客户端集合（1937 行，按域分组）；`:266` `openSSE`。
- `web/src/lib/sse.ts` — fetch 版 SSE 解析器（避免 EventSource 无法带 Authorization）；`web/src/lib/api.ts:266` `openSSE`。
- `web/src/lib/auth.ts` — token 存取（localStorage `artex_token`；cookie 只放标记 `=1`，不放真 token）、JWT 仅解码 payload 用于展示（不验签）。
- `web/src/lib/types.ts` — 前后端领域类型定义。
- `web/src/lib/query/*` — React Query 客户端/keys/fresh-read 等。
- `web/src/navigation/sidebar/sidebar-items.ts:68` — 导航菜单定义（6 组：Overview/Engagements/Evidence/AI & Tools/Guardrails/Administration）。
- `web/src/lib/mock/enabled.ts`、`handler.ts` — mock 模式开关与处理。
- `web/src/config/app-config.ts` — 应用名/版本/标题（版本读 `package.json`）。
- `web/src/i18n/index.ts` — 仅剩的 `t()` 直通占位层（见第 6 节）。
- `web/scripts/` — 纯 Node 单测（auth/sse/replay/polling 等 `.test.mjs`）+ 若干 Playwright/Python 浏览器脚本（`*.py`），非构建产物。

## 4. 前后端契约与 UI 嵌入机制

**API 契约**（全部经 `apiFetch`，路径前缀 `/api`）：
- 认证：`/auth/login`、`/auth/logout`、`/auth/status`（是否已初始化）、`/auth/init`、`/auth/change-password`。
- 任务/发现：`/tasks`、`/tasks-heavy`、`/tasks/control/batch`、`/tasks/category/batch`、`/tasks/archive/batch`、`/task-archives/{delete,restore}/batch`、`/task-categories`、`/task-templates`、`/exploration/findings/*`（bulk-delete/bulk-report-state/bulk-status/retests/active/export）、`/assets`、`/companies`。
- 流量/证据：`/traffic/replay`、`/traffic/stream?exchange&offset&limit&direction`（流式消息）、`/traffic/blob?hash=`、`/traffic/export/har`。
- 工作区/上传：`/workspace/download`、`/workspace/upload`、`/uploads/init`、`/uploads/{id}`、`/chat/upload`。
- 对话：`/conversations`、`/conversations/delete/batch`、`/report`、`/side-questions/*`。
- 浏览器：`/browser/start`、`/browser/status`、`/browser/control`、`/browser/input`。
- 资源与可见性：`/agents`、`/skills`、`/skills/upload`、`/tools`、`/tools/custom`、`/tools/custom/test`、`/mcp`、`/visibility/toggle`、`/visibility/skill/toggle`。
- LLM：`/llm`、`/llm/models`、`/llm/pool`、`/llm/pool/reset`、`/llm/profiles`、`/llm/profiles/active`、`/llm/profiles/reload`、`/llm/policy`、`/llm/retry-policy`、`/llm/test`、`/llm/records/by-model`。
- 审批/拦截：`/intercept/rules`、`/intercept/pending`、`/intercept/pending/count`、`/intercept/pending/batch-decide`、`/intercept/history`、`/intercept/judge`、`/intercept/tool-config`、`/asset-intercept/rules`。
- 系统：`/settings/noise`、`/proxy-pool/*`、`/target-gate/posture`、`/sandbox/worker-memory-profiles`、`/settings/python/detect`、`/notify/*`、`/health`、`/sync/scopesentry/{datasource,status,sync}`、`/exploration/tokens`、`/tokens/daily`、`/tokens/usage`、`/tokens/conversations`。

**SSE 端点**（走 `openSSE`，带 Authorization）：`/api/logs/stream?since=0`（日志页）、`/api/browser/stream`（浏览器）、`/api/side-questions/{id}/events`、以及 sessions-tab 的流（`sessions-tab.tsx:905`）。`/traffic/stream` 为 fetch 流（按 exchange 分页取消息）。

**UI 嵌入 Go 二进制**：
- 构建：`web/package.json` `build:static` = `NEXT_EXPORT=1 next build` → 静态导出到 `web/out`（`next.config.mjs:34` `output: "export"`, `trailingSlash: true`）。
- `Dockerfile:24` 在 `node:22` 阶段跑 `npm run build:static`，`:37` `COPY --from=web /src/web/out ./server/webui/dist`。
- `build.sh:137-140` 同样 `npm run build:static` 后 `rsync` 到 `server/webui/dist`，`:243` `go build -tags embedui`。
- `server/webui_embed.go:1` `//go:build embedui`，`:18` `//go:embed all:webui/dist`（`all:` 前缀用于包含 `_next/` 下划线目录）；`webuiHandler` 按「精确文件 → `<route>/index.html` → `<route>.html` → SPA fallback index.html」解析静态导出。
- `server/webui_stub.go`：无 `embedui` tag 时占位 handler 返回 404 提示。
- `server/webui_embed.go:21` 注释明确：**SPA 本身公开访问（无 JWT），认证由前端和 `/api` 强制**。
- `server/server.go:1675-1690`：`/api/target-gate/posture` 设 `no-store`（不缓存安全状态）；`root.Handle("/api/", api)`（带鉴权）与 `root.HandleFunc("/", webui)`。
- `web/public/` 仅 logo/x-badge 图标；`web/media/dashboard.png` 为文档截图；`web/src/components/ui/` 为 57 个 shadcn 风格基础件。
- `web/next.config.mjs:57` 开发模式把 `/api/:path*` rewrite 到 `AUTOPENTEST_API ?? http://localhost:8787`；`NEXT_PUBLIC_MOCK=1` 时整站 mock、无后端。
- `web/src/app/(auth)/login/page.tsx:66` 登录调用 `api.login("ARTEX", password)`——**用户名硬编码为 `ARTEX`**（账号模型只有密码）。

## 5. 安全边界要点

- 认证凭证：真 token 存 `localStorage`（`artex_token`），通过 `Authorization: Bearer` 发送；cookie 只写标记 `=1` 供 `proxy.ts` 路由守卫判断"是否存在"，注释明确避免浏览器自动携带凭证（`auth.ts`）。生产环境由 Go 服务返回 SPA，Next `proxy.ts` 仅在 dev/非导出模式生效，静态导出后路由守卫是纯前端行为。
- 401 统一触发 `clearSession()`（清 localStorage + cookie 并跳 `/login`）；403 抛 `ForbiddenError` 供页面展示。
- SSE 用 fetch + Authorization，避免把 token 放进 URL（`sse.ts:1` 注释）。
- JWT 仅 base64 解码 payload 的 `sub` 当展示用户名，**不验签**（`auth.ts:63`），真正的授权完全依赖后端 `/api`。
- `proxy.ts` 只做"有没有 cookie"的粗粒度重定向；`NEXT_PUBLIC_MOCK=1` 直接放行全部页面。
- `apiFetch` 设置 `redirect: "error"`、`credentials: "same-origin"`。
- 潜在"仅前端把关"点：UI 里大量隐藏/禁用按钮与批量操作提示，但真正的 scope/approval/target-gate 裁决文档与代码均指向后端（`lib/scope-approval.ts`、`lib/approval-presentation.ts`、`target-gate-posture` 只是展示/提交）；**前端不能作为安全边界**，需由 server/ 审阅确认后端确实强制（本笔记只确认 UI 侧未自行放行）。
- 前端 mock 模式（`NEXT_PUBLIC_MOCK=1`）会绕过登录与后端，仅用于演示，生产构建不应设置。

## 6. CTF 视角

- 直接有用：Tasks/任务详情（控制 agent 执行与观察 sessions）、Chat（人机协作与 side question）、Findings（POC/证据/retest）、Traffic（回放、tamper hooks、HAR 导出）、Commands（执行审计）、Workspace（文件读写）、Assets、Intercept/Approvals（强规则与审批记录，属于安全边界不可删）、System/Settings+LLM+Agents+Skills+Tools（配置运行环境）。
- 可精简（CTF 低频）：Notify（通知渠道/投递）、Chat Bridge（IM 桥接）、Sync/ScopeSentry（外部资产同步）、Browser（共享浏览器，视 CTF 题型而定）、LLM Records（调试用录制，可降级隐藏）、Dashboard（统计展示）、mock 模式相关代码与测试。
- 与 `docs/PLAN-ctf-focus.md` 的关系：P2 已完成（删 `docs/i18n/` 与 `web/src/i18n/` 词典机制，Docker-only）。**web/ 在 P3 待办中未被列入移动候选项**（P3 只列根目录的 jepa/ghidra/android/binaryintel/codegraph/extension/chatbridge/notify/deploy/screenshots/Dockerfile）。Notify/ChatBridge 页面属于 `web/` 前端，对应的后端/集成目录在 P3 里被提议移入 `integrations/`——若后端功能移走，这两块前端页面需同步下线或隐藏（值得在 P3 执行时联动）。Panel 构建仍依赖 Dockerfile 中 `web/` 阶段（`Dockerfile:16-37`），P3 若移动 Dockerfile 需保证 compose context 仍能找到 `web/`。
- **i18n 残留结论（核实 `dd9235af`）**：
  - 词典数据与机制**已清干净**：`web/src/i18n/locales/*.json`（9 个语言包）、`web/src/i18n/README*.md`、`web/scripts/check-i18n.mjs`、`web/scripts/i18n-keys.mjs`、`web/scripts/i18n.test.mjs`、`package.json` 的 `test:i18n` 脚本、`layout-controls.tsx` 的语言选择器均已删除（见 `git show --stat dd9235af`：40 文件、-35361 行）。
  - **但 `web/src/i18n/` 目录仍在，残留一个 27 行的 `index.ts` 垫片**：导出 `t(key, vars)`（无词典，原样返回 key 并对 `{name}` 做插值）、`direction: "ltr"`、`intlLocale: "en-US"`，以及设置 `document.documentElement.lang/dir` 的副作用。文件头注释明确说明这是为"未来可重新引入 locale 而保留的调用形状"。
  - 引用面：**全站 100+ 文件的 `import { t } from "@/i18n"` 仍在**（以及 `intlLocale` 用于 `toLocaleString`/`toLocaleDateString`、`direction` 用于 `AppDirectionProvider`/`Radix DirectionProvider`）。`web/src/components/app-direction-provider.tsx` 仍从 `@/i18n` 取 `direction`；`lib/preferences/*` 仍有布局/偏好但无语言项。
  - 结论：**多语言机制已彻底移除，UI 仅英文；但 `t()` 调用点与 `i18n/index.ts` 垫片是有意保留的"空壳"**。若目标是连调用点一起清理，需批量替换 `t("...")` 为字面量并删除 `i18n/` 目录、`AppDirectionProvider` 的 direction 依赖；当前不做也不影响功能。package.json 中已无 i18n 相关脚本（grep 无匹配）。

## 7. 疑问与值得深入的点

1. 已确认 `output: "export"` 下 `web/src/proxy.ts` 失效（`(main)/layout.tsx:31` 注释自述"replaces the Next proxy/middleware that static export disables"），路由守卫完全靠客户端 auth gate + 登录页 `useEffect` + 后端 `/api` 401。仍需确认没有敏感数据被预渲染进静态 HTML（页面多为 `"use client"` + 运行时拉取，表面安全）。
2. `login` 用户名硬编码 `ARTEX`——多用户/多租户是否有需求？`companies` 切换与 JWT sub 的关系需与 server/db 审阅对齐。
3. `lib/mock/*` 体量不小（mock handler + mock data），CTF 版是否保留演示模式（构建时若误设 `NEXT_PUBLIC_MOCK=1` 会绕过认证）。
4. `Task detail` 的 `sessions-tab`、`overview-tab`、`broadcast-tab` 体量很大（>2000 行单文件），值得后续单独看其 SSE/轮询与意图广播逻辑。
5. `tamper-hooks`（流量篡改钩子）与 `intercept` 的关系：UI 提供 dry-run 与 hook 版本管理，需确认后端是否将其纳入强规则审批链（安全边界）。
6. `lib/side-questions.ts` + `use-side-questions.ts` 的 `btw` 命令语义与后端 sidequestion/ 模块的对应。
7. 词条 `t()` 的保留策略：是否值得在后续把 `t()` 垫片直接删掉并内联字符串（清理成本 vs 可读性）。
8. `web/scripts/*` 下大量 `.test.mjs` 是纯 Node 测试（不跑构建），可保留作回归；`test:rtl`/`test:navigation` 等与 RTL/逻辑属性相关，CTF 若不做多语言可降级。
