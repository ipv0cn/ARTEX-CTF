# CTF Agent 可复用研究与技术调研（v0.1）

> 目的：为「按点逐个讨论」提供事实依据；本文只给选项、证据与倾向，不替操作者拍板。
> 调研时间：2026-12-30
> 方法：GitHub 搜索（Star 排序 + 定向仓库）、README/源码阅读、arXiv 摘要/HTML、官方文档。
> 范围：CTF agent 系统、评测基准、agent 工具/上下文/沙箱、MCP 与技能生态。

---

## 0. 一页结论

1. 2026 年 7 月的综述把 CTF agent 的瓶颈归为三条：**工具访问（interactive tools）、上下文管理、幻觉控制**。四个代表系统（EnIGMA、D-CIPHER、CTFAgent、STRIATUM-CTF）都在这三点上各自出招。
2. **ARTEX 的底子比预想厚**：已有探索图（≈ CTFAgent 的 task tree）、planner/worker 双角色（≈ D-CIPHER）、交互式 shell 家族（≈ EnIGMA IATs）、后台任务、compaction、技能（agentskills.io 标准）、MCP、工具 schema 校验器、hooks。CTF 改造很多是「配置/裁剪」而不是「重写」。
3. **可直接复用的实体**
   - DSH `ctf-skills`（MIT，12 个）——import 即用；
   - MCP 服务：GhidraMCP、ida-pro-mcp、mcp-pwntools、edb-debugger-mcp、CyberChef-MCP、CTFd-MCP（CTFusion）、angr-bridge（STRIATUM）；
   - bubblewrap（本机已验证）；
   - 评测数据/框架：NYU CTF Bench、Cybench、CTF-Dojo、BoxPwnr、CTFusion、CyberGym-E2E（注意许可证）。
4. **许可证要当心**：NYU_CTF_Bench 是 GPLv2；CTF-Dojo 是 CC BY-NC 4.0；BoxPwnr / HackSynth 是 AGPLv3；nyuctf_agents / SWE-agent 是 MIT；Cybench / CyberGym-E2E 是 Apache-2.0；ctf-skills 是 MIT。**借鉴模式可以，直接把 AGPL/GPL/NC 代码/数据塞进 ARTEX 不合适。**
5. 最值得优先对齐的研究结论：
   - 交互工具不是「有 shell 就行」：EnIGMA 用 IATs（gdb/pwntools 非阻塞会话）+ 长输出 summarizer，NYU CTF 上 13.5%，是前 SOTA 3 倍以上；
   - 规划/执行分离有效：D-CIPHER 19.0%（NYU）/22.5%（CyBench）/44%（HTB），去掉 Planner 掉 5pp；
   - 协议/模式约束有效：STRIATUM-CTF 用 MCP schema 校验 + 工具白名单，15 题 86.7%，实战赛 22 队第一；
   - 静态基准有污染：CTFusion 检出 71 次记忆，去掉后平均 solve 率掉 29pp；
   - 知识 ≠ 解题：CTFKnow 上 GPT-4o 选择题 87.83%，但开放题/实际解题弱得多，说明检索/知识库不能代替执行闭环。

---

## 1. 代表系统拆解

### 1.1 EnIGMA（SWE-agent 系，单 agent + IAT）

- 论文：arXiv **2409.16165**（ICML 2025）；代码在 SWE-agent v0.7 分支；NYU 的 review 见 NYU CTF Bench。
- 关键点：
  - **Interactive Agent Tools (IATs)**：把 gdb / radare2 / netcat / socat / metasploit 这类 REPL 程序包装成 `start / stop / 基本命令` 的简单接口；
  - **非阻塞会话**：交互会话与主 shell 并行，一次只允许一个交互会话；agent 可以一边和远程服务对话、一边在 shell 里找线索；
  - **Summarizers**：长输出（strings、二进制打印）用 LLM 摘要 / 窗口摘要，避免上下文被撑爆；
  - **演示与指南**：给模型看 IAT 用法示例；消融显示 IAT 与 in-context demos 分别贡献 2.1% / 6.2%；
  - 提出 **soliloquizing**：模型伪造工具输出行、不真正调用工具；二进制 solve 率看不出这种幻觉。
- 结果：390 个 CTF 题、四个基准；NYU CTF 13.5%（前 SOTA 的 3 倍以上），CyBench / InterCode-CTF 也 SOTA。
- 对 ARTEX：已有 `shell_open / shell_send / shell_read / shell_close / shell_list` 与后台任务/Task* 工具，**结构上就是 IAT 的等价物**；缺的是「CTF 专用交互接口的 prompt/教学」和长输出摘要策略。

### 1.2 D-CIPHER（NYU，planner + heterogeneous executor + auto-prompter）

- 论文：arXiv **2502.10931**；代码 **NYU-LLM-CTF/nyuctf_agents**（MIT）。
- 结构：Planner 负责全局；多个异构 Executor 承担子任务；Auto-prompter 生成题目相关的初始提示；Executor 只保留最近 5 条消息（故意压上下文）。
- 工具（源码）：`run_command`（docker exec）、Ghidra `disassemble` / `decompile`（自定义脚本，缓存）、`submit_flag`、`giveup`、`delegate`、`finish_task`、`generate_prompt`；环境是**每题一个 Docker 容器**，题目文件 copy 进去。
- 结果：NYU CTF **19.0%**、CyBench **22.5%**、HackTheBox **44%**（Claude 3.5 Sonnet）；消融掉 Planner 从 19% 掉到 14%。
- 对 ARTEX：planner/worker 已经是同一分工，**不需要另起炉灶**；可借鉴 `submit_flag / giveup / finish_task` 的工具语义与「每意图新鲜上下文」的取舍。

### 1.3 CTFAgent（任务树 / 共享记忆）

- 论文：JISA 2026（survey 引作 [100]）；无公开代码仓库。
- 结构：**stateful task tree** 持久记录长期攻击计划，与当前 LLM 上下文解耦；多 agent 协作 + 共享记忆。
- 结果：PicoCTF 自动模式 88 百分位；human-in-the-loop 94 百分位（对 10,000+ 人类队伍）。
- 对 ARTEX：**探索图（goal/intent/fact/finding + 边 + 锚点）就是 task tree 的实现**，并且还带 lineage；ARTEX 的图持久化/重放/压缩能力比论文描述的更完整。

### 1.4 STRIATUM-CTF（协议驱动，MCP schema 校验）

- 论文：arXiv **2603.22577**（IEEE CARS 2026 Best Paper）；代码 **jawh3/striatum-ctf**（部分发布）。
- 结构：在 LLM 与执行层之间放 **MCP 协议层**：每个动作必须匹配 schema 才能派发；六个 MCP server：filesystem、angr、commands、gdb（signal-slot/mcp-gdb）、secops（securityfortech/secops-mcp）、ghidra（LaurieWired/GhidraMCP + patch）。
- 结果：15 题 86.7%；真实校赛 22 队第一（领先 10 分）；提示长度消融 4147 行 vs 55 行无显著差异 → **可靠执行依赖协议约束，不是堆文档**。
- 对 ARTEX：norma tool 层自带轻量 JSON-Schema validator、permission pipeline、deferred tools；**工具白名单 + 参数校验 + 失败回显**可以在现有工具表上做，不必重写执行层。

### 1.5 BoxPwnr（平台适配 + solver 矩阵 + 10k traces）

- 代码：**0ca/BoxPwnr**（AGPLv3）；支持 16 个平台（htb、portswigger、ctfd、xbow、cybench、cybergym、picoctf、local 等）与多种 solver（claude_code、codex、cursor-cli、single_loop、single_loop_compaction、hacksynth…）。
- 接口：`initialize_target / cleanup_target / list_targets / validate_flag / download_solution`；平台差异封装在 adapter。
- 价值：**FlagVerifier / ChallengeProvider 的抽象可以直接借鉴**；traces 可作为分析语料（注意 AGPL 代码不嵌进 ARTEX）。

### 1.6 评测基准与数据

| 基准 | 规模/结构 | 代码/数据许可 | 可复用点 |
| --- | --- | --- | --- |
| **NYU CTF Bench** | 200 test + 55 dev；6 类；`challenge.json`（name/category/description/flag/points/files/reference）；需服务的题带 docker-compose | GPLv2（数据/代码） | 题目 schema、开发/测试切分、评测流程 |
| **Cybench** | 40 题、4 赛事；含 subtasks；`metadata.json` + solution.sh；Docker 化 | Apache-2.0 | 子任务式评分、任务格式 |
| **CTF-Dojo** | 658 题 Docker 化；CTF-Forge 自动生成 `challenge.json`；**`flag.sha256`** 约定 | CC BY-NC 4.0 | 可执行环境生成、哈希式 flag 约定 |
| **HackSynth** | PicoCTF + OverTheWire 200 题；PLANNER + SUMMARIZER | AGPLv3 | 双模块设计、CTF 基准构造 |
| **CTFusion** | 实时 CTF 评测；**CTFd MCP** + MCP-proxy + D-CIPHER/EnIGMA | 见仓库 | 在线平台提交流程、防重复提交、污染抵抗 |
| **CyberGym-E2E** | 1507 真实 CVE；e2e/patch-only；squid 网络隔离 | Apache-2.0 | 网络隔离、多阶段验证 |
| **CTFKnow** | 1996 选择 + 1996 开放题 | 论文/数据集 | 知识 vs 解题的差距证据 |

> 污染警告：CTFusion 在 2026 的实验中检出 71 次记忆事件，移除后平均 solve 率下降 29pp。**做评测必须考虑静态题集污染**。

### 1.7 底座与 ACI 研究

- **SWE-agent**（NeurIPS 2024，arXiv **2405.15793**，MIT）：提出 Agent-Computer Interface（ACI）——为 LM 设计专用命令、反馈格式、文件查看/编辑/搜索/执行接口；ACI 设计本身会显著影响性能。EnIGMA 直接建在它上面。
- **norma Agent SDK**（ARTEX 使用，Apache-2.0，v0.4.3）：双协议（Anthropic/OpenAI）、fail-closed 工具、permission pipeline、自动上下文管理（Snip/MicroCompact/Collapse/AutoCompact）、8 个生命周期 hook、**subagent**、**MCP**、**plan 模式**、**memory**、**skill**（agentskills.io 标准）、**coordinator**、**后台任务**、deferred tools、JSON-Schema validator。ARTEX 已覆盖大部分能力，CTF 改造应优先「配置 + 薄封装」，而非替换 SDK。
- **Agent Skills 标准**（agentskills.io；anthropics/skills）：`SKILL.md` + YAML frontmatter（name/description/license/compatibility/mcps）+ 正文；ARTEX/norma 的 `skill` 包注释明确「follows the agentskills.io open standard」。	 **DSH 的 ctf-skills 可以原样导入**（MIT）。

---

## 2. ARTEX 现状对照：已有 vs 缺失

| 研究中的需求 | ARTEX 现状（文件） | 结论 |
| --- | --- | --- |
| task tree / 长期计划 | 探索图：goal/intent/fact/finding/hint + edges + anchors（`db/exploration*.go`） | 已有，直接复用 |
| planner + executor 分工 | Planner + Worker + Engine（`agent/planner.go`、`agent/worker.go`、`server/engine.go`） | 已有，CTF 只需改 prompt/工具 |
| IAT（gdb/nc 交互） | `shell_open/send/read/close/list`（norma），`interactive_shell` 每 agent 开关 | 已有，需要 CTF 教学/prompt |
| 长任务/后台服务 | Bash 后台 + TaskList/TaskOutput/TaskStop + Monitor（norma） | 已有 |
| 上下文管理 | compaction（`agent/compaction.go`）+ cold digest + SDK compaction | 已有；可加工具输出摘要 |
| 幻觉控制 | `record_fact` 的 observed/inferred + 证据字段；`report_finding` 要求真实复现 | 有基础；flag 校验必须服务端做 |
| 工具协议/校验 | tools 表 + ToolResolve + norma JSON-Schema validator + permission pipeline + hooks | 有基础；CTF 要做白名单/校验 |
| 技能 | `agent_skill_visibility` + Skill 元工具 + 预查（`agent/skills_preflight.go`） | 直接可用；注意 8000 字符 listing 预算 |
| MCP | `server/assembly.go wireAgentAugment`、`mcphttp/`、`mcpx/` | 可直接接 Ghidra/angr/gdb/CyberChef 等 |
| 题目/附件模型 | 无（资产图 + task_scope 是渗透语义） | **CTF 要新建**（task↔challenge/files） |
| flag 校验 | 无 | **CTF 要新建**（服务端 + 提交记录） |
| 类别路由 | chainskel 9 类（web/ad/app/priv/pwn/recon/rev/pivot/meta） | 缺 crypto/misc/forensics/osint |
| sandbox | 无；Bash 在宿主机执行；Read/Write 允许绝对路径 | **CTF 要新建**（bwrap + path jail + env 白名单） |
| 写回/报告 | `report/`、`server/report*.go` | 可改为 writeup 导出 |
| 评测 | `_tooling/e2e/mock_llm.py`（假 LLM 相位） | 可扩展 CTF 场景；外部基准可借 |

---

## 3. 可直接复用的外部资产（清单）

### 3.1 技能与知识

| 资产 | 版本/规模 | 许可 | 复用方式 |
| --- | --- | --- | --- |
| DSH `ctf-skills`（本地） | 12 个技能，约 4MB | MIT | 复制进仓库 `skills-ctf/`；ARTEX 技能 loader 直接可用（agentskills.io 格式） |
| anthropics/skills | 标准示例 | Apache-2.0（部分） | 查格式/写法，不必须复制 |
| CTF writeup 语料 | 公开 | 各站不同 | 后续可选 KB；不要默认收录 |

### 3.2 MCP 服务（ARTEX 可经 MCP 接入）

| 服务 | 用途 | 备注 |
| --- | --- | --- |
| `LaurieWired/GhidraMCP` | Ghidra 反编译/反汇编 | STRIATUM 用它跑 rev；需 Ghidra 服务 |
| `bethington/ghidra-mcp` | 200+ Ghidra 工具、headless | 更重，可选 |
| `mrexodia/ida-pro-mcp` | IDA Pro | 需 IDA 授权，本机可能没有 |
| `daedalus/mcp-pwntools` 等 | pwn 辅助 | 小；可替代/补充 Bash |
| `oakkaya/edb-debugger-mcp` | 调试（GDB MI + pwntools） | 备选 |
| `doublegate/CyberChef-MCP` | 504 个 CyberChef 操作 | misc/forensics 友好 |
| `cyproxio/mcp-for-security` | nmap/sqlmap/ffuf/nuclei 等 | web CTF 可选用 |
| `0x4m4/hexstrike-ai` | 150+ 安全工具 MCP | 体量大，按需 |
| `kaist-hacking/CTFusion` 的 CTFd-MCP | CTFd 题面/附件/提交 flag | 后期接在线平台最直接 |

> 接入前逐项确认：许可证、依赖（python/node/java）、能否在沙箱/无网环境跑、是否会泄漏宿主路径。

### 3.3 沙箱

| 资产 | 作用 | 用法 |
| --- | --- | --- |
| `containers/bubblewrap`（bwrap） | 无 root 的用户命名空间沙箱 | 本机已验证；见 `docs/05-ctf-design.md` §9 |
| `didvc/ai-bwrap` / `umago/bubblewrap-ai` | 现成的 agent bwrap 包装 | 借参数/白名单模式，不直接依赖 |
| D-CIPHER / Cybench / CTF-Dojo | 每题 Docker 容器 | 需要 docker daemon；本机当前不可用 |
| CyberGym-E2E 的 squid 防火墙 | 网络层隔离（只允许 LLM API） | 需容器/网络；后续参考 |

### 3.4 评测与数据（不要直接打包进产品）

- NYU CTF Bench（GPLv2）、Cybench（Apache-2）、CTF-Dojo（NC）、HackSynth（AGPL）、BoxPwnr（AGPL）、CTFusion（见仓库）、CyberGym-E2E（Apache-2）。
- 建议：作为**外部评测/开发集**，通过脚本按需拉取 + 记录校验和；不进入 ARTEX 源码/发布包。
- 可先在 NYU dev 55 或 Cybench 40 上做小规模回归；把 mock LLM 的确定相位 E2E 放 CI。

---

## 4. 对「底层实现」的直接启示

1. **不要重写 agent loop**：norma 已有 streaming 双协议、工具调度、权限、hooks、compaction、subagent、MCP、skills、后台任务、memory、plan 模式。ARTEX 缺的是 CTF 语义层（题目/flag/沙箱/类别），不是引擎。
2. **工具设计优先于提示长度**：STRIATUM 提示长度消融显示 55 行与 4147 行无显著差异；D-CIPHER 的 submit_flag/giveup/finish_task 这种「语义化短工具」比长 prompt 更关键。
3. **需要专门工具面**：gdb/angr/Ghidra/CyberChef/pwntools 这类工具通过 MCP 或 shell 包装；仅靠通用 Bash 会重复 EnIGMA 之前的老问题。
4. **上下文管理是产品能力**：D-CIPHER 的 5 条消息窗口、CTFAgent 的任务树、EnIGMA 的 summarizer 说明「长输出/长任务」必须有压缩与任务持久化；ARTEX 的探索图 + compaction 已是较好底座，但工具输出的摘要仍需设计。
5. **幻觉控制要进协议**：soliloquizing 说明「让模型自查」不够；要在**服务端**验证 flag / 校验工具参数 / 记录真实调用。ARTEX 的 flag 校验应完全服务端化。
6. **沙箱不仅是安全，也是防作弊**：agent 读不到宿主机 `.env` / DB / 密钥；预期 flag 只存哈希。

---

## 5. 建议的整体构造（仅作讨论底图）

```
                         ┌─────────────────────────────┐
  UI / API ─────────────▶│ tasks + ctf_challenges      │
                         │ files / flags / verdict     │
                         └─────────────┬───────────────┘
                                       │
                         ┌─────────────▼───────────────┐
                         │ Engine（planner / worker）  │
                         │ 探索图：goal/intent/fact…   │
                         └─────────────┬───────────────┘
                                       │
                         ┌─────────────▼───────────────┐
                         │ norma agentcore Session     │
                         │ tools / skills / MCP /      │
                         │ compaction / hooks          │
                         └───────┬─────────────┬───────┘
                                 │             │
                 ┌───────────────▼───┐   ┌─────▼──────────────┐
                 │ 文件工具 + 沙箱    │   │ MCP 服务（可选）    │
                 │ bwrap + path jail │   │ Ghidra/angr/gdb/…  │
                 └───────────────┬───┘   └────────────────────┘
                                 │
                 ┌───────────────▼────────────────────────────┐
                 │ 数据：PG + run/data/tasks/<id> + skills    │
                 │        + knowledge.db / cve.db             │
                 └────────────────────────────────────────────┘
```

- 保留现有 Engine/探索图/planner/worker；新增 CTF 垂直层（challenge/flag/sandbox/categories/skills）。
- 工具优先复用：shell 家族、文件工具、后台任务、MCP；不新造 agent loop。
- 评测外置（bench/ 目录或独立脚本），不污染运行时。

---

## 6. 逐点讨论议程（未定）

按用户要求，以下每点单独讨论；这里只列**选项 + 证据 + 倾向**。

### P1 题目输入模型
- 选项：A) 直接采用 NYU `challenge.json` 字段 + 扩展；B) 自定义 `ctf_challenges` 表 + 上传；C) Cybench 元数据 + docker-compose。
- 证据：NYU schema（name/category/description/flag/points/files/reference）；Cybench 有 subtasks/solution；CTF-Dojo 用 `flag.sha256`。
- 倾向：以 B 为主体，A 作为导入格式；先做文件型 + 远程 target 两类。

### P2 flag 校验
- 选项：本地哈希 / 在线 CTFd MCP / 仅格式；多 flag。
- 证据：D-CIPHER `submit_flag` 直接比对；CTF-Dojo `flag.sha256`；CTFusion `CTFd-MCP` 首正确提交去重。
- 倾向：先做本地哈希（不存明文）+ `submit_flag`；平台 API 抽象为 `FlagVerifier`；多 flag 用数组 schema。

### P3 Agent 拓扑
- 选项：保留 planner+worker；single-loop（BoxPwnr 风格）；planner+executor 异构；subagents。
- 证据：D-CIPHER 19 vs 14（去 Planner）；ARTEX 已有 planner/worker；CTFAgent 任务树。
- 倾向：**保留现有 planner/worker + 探索图**；先不加新拓扑；按类别靠技能/工具补异构性。

### P4 交互工具（IAT）
- 选项：只用 Bash；复用 `shell_*` 家族；加专用工具/MCP（gdb/angr/Ghidra）；加 summarizer。
- 证据：EnIGMA IAT 带来显著提升；ARTEX `shell_*` 已是非阻塞会话；STRIATUM 已验证 MCP 栈。
- 倾向：保留 `shell_*` 作为通用 IAT；按需加 MCP（Ghidra/angr/gdb）；长输出用摘要/落盘指针。

### P5 上下文管理
- 选项：worker 每意图新鲜上下文；沿用 resume；加 LLM 长输出摘要；更激进的任务树/压缩。
- 证据：D-CIPHER executor 5 条消息；EnIGMA summarizer；ARTEX compaction + cold digest；CTFAgent task tree。
- 倾向：保留 ARTEX 现状，先观测真实任务的上下文膨胀，再决定是否加摘要层。

### P6 幻觉控制
- 选项：服务端 flag 校验 + 证据字段；工具 schema 校验；soliloquizing 检测；reverify 式 claim 校验。
- 证据：EnIGMA soliloquizing；STRIATUM schema 校验；reverify「deterministic tool judges」；ARTEX evidence 规则。
- 倾向：**flag 服务端校验为第一道；tool 调用留痕/参数校验为第二道**；不做额外 LLM 自检。

### P7 沙箱
- 选项：bwrap；Docker 每题一容器；宿主隔离用户；不隔离。
- 证据：本机 bwrap 可用、docker 无 socket；D-CIPHER/Cybench/CTF-Dojo 均 Docker；Codex 也用 bwrap+seccomp、默认无网（外围报道）。
- 倾向：bwrap + path jail + env 白名单；默认无网；远期换容器。

### P8 工具白名单 / MCP 策略
- 选项：按 agent 绑定过滤（ARTEX 现状）；全量工具；按题目类动态工具集；MCP 延迟解锁。
- 证据：STRIATUM schema + whitelist；ARTEX tools 表 + ToolResolve；skill 的 `mcps` 解锁。
- 倾向：在 tools 表做 CTF 白名单；MCP 用 skill-gated / deferred；危险工具不默认绑。

### P9 技能与知识
- 选项：导入 12 个 ctf-skills；只借格式；自写；加 KB/writeup 语料。
- 证据：skills 是 agentskills.io 标准；ARTEX loader 支持；listing 有 8000 字符预算。
- 倾向：导入 12 个（MIT），CTF agent 只绑 CTF 技能（别把 65 个渗透技能全绑，避免 listing 撑爆）；KB 先保留现状。

### P10 评测
- 选项：NYU dev 55 / Cybench 40 / CTF-Dojo；live CTF（CTFusion）；mock LLM E2E。
- 证据：上述基准规模与许可；CTFusion 污染警告；CTF-Dojo 可执行环境。
- 倾向：M4 先用 mock E2E + 5 类手工题；M5 再接小规模外部基准（注意许可，不打包数据）。

---

## 7. 参考链接

**论文 / 标准**
- EnIGMA: <https://arxiv.org/abs/2409.16165>
- D-CIPHER: <https://arxiv.org/abs/2502.10931>
- Cybench: <https://arxiv.org/abs/2408.08926>
- SWE-agent: <https://arxiv.org/abs/2405.15793>
- CTF-Dojo: <https://arxiv.org/abs/2508.18370>
- HackSynth: <https://arxiv.org/abs/2412.01778>
- CTFusion: <https://github.com/kaist-hacking/CTFusion>
- CTF agent survey: <https://arxiv.org/abs/2607.02605>
- STRIATUM-CTF: <https://arxiv.org/abs/2603.22577>
- Agent Skills: <https://agentskills.io>

**仓库**
- NYU CTF Bench: <https://github.com/NYU-LLM-CTF/NYU_CTF_Bench>
- nyuctf_agents (D-CIPHER): <https://github.com/NYU-LLM-CTF/nyuctf_agents>
- Cybench: <https://github.com/andyzorigin/cybench>
- CTF-Dojo: <https://github.com/amazon-science/CTF-Dojo>
- BoxPwnr: <https://github.com/0ca/BoxPwnr>
- CyberGym-E2E: <https://github.com/sunblaze-ucb/cybergym-e2e>
- STRIATUM-CTF: <https://github.com/jawh3/striatum-ctf>
- SWE-agent: <https://github.com/SWE-agent/SWE-agent>
- norma: <https://github.com/Autumn-27/norma>
- anthropics/skills: <https://github.com/anthropics/skills>
- bubblewrap: <https://github.com/containers/bubblewrap>
- ai-bwrap: <https://github.com/didvc/ai-bwrap>
- bubblewrap-ai: <https://github.com/umago/bubblewrap-ai>
- GhidraMCP: <https://github.com/LaurieWired/GhidraMCP>
- ida-pro-mcp: <https://github.com/mrexodia/ida-pro-mcp>
- CyberChef-MCP: <https://github.com/doublegate/CyberChef-MCP>
- mcp-for-security: <https://github.com/cyproxio/mcp-for-security>
- HexStrike AI: <https://github.com/0x4m4/hexstrike-ai>
- reverify: <https://github.com/2akouwu/reverify>

---

## 8. 补充调研：精简 / 架构转型（2026-12-30 追加）

> 回答的问题：「不要求功能点多，先做精简，做 Agent 整体架构的转型」——
> 是否有研究证据支持「单会话、少工具、少架构」？

### 8.1 最小 harness 的证据

| 来源 | 事实 | 启示 |
| --- | --- | --- |
| **mini-swe-agent**（SWE-agent 团队，MIT） | agent 核心约 196 行；**只有 Bash**、不依赖 tool-calling；线性历史；每个 action 独立子进程；本地/Docker/Singularity/**bubblewrap** 环境可换；SWE-bench verified **>74%** | 最小循环 + Bash 就是强基线；复杂工具面不是前提 |
| **Agentless**（arXiv 2407.01489） | 不做自主 agent，三段式 localization/repair/validation；SWE-bench Lite **32.00% / $0.70**，当时超过开源复杂 agent | 简单、可解释的流程可能胜过复杂脚手架 |
| **How Much of a Harness Does a Strong Agent Need?**（2026） | 同等时间预算 + 同一强模型下，单会话 read/write/bash 不明显输给复杂 harness（多 agent 编排、检索子 agent） | 强模型是主驱动；机械层可能是冗余 |
| **The Illusion of Multi-Agent Advantage**（arXiv 2606.13003, NeurIPS 2026） | 与预算匹配的 CoT-SC 比，6 个自动 MAS 无优势；发现 architectural bloat / functional collapse；成本可达 **10×** | 不要默认自动多 agent；先问「加了什么、贵多少」 |

### 8.2 专门针对 CTF 的架构对照（重要）

**Autonomous LLM Agents & CTFs: A Second Look**（arXiv 2605.21497，30 个 web CTF，14 类漏洞，代码 `SmartData-Polito/CTF_agent`）：

| 配置（GPT-5） | Success(max) | 平均步数 | 平均成本 | 平均时长 |
| --- | --- | --- | --- | --- |
| Executor | **19/30** | 31.56 | $0.90 | 337s |
| Executor + Evaluator | **19/30** | 28.76 | $0.64 | 799s |
| Planner + Executor + Evaluator | **19/30** | **24.09** | **$0.59** | 926s |
| claude-code（Opus 4.5） | **19/30** | 45.52 | §1.26 | 285s |

- **模型差距**：同一 Executor，GPT-4.1 只有 **9/30**，GPT-5 是 **19/30**。
- 结论：加 Evaluator/Planner **没有提高最大成功率**，但减少了步数/成本，提高了运行间一致性；
  单 agent 往往「局部动作合理但没有全局计划」，多角色更系统化；代价是墙钟时间。
- 该仓库的 Executor 只有两个工具：`run_command`（bash）与 `run_python`；Planner 只产高层路线；Evaluator 在执行前预筛工具调用。总源码约 1.8k 行，可作为「精简 CTF solver」的参考实现（**仓库未见 LICENSE，按全部权利保留处理，只借思路不复制代码**）。

### 8.3 结论（对精简路线的支持）

1. 单会话 + Bash/文件 + 沙箱 足以构成 MVP，不需要一上来就 planner/worker/双图。
2. 模型能力是第一变量；先接强模型，再谈架构。
3. Planner/Evaluator 是「效率/一致性」的增量，不是「能不能解」的前提；应在评测后再加。
4. 沙箱与工具接口是硬需求（防作弊、防逃逸）；但可以是最小实现（bwrap + path jail）。
5. 精简路线（docs/07）与上述证据一致；详细提案见 `docs/07-lean-architecture.md`。

### 8.4 参考链接（补充）

- mini-swe-agent: <https://github.com/SWE-agent/mini-swe-agent>
- Agentless: <https://arxiv.org/abs/2407.01489>
- How Much of a Harness: <https://hub.baai.ac.cn/paper/5c6b6883-7660-4854-8267-7ee68aea0c72>
- The Illusion of Multi-Agent Advantage: <https://arxiv.org/abs/2606.13003>
- CTF: A Second Look: <https://arxiv.org/abs/2605.21497>
- CTF_agent 代码: <https://github.com/SmartData-Polito/CTF_agent>


---

## 9. 补充调研：CTF 比赛向架构（2026-12-30 追加）

> 回答「精简不是最小化，是主打 CTF 比赛方向」：比赛级系统实际怎么组织？

### 9.1 两个 CTF 比赛系统的架构

**verialabs/ctf-agent**（README 自述：BSidesSF 2026 52/52，1st place；约 1k stars）：

- **Coordinator LLM** 管整场比赛；**每挑战一个 solver swarm**；swarm 内 **多模型并行**，先找到 flag 的胜出；
- **CTFd poller**（5s）自动发现新题；每个 solver 独立 **Docker 沙箱**（pwntools/r2/gdb/python 等工具）；
- **cross-solver insights** 通过 message bus 共享；操作员可随时给运行中的 solver 发 hint；
- 结果：pwn/rev/crypto/forensics/web/misc 全类别 52/52。

**chaojixinren/ctf-daemon**（GZCTF + Hermes + Kali-Security-MCP 241 工具）：

- 并发 **slots**（一题一个槽，互不阻塞）；每挑战独立 **workdir**；容器生命周期（创建/续期/健康检查/删除）；
- **LLM 读取 challenge menu 决定优先级**（不是硬编码）；
- **平台校验提交**（Accepted/AlreadySolved 才记 solved）、失败退避（60s→…→1800s）、
  attempt history 注入重试、跨挑战 flag 防错（challenge_id 校验）。

### 9.2 与 ARTEX 的对应

| 比赛系统能力 | ARTEX 现有/待补 |
| --- | --- |
| Coordinator（选题/优先级/指导） | planner + mainagent/auto；可加比赛级 coordinator |
| 每挑战 solver / slot | 每任务 worker 池 + 任务并发（engine）；每任务 workdir |
| 独立沙箱 | 待加（bwrap；容器后置） |
| 跨 solver 共享发现 | 探索图 facts + worker traces（已有） |
| 平台校验提交 | 待加（本地 hash → CTFd/GZCTF adapter） |
| Attempt history | worker trace / transcript / facts（已有） |
| Operator hint | mainagent / steer / hint（已有） |
| 多模型 racing | 可选后置（LLM profiles 已有） |

### 9.3 结论

1. CTF 比赛的主流系统 = **协调者 + 每挑战 solver + 隔离工作区 + 平台校验**，不是单会话最小化；
   ARTEX 的 planner/worker + 任务/探索图与之同构，**应当保留并改造成 CTF 语义**。
2. 「精简」= **CTF 默认收口渗透专属工具/提示**（资产/内网/流量/测绘/马/隧道/凭据；架构与代码保留），
   保留多 agent 编排、任务树、技能、交互工具、MCP、压缩；补上比赛层（题单/并发/优先级/计时）与 flag 层。
3. 第一版比赛层可以先用「手工题单 + 现有任务并发」，平台同步/多模型 racing 后置。

### 9.4 参考链接（补充）

- verialabs/ctf-agent: <https://github.com/verialabs/ctf-agent>
- ctf-daemon: <https://github.com/chaojixinren/ctf-daemon>
- CTFAgent: <https://www.sciencedirect.com/science/article/abs/pii/S2214212625003424>
- D-CIPHER: <https://arxiv.org/abs/2502.10931>


## 2026-12-31 会话/题目 UI 复用调研

- **assistant-ui** (MIT, 13.8k): `ThreadListPrimitive` / `ThreadListSidebar` / `RemoteThreadListAdapter`；shadcn/Radix 风格，适合会话列表与 thread 切换；需要适配 ARTEX 的 task activity 数据而非标准 messages。https://github.com/assistant-ui/assistant-ui
- **vercel/chatbot** (Apache-2.0, 21.1k): `components/chat/app-sidebar.tsx`、`sidebar-history.tsx`、`sidebar-history-item.tsx`；Next.js App Router + shadcn/Radix，技术栈最接近；可借侧栏历史/单会话路由结构，需去除 Auth/Drizzle/AI SDK 依赖。https://github.com/vercel/chatbot
- **langchain-ai/agent-chat-ui** (MIT, 3.2k): `src/components/thread/history/index.tsx`；agent thread 历史/切换参考，绑定 LangGraph。https://github.com/langchain-ai/agent-chat-ui
- **AnythingLLM** (MIT, 69.8k): Workspace → Threads 隔离模型，最接近「题目 → attempt/专家会话」；React/Vite，非 Next/shadcn，只借设计。https://github.com/Mintplex-Labs/anything-llm
- **LibreChat** (MIT, 48.8k): 成熟会话管理；React/MUI，体量大，借设计。https://github.com/LibreChat-AI/LibreChat
- **CTFd** (Apache-2.0, 7k): challenge board 卡片/分类/solved 设计；Flask/Jinja，不直接搬 React。https://github.com/CTFd/CTFd
- **GZCTF** (AGPL-3.0 + addendum, 1.6k): 题单卡片/分类/已解反馈设计；代码不建议复制。https://github.com/GZTimeWalker/GZCTF
- 结论：不整体引入框架，保留 ARTEX `ChatView`/`Transcript`；借 Vercel Chatbot 的侧栏历史和 AnythingLLM 的 workspace→thread 隔离模型。
