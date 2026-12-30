# ADR 0002：CTF 改造保留 ARTEX 既有架构与 Agent 设计

- 状态：已采纳
- 日期：2026-12-30
- 相关：`docs/07-lean-architecture.md`、`docs/06-reuse-research.md`

## 背景

ARTEX 的整体架构与 Agent 设计（双图、Engine、goals/planner/worker/mainagent/auto/pentest、
工具系统、技能、MCP、交互式 shell、后台任务、compaction、hooks/permission、SSE/UI 等）
已经在 0.4.3 源码 + 0.4.8 增量中验证过。CTF 改造的目标是把它转向 CTF 比赛，
而不是替换或重写这套框架。

## 决策

1. **保留** ARTEX 整体架构与 Agent 设计（代码、数据模型、编排、工具/技能/MCP、前端与任务/会话体系），不删除、不替换。
2. CTF 化通过「语义转换 + 新层」完成：
   - 探索图 = CTF 任务树/共享事实；资产图保留（远程靶标登记仍可用）；
   - goals/planner/worker/mainagent/auto/pentest 等角色保留，用 CTF prompt 与默认绑定；
   - 工具/技能/MCP 体系保留；CTF 默认绑定 CTF 所需，渗透专属工具默认不绑、不注入（代码保留、可按需启用）；
   - 新增：challenge/flag 层、比赛层、沙箱、CTF 技能与分类、submit_flag。
3. **「精简」= 收口 CTF 默认执行面**（避免无关工具/提示/技能进入上下文），不是删除架构能力。

## 后果

- 优点：保留经过验证的工程资产；改动风险低；可回退、可按需启用原能力。
- 代价：代码树仍保留大量非 CTF 代码与依赖；需要严格的默认绑定/可见性/迁移管理。
- 风险：默认绑定与种子数据没收口时，CTF agent 会被无关工具/提示干扰——用 tools 表、
  agent_skill_visibility、prompt 与任务级覆盖来收口。
