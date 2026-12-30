# CTF 解题 Agent 架构（v0.3）

> 目标：**专精于 CTF 解题的 Agent**。
> 约束：ARTEX 整体架构与 Agent 设计全部保留（ADR 0002）；「精简」= CTF 默认收口，不删架构。
> 依据：`docs/06-reuse-research.md`；前置：`docs/07-lean-architecture.md` v0.2（已被本文取代）。
> 硬性规范与 UI：`docs/08-hard-stop-and-ui.md`（flag accepted 即停的代码强制点；前端方案）。
> 题目管理与 UI 深化：`docs/09-challenge-management.md`（Challenge/Attempt 分离、字段、导入、题单/工作台/管理）。

---

## 0. 定位

给定一道 CTF 题——题面、附件、可选远程服务、flag 规则——自主完成：
**识别题型 → 分析 → 构造解法/利用 → 拿到 flag → 提交验证 → 写 writeup**。

- **是**：CTF 解题专家 agent（web / pwn / rev / crypto / misc / forensics / osint / ai-ml）。
- **不是**：渗透测试平台、漏洞管理平台、比赛运营/排行榜系统（多题并发复用现有任务体系即可）。

---

## 1. 保留的 ARTEX 架构（ADR 0002：不删除、不替换）

| 设计 | 保留方式 |
| --- | --- |
| 双图 | 探索图 = CTF 任务树 + 共享事实；资产图保留（远程靶标/资产登记可用） |
| Engine / 任务体系 | 任务、队列、并发、超时、暂停/恢复、steer/kill、SSE/Activity |
| Agent 角色 | goals / planner / worker / mainagent / auto / pentest / 专家 agent 全部保留；CTF 用 CTF prompt 与默认绑定 |
| 工具系统 | DefaultTools、ToolSet、tools 表 + ToolResolve、权限/审批、hooks、自定义工具、MCP |
| Agent 设计 | armor/refusal guard、goaltext、chainskel、compaction、TodoWrite、shell sessions、后台任务/Monitor |
| 知识/技能 | SKILL.md 标准、技能可见性/预查、KB/CVE、MCP 发现与解锁 |
| 数据/前端 | 任务、会话、transcript、SSE、前端框架 |

> 精简 = 收口 CTF 默认绑定/提示/技能可见性；不删代码能力。

---

## 2. CTF 专精化的五个面

### 2.1 题目模型（challenge）

- 输入：题面（description/题名）、附件（文件）、可选远程 target（URL/host:port）、
  **category**、points（可选）、flag 规则（格式正则）、expected flag（**只存 SHA-256**）。
- 复用 tasks 承接「一题一 task」；附件放 task 工作目录（`run/data/tasks/<id>/`）。
- 不需要资产图也能解题；远程题可在资产图登记 target。

### 2.2 角色与提示词（保留角色，换 CTF 语义）

- **goals**：产出「提交本题 flag」目标（保留；可直接 seed 作为省 token 选项）。
- **planner**：任务树/路线（按题型分 2–3 条机理不同路线；链标签 web/pwn/rev/crypto/misc/forensics/osint）；
  读 facts / worker trace / 题目块；不要求资产 id、不写授权范围。
- **worker**：执行一条意图；在沙箱里用工具；`record_fact` / `report_finding` / `submit_flag`；
  只提交真实得到的 flag。
- **mainagent**：操作员提示/纠偏（保留 steer/hint/kill）。
- **auto / pentest / 专家 agent**：保留；CTF 可按需启用。

### 2.3 解题工具面

- 保留 SDK 文件/Shell：Bash、Read、Write、Edit、LS/Glob/Grep、TodoWrite；
- 交互式工具（IAT）：`shell_open/send/read/close/list`（gdb / nc / pwntools 会话）、
  后台任务与 Monitor（长跑服务/爆破）；
- 领域/知识：`kb_search/kb_get/kb_add`、`cve_search`、技能（Skill 元工具）；
- 新增：`submit_flag` / `flag_status` / `list_challenge_files`；
- MCP：Ghidra、angr、gdb、pwntools、CyberChef 等（可选，经技能解锁/按需加载）；
- 兼容保留：`record_fact`、`report_finding`、`graph_overview`、`node_detail`、`add_intent`、`prove_goal` 等编排工具。

### 2.4 知识：技能 + 分类

- 导入 12 个 `ctf-*` 技能（MIT）到 `skills-ctf/`，只绑 CTF agent；
- `chainskel` 增 crypto / misc / forensics / osint 骨架；web/pwn/rev/recon 已有；
- KB/CVE 保留（N-day / 常见组件查询）；
- 技能预查继续有效（按意图/题面推技能）。

### 2.5 执行环境：沙箱

- Bash 走 `bwrap`；只挂载系统只读目录 + 本题工作目录；默认无网（远程题按 challenge 开）；
- 文件工具 path jail（本题目录内；附件目录只读）；
- 环境变量白名单；不暴露宿主 `.env` / DB / 密钥；
- 失败策略 fail closed（bwrap 不可用则拒绝运行）。

---

## 3. 解题流程（保留双图编排）

```
challenge → task（goal = 提交 flag）
   → goals（或直接 seed 目标）
   → Engine：planner（任务树/路线）—intent→ worker × N
            ▲                            │
            └── 探索图（goal/intent/fact/finding）= 共享事实/任务树
                                         │
  worker：Bash/文件/shell/MCP/Skill → record_fact / report_finding / submit_flag
                                         │
  submit_flag：服务端校验（本地 hash 或平台 adapter）
      accepted → fact + 自动 prove goal → 任务 done；否则继续
                                         │
  done → writeup（facts/flags/trace）
```

- 探索图 = 任务树 + 跨 worker 共享事实（对应 CTFAgent / 比赛系统的 shared insights）。
- planner = 协调者（对应 coordinator），worker = solver（对应 slot/solver）。
- 多题并发：复用现有任务列表 + 任务并发；
  **不新增**赛事/排行榜/平台同步层（v1）；CTFd/GZCTF 同步与多模型 racing 后置。

---

## 4. 精简边界

### 4.1 CTF 默认绑定（第一版）

- 工具：DefaultTools + shell sessions + 后台任务 + Skill + MCP（可选）+ submit_flag +
  record_fact/report_finding/graph_overview/list_facts/list_findings/node_detail/add_intent/prove_goal +
  kb/cve（可选）。
- 技能：12 个 ctf-skills（按类别）。
- 提示：CTF 版 goals/planner/worker/mainagent。

### 4.2 默认不绑定/不注入（代码保留，可启用）

- 立足点/内网：session_*、tunnel_*、webshell、C2、VPS、credentials 复用、reverse_listen；
- 流量/代理：traffic_*、MITM、proxy pool、egress 代理池；
- 互联网测绘：fofa/hunter/quake/shodan 等；
- 其它：stage_share、通知、selfupdate、armor（默认关）、gate（本地关）、渗透技能/提示词；
- 资产/公司/范围/覆盖度工具保留；CTF 不强制依赖（远程 target 可用）。

### 4.3 第一版不做（功能点）

- 平台自动同步、排行榜/计分、多模型 racing、跨题共享 KB、团队协作、多租户、发布打包、benchmark 集成。

---

## 5. 第一版实施切片（建议顺序）

1. **题目与 flag 层**：ctf challenge 字段/表 + 附件 + `submit_flag` 服务端校验 + accepted→prove goal。
2. **CTF 提示词**：goals/planner/worker/mainagent 四套（保留角色；固定尾段裁剪）。
3. **类别与技能**：chainskel 4 类 + 12 个 ctf-skills + 绑定。
4. **沙箱**：bwrap Bash + path jail + env 白名单。
5. **验收**：web / pwn / rev / crypto / misc 各 1 题（真 LLM 或 mock）。
6. 之后：writeup、前端、平台 adapter（可选）。

---

## 6. 逐点待确认

1. challenge 复用 `tasks + ctf 字段/新表` 还是独立表？`建议：tasks + ctf_challenges 1:1`
2. flag 校验：本地 SHA-256 优先 + 记录；平台 adapter 后置？（建议是）
3. goals：保留 LLM 拆解（CTF prompt）还是直接 seed flag 目标？（建议：直接 seed；goals 角色保留可切换）
4. 默认工具面：Bash/Read/Write/Edit + shell sessions + submit_flag + Skill + kb/cve？（建议是；其余不绑）
5. 沙箱：bwrap（已实测可用）？（建议是）
6. 技能：导入 12 个 ctf-skills（MIT）？（建议是）
7. 分类：chainskel 增 crypto/misc/forensics/osint；（建议是，web/pwn/rev 已有）
8. findings：保留为「阶段性突破」还是只留 facts+flag？（建议保留）
9. 多题/并发：复用任务并发即可；不先做赛事层？（建议是）

先定 1–2，再按 3–9 逐点定。
