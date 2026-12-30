# CTF 改造方案（草案）

> 状态：历史计划（M1–M5）。实施以 `docs/11-implementation-plan.md` 为准；实施已完成，验收与已知限制见 `docs/00-status.md` 与 docs/11 §11。
> 详细设计：`docs/05-ctf-design.md`（数据模型 / flag 校验 / prompt / 工具 / 沙箱 / 文件级落点）。
> 源码全景：`docs/01-architecture.md`。
> 外部调研与可复用清单：`docs/06-reuse-research.md`（含 P1–P10 讨论议程）。
> 精简架构提案：`docs/07-lean-architecture.md`（v0.2 CTF 比赛架构；先确认 §8 第 1 点，M1–M5 据此收敛）。

## 目标

把 ARTEX 0.4.8 的「双图 + 多 Agent 编排」改造成 CTF 解题循环：
题面 / 附件 / 靶场 → 题类路由 → 探索与验证 → 可校验 flag → 收尾 / writeup。

## 非目标（首期）

- 不做排行榜、多队伍、比赛平台后台。
- 不保留内网横向 / 隧道 / C2 / VPS 等与单题 CTF 无关的能力（代码保留，默认不绑定、技能不可见）。
- 不做多租户。

## 设计原则

1. **单用途 CTF 构建**：不做「渗透 / CTF 双模式」开关；CTF prompt、工具绑定、技能可见性直接替换/裁剪。
2. **一题一 task**：goal 直接 seed（跳过 goals LLM）；默认 `worker_count=1`、`seed_first_intent=true`、`coverage_enabled=false`、`timeout_seconds=1800`。
3. **flag 是唯一硬证据**：`ctf_flag_submissions` + 服务端校验；预期 flag 只存 SHA-256；`submit_flag` 通过即建 fact + 自动 prove goal。
4. **不依赖资产图**：附件存 task 目录 + `ctf_challenge_files`；意图 `asset_ids` 留空；禁用资产 / scope / coverage 工具与提示。
5. **类别即路由**：`chain_tags` 增加 crypto / misc / forensics / osint；`chainskel` 补骨架；导入 DSH 的 12 个 `ctf-*` 技能。
6. **沙箱先行**：Bash 走 bwrap 沙箱；文件工具加任务目录 jail；默认无网络，远程题显式开启；环境变量白名单。

## 里程碑

| 阶段 | 内容 | 验收 |
| --- | --- | --- |
| M0 环境 | Go + 用户态 PostgreSQL + 构建 + 启动 | ✅ 已完成（2026-12-30） |
| M1 授权 / 误伤 / 部署默认 | 处理 license；RoE/intercept 不误伤；去掉 Windows 默认 | 任意库名可启动，CTF 默认无 403 / 无拦截误伤 |
| M2 任务模型 + flag | `ctf_challenges` / 附件 / `ctf_flag_submissions` / `submit_flag` / goal 直接 seed | 手工建题可提交 flag 并自动结束 |
| M3 prompt / 路由 / 技能 | 五套 prompt + 4 类 chain_tags + CTF 技能 + 工具面收口 | 单题 planner→worker→flag 闭环 |
| M4 沙箱 + 验收 | bwrap + path jail + env 白名单；web/pwn/rev/crypto/misc 各 1 题 | 沙箱逃逸用例通过；flag 全部正确 |
| M5 writeup / 前端 / 打包 | writeup 生成、CTF 字段视图、可复现打包 | 可复现、可用 |

## 任务清单（实施时逐项勾选）

> 完成一项勾一项；正在进行的一项写进 `docs/00-status.md`「当前工作单元」。
> 每项都应有可复核的验证（命令 / 结果），未验证不要勾。

### M0 环境

- [x] M0.1 安装 Go 1.27，`make check-env` 必需项全绿
- [x] M0.2 启动用户态 PostgreSQL（5433），建库 `artex_ctf` / `artex_ctf_test`
- [x] M0.3 `make build BYPASS=1` 产出 `build/artex`
- [x] M0.4 `make run` + `make smoke` 通过，`/setup` 可访问
- [x] M0.5 `make test` 跑通

### M1 授权 / 误伤 / 部署默认

- [ ] M1.1 处理 license 门（本地 `BYPASS=1` 构建；确认是否源码移除）
- [ ] M1.2 停用 Windows 部署默认（`defaults.sql` / `deploy-defaults.json` 不覆盖 prompt）
- [ ] M1.3 CTF 默认关闭会误伤的 RoE / intercept 规则
- [ ] M1.4 去掉会话 / 隧道 / 马 / 凭据等渗透工具的默认绑定

### M2 任务模型 + flag

- [ ] M2.1 新表 `ctf_challenges` / `ctf_challenge_files` / `ctf_flag_submissions`（`db/schema.sql` + db 层）
- [ ] M2.2 `submit_flag` / `flag_status` 工具 + 工具种子 + 绑定 worker / planner
- [ ] M2.3 任务创建支持题类 / flag 规则 / 预期 flag（只存哈希）/ 附件
- [ ] M2.4 goal 直接 seed（跳过 goals LLM）
- [ ] M2.5 accepted → fact + 自动 prove goal + 唤醒 planner
- [ ] M2.6 手工建题验证：提交 accepted / rejected / unverified 三种路径都入库

### M3 prompt / 路由 / 技能

- [ ] M3.1 `chain_tags` 增加 crypto / misc / forensics / osint（`chainskel` + `add_intent` schema + DB 行）
- [ ] M3.2 补 4 个 `chainskel` 骨架
- [ ] M3.3 导入 12 个 CTF 技能并绑定 worker / pentest / planner；`run/skills` 合成
- [ ] M3.4 五套 prompt 重写 + 固定尾段裁剪 + 旧库 prompt 迁移
- [ ] M3.5 单题 planner→worker→flag 闭环（mock LLM 或真实 LLM）

### M4 沙箱 + 验收

- [ ] M4.1 bwrap Bash 包装（同名 `Bash`）+ 文件工具 path jail
- [ ] M4.2 环境变量白名单 / 无网络默认 / 远程题放网开关
- [ ] M4.3 沙箱逃逸测试（绝对路径 / 符号链接 / 读 .env）
- [ ] M4.4 web 题
- [ ] M4.5 pwn 题
- [ ] M4.6 rev 题
- [ ] M4.7 crypto 题
- [ ] M4.8 misc 题

### M5 writeup / 前端 / 打包

- [ ] M5.1 任务完成时生成 `writeup.md`
- [ ] M5.2 前端 CTF 字段 / 视图（建题表单、flag 面板、题类徽标）
- [ ] M5.3 CTF 构建打包与部署说明

## 待确认决策

见 `docs/05-ctf-design.md` 第 15 节（8 条）。拍板后：
- 写进 `docs/adr/`（每条决策一条 ADR）；
- 更新本文件；从 M1 开工。

## 高风险点

- Bash 在宿主机执行（M4 沙箱落地前，CTF 不可信附件不要跑）。
- 预期 flag 泄漏 → 只存哈希、不入 prompt。
- `runtime/defaults.sql` / `deploy-defaults.json` 会覆盖 prompt。
- `tools` 表 schema 覆盖代码默认；改 chain_tags / 工具描述须同步 DB 行。
- 上游 `_tooling/build_recon_043.py` 会重建 source（本副本路径已失效，仍不要运行）。
- `webui/dist` 有两份，前端改动要重建并重新编译。
