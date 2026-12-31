# AGENTS.md

本文件约定 AI 协作者在本仓库（ARTEX CTF fork）工作时必须遵守的原则。

## 项目方向

本 fork 唯一目标：**CTF**。非破坏性改动向 CTF 靠拢；任何授权模型或安全边界
（scope、target gate、egress、sandbox/landlock、intercept、认证、密钥）的
改动必须先提议、获所有者批准后才能实施。"CTF 实验室"不是放宽边界的理由。

## 工具使用原则

用**最合适的工具**做每一件事。判据是"这一步的目的"，不是"命令名"，所以本节
是原则，不是命令黑名单。

- 写文件用文件工具（`read` / `edit` / `write` / `apply_patch`），不用 shell 的
  重定向、heredoc、`sed -i`、`echo >>`。理由：文件工具产出结构化 diff，匹配
  范围可校验，权限路径统一，出错时能看清究竟改了什么；重定向写入把内容、
  引号转义和路径拼接混进一次不可审查的调用。
- 读文件用 `read`，不用 `cat` / `head` / `tail` / `awk` 取正文；按路径找文件用
  `glob`，搜内容用 `grep`，不用 shell 的 `find` / `grep -r`。专用工具已处理
  忽略规则、排序与结果截断，输出可以直接依赖。
- shell 留给真正需要 shell 的事：构建、测试、git、包管理、进程与服务、管道
  组合，以及需要退出码和完整 stderr 的场合。
- 先看再动：编辑既有文件前先读；删除或移动前确认解析后的绝对路径就是目标；
  不用 `--force` / `-y` 绕过检查来"让它通过"。
- 例外可以有，但要说明理由：二进制产物、生成器输出、必须原子的批量操作。
  拿不准是否越界时先问，不要先做。

## 进行中的规划

见 `docs/PLAN-ctf-focus.md`：

- P1 删除 `wordlists/`，改为构建镜像时下载（已完成）；
- P2 Docker-only + 放弃多语言（docs/i18n 与 web/src/i18n）（已完成，`dd9235af`）；
- P3 特定场景目录移出仓库根目录（未开始）；
- 归档功能保留：`archivestore/` 不删，列为**需要优化的第一步**（内容/实现待审）。

未完成项（当前为 P3）在所有者未说"开始"前不执行。

## 提交约定

- Conventional Commits：`<type>(<scope>): <summary>`，破坏性变更加 `!` 并在
  footer 写 `BREAKING CHANGE:`。
- 一次提交一个逻辑变更；文档/测试/代码同属一个变更才可合提。
- CHANGELOG 历史条目不改写；新条目进 Unreleased。

## 与所有者协作的规则（所有者明确要求，必须遵守）

- **先方案、后执行**：开工前先把方案给所有者，得到明确同意后才动手；不要
  "给了方案就自己开始"。所有者只让你"给方案"时，不要顺带开工。
- **该自己判断的不要反问**：方案要自己端到端想清楚、给出明确推荐（哪些真正
  有用、哪些删、为什么）；只在需要所有者拍板的事项（安全边界、范围取舍、
  授权）上请其确认，不要拿自己该定的问题反复追问。
- **调度**：复杂任务按写范围拆成多个 Agent **并行**（互不重叠的目录/文件），
  不要把跨多个目录的大任务丢给单个 Agent 串行做；新任务尽量新开 Agent，
  不共享上下文时不要复用旧 Agent。
- **不打断在跑的 Agent**：只有两种情况才叫停——① 所有者否决了方向；② 它越界
  （误删、放宽安全边界）。其它调整一律发消息收窄范围、让它自己收尾；停掉等于
  丢弃上下文与已完成判断，然后重做一圈。
- **专职文档 Agent**：代码 Agent 不改 `CHANGELOG.md` / `docs/SLIMMING-PLAN.md` /
  `docs/CODEMAP.md`，完成后输出「文档交接 handoff」；由 `docs-writer` 统一更新
  文档并提交 `docs:` 类型的 commit（它只暂存文档文件，不 push、不改历史）。
- **延迟验证**：改动完成后统一跑一次构建/测试，由**新开的独立只读 verifier**
  执行；不要每改一步就反复跑构建测试。
- **持久化**：进度、决定、遗留事项必须写入共享任务板与时间线（以及本文件），
  不能只留在会话上下文里。
- **不空等**：派单后继续推进可并行的工作，不要用 `wait_agent` 空等回调。
- **所有者已定的安全结论**：
  - 不得把宿主 `docker.sock` 挂进任何容器——那等于把宿主 root 交出，边界等于零；
  - 容器沙箱（`artex-runner` / `artex-worker` / `artex-egress-proxy` 及 sandbox
    运行时）已删除；部署为单容器（容器即边界，agent 命令在 artex 容器内以受限
    uid 执行），`ARTEX_SANDBOX` 开关与 `SandboxRequired` 已移除；
  - 保留且不得放宽：target gate、egress deny、`task_scope_egress` fail-closed、
    operator scope 审批、never 列表、intercept、landlock/path_access、认证与密钥。
