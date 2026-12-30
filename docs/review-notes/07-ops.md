# 07 运维与周边审阅笔记（cmd / archivestore / config / deploy / docker / scripts / docs / skills / notify / chatbridge / report 等）

> 只读审阅；引用均为审阅时行号。规划依据：`docs/PLAN-ctf-focus.md`（P1/P2 已完成、P3 未开始、P4=archivestore 保留待优化）、`docs/ctf-mode.md`。

## 1. 一句话总述

本块覆盖"入口二进制 + 构建部署链路 + 周边能力包（归档/通知/报表/IM 桥/技能/文档/脚本）"：核心是 artex 面板 + artex-runner + 每任务 worker/egress-proxy 四容器形态，周边大量组件（S3 归档、9 个 IM 通道、Telegram 桥、helm、词表/报告、企业向 skills）是为"企业渗透平台"而非 CTF 准备的。

## 2. 目录 / 入口 → 作用表

### cmd/ 13 个入口二进制

| 二进制 | 用途 | 被谁构建/启动 | CTF 核心 |
|---|---|---|---|
| `artex` | 面板后端：PG 双图存储、事件驱动探索引擎、JSON API、内嵌 Next.js UI（`-tags embedui`） | 根 `Dockerfile` build 阶段→`/app/artex`，容器 PID1 由 `start.sh` 守护；install/update.sh 本地构建 | ✅ |
| `artex-runner` | 沙箱执行器：唯一持 docker.sock 的服务，HTTP :8789（Bearer token），按任务创建 worker+egress-proxy；后端可选 docker/kube（`ARTEX_RUNNER_BACKEND`） | `docker/Dockerfile.runner`；compose 服务 `artex-runner` | ✅ |
| `artex-egress-proxy` | 每任务出口白名单代理（HTTP CONNECT :3128 + SOCKS5 :1080），执行 scope/never-list/审计 | `docker/Dockerfile.egress-proxy`；由 runner 每任务拉起 | ✅ |
| `artex-exec-wrap` | worker 内四角色：PID1 init 收割孤儿、`--kill-uid`（runner 以 uid 10001 清进程）、Landlock+超时 exec 包装 | `docker/Dockerfile.worker`、`Dockerfile.mcp-rea`；runner/MCP 容器内调用 | ✅ |
| `artex-nmap` | 安装为 worker 的 `/usr/local/bin/nmap`：逐 port 经任务 SOCKS5 代理的 TCP connect 扫描（修复 stock nmap 无视 ALL_PROXY，#1060） | 同上；worker 内 agent 调用 | ✅ |
| `artex-adb` | worker/REA 镜像里的 adb shim（装成 `adb`）：起 broker、指 `ADB_SERVER_SOCKET`、exec 真实 adb | `Dockerfile.worker`、`Dockerfile.mcp-rea` | ⚠️ 移动场景件 |
| `artex-adb-broker` | 任务级 ADB 协议 broker：loopback 监听、钉单设备 serial、拒 host:kill/reboot 等 | 同上；由 adb shim 拉起 | ⚠️ 同上 |
| `artex-adb-relay` | worker 侧 TCP→SOCKS5 中继（ADB 字节全部过出口代理） | `Dockerfile.worker` | ⚠️ 同上 |
| `artex-android-surface` | 离线 APK 静态面提取（不执行代码、不联网） | `Dockerfile.worker`；agent 工具 | ⚠️ 同上 |
| `artex-mcp-bridge` | 任务专属 MCP 容器内的 stdio↔Unix socket 桥（无 TCP、无 docker 访问） | `Dockerfile.mcp-rea`；runner 创建 MCP 容器用 | ✅（MCP 框架件） |
| `artex-mcp-server` | 把运行中 ARTEX 以 MCP stdio 暴露给 IDE/外部客户端（不暴露审批决策端点） | 操作者自行 `go build`（`docs/MCP_SERVER.md`） | ➖ 可选 |
| `artex-archive-check` | 上传/回读/删除自检配置的对象存储连通性（不触任务数据） | `go run ./cmd/artex-archive-check`（`docs/task-archive-storage.md:180`） | ➖ 随 S3 存废 |
| `artex-evidence-verify` | 离线校验 findings md-zip 导出（SHA-256/签名/流量绑定） | 操作者自行构建（仅 docs/CHANGELOG 提及，不进任何镜像） | ✅ 证据链 |

### 周边目录

| 目录 | 规模 | 作用 | 保留判断 |
|---|---|---|---|
| `archivestore/` | 6 文件 1585 行 | S3 兼容冷任务归档客户端（仅实现 375 行，测试 1210 行） | 保留（P4），见 §6 |
| `config/` | 13 文件（11 个测试） | config.json+env 加载、DSN 组装与 Redact 脱敏、KeyDir/SkillDir 解析；`task_user_agents.go` 扫描 UA 池 | ✅ 核心 |
| `deploy/helm` | 23 文件 | K8s chart（panel+postgres+runner+kube 后端，无 docker.sock）；chartcheck/e2e-k3d 测试 | ⚠️ Docker-only 下存废待定 |
| `docker/` | 7 文件 | runner/worker/egress-proxy/jepa/mcp-rea 五个 Dockerfile + playwright npm 锁 | ✅（jepa/mcp-rea 视场景） |
| 根 `Dockerfile` | 437 行 | 面板镜像唯一构建入口，含工具/词表/模板烘焙 | ✅ |
| `build.sh` | 347 行 | 唯一发布构建路径：前端→嵌 UI→交叉编译→zip+SHA256（原子回滚） | ✅ |
| `install.sh`/`update.sh` | 478/296 行 | 首装/升级向导（Docker 或本地 go build 两路） | ⚠️ 尽力而为（P2 决定 2） |
| `start.sh`/`start.bat` | 82/42 行 | 守护重启循环 + SIGTERM 转发（Docker ENTRYPOINT 用 start.sh） | ✅ |
| 9 个 `docker-compose.*.yml` | 555 行 | 8 个 overlay，见 §4 | 各别处理 |
| `scripts/` | 49 文件 | 分组见下 | 多数保留 |
| `docs/` | 57 文件 | 索引见 §2 末 | 见各条 |
| `skills/` | 23 目录 | agent 技能库，运行时挂载 `./skills:/app/skills` | 分类保留 |
| `notify/` | 48 文件 11.8k 行 | 出站通知：钉钉/飞书/企微/Telegram/Slack/Teams/Line/邮件/webhook 9 通道（`notify/channel.go:64-73` 注册表），带掩码、redact、SSRF 守卫、限速 | ⚠️ CTF 低频 |
| `chatbridge/` | 13 文件 | **入站** IM 操作（聊天下任务/审批）；transport 注册表只有 Telegram（`chatbridge/bridge.go:133`） | ⚠️ CTF 低频 |
| `report/` | 13 文件 3.5k 行 | 交付物渲染：Markdown/CSV/JSON findings 报告（含注入防护、fence） | ⚠️ CTF 模式不自动跑 reporter（`docs/ctf-mode.md:44`），手动仍可用 |
| `cvss/` | 2 文件 | CVSS v3.1 base vector 解析评分 | ➖ 企业向但极小 |
| `telemetry/` | 3 文件 | OTel（OTLP/HTTP）trace 导出 LLM/tool 调用，OTEL_* 环境变量 opt-in | ➖ 保留（默认 off） |
| `sidequestion/` | 12 文件 2.2k 行 | `/btw` 侧问：从 agent 上下文快照回答操作者插问 | ➖ 体验件，可留 |
| `internal/` | 18 文件 | clihelp（**双语 UI 字符串残余**）、dataenvelope（不可信输出消毒）、homoglyph、managementnet（管理网段判定）、proxyguard（代理共享限额）、testnet（测试）、vedascatalog（企业漏洞目录） | 混合；vedascatalog 偏企业 |
| `requirements/` | 3 文件 | Dockerfile 用的 pip 全哈希锁（system/bbot/bbot-meteorjson） | ✅ |
| `screenshots/` | 13 PNG | README 截图 | P3 → `docs/images/` |
| `.github/` | — | dependabot、issue/PR 模板、bot.yml（triage 机器人）、ci.yml（go 检查/分片测试/govulncheck/shell/helm）、release.yml（GHCR baarai/* 面板+runner+worker+egress-proxy+jepa 矩阵 + 多平台 zip + SBOM）、stale.yml | 需随 P3 联动 |
| `.agents/` | 1 技能 | `skills/git-commit`（`skills-lock.json` 锁定自 awesome-copilot） | 保留 |
| 根 `README/INSTALL/SECURITY/CONTRIBUTING/CHANGELOG/AGENTS` | — | 门面文档；INSTALL 含非 Docker 路径（P2 后应清理） | 保留 |

### scripts/ 分组

- **开发/验证**：`dev.sh`（后端+前端热重载）、`verify.sh`（复刻 CI）、`test-verify.sh`
- **运维**：`backup.sh`（PG+data 轮转备份）、`rotate-secrets.sh`（jwt.key/secret.key 原子轮换+重加密）、`reset-password.sh`、`extract-changelog-section.sh`
- **发布/构建测试**：`test-build-packaging.sh`、`test-start-sh.sh`、`test-runner-token.sh`、`test-docker-sock.sh`、`test-backup-*.sh`、`test-reset-password*.sh`、`test-rotate-secrets.sh`
- **评测**：`xbow_bench.py`+`test_xbow_bench.py`、`benchmark/`（compare_runs/drost/ground_truth，XBOW 基准——CTF 相关保留）
- **杂项/研究**：`docker-memory-lab.sh`（#2413 内存实验）、`knowledge/build.py`、`sql/`（手工索引脚本）、`submission_review/`（提交物审查）、`posture_check.py`/`assessment_waf_check.py`（企业评估）

### skills/ 23 项（CTF 直接 ✅ / 场景件 ⚠️ / 企业向 ➖）

✅ api-recon、api-security、bbot-recon、nuclei-scan、playwright-cli、finding-evidence（证据规范）、third-party-code-review（供应链安全基线）、rea（逆向 MCP）、ghidra、binary-security-review、codeaudit、greybox-source、homoglyph
⚠️ android-device / android-surface（移动 CTF 场景，随 plugins/android）、patch-diff（CVE 复现，pwn/web 部分有用）、electron-fuses（客户端审计）
➖ ad-network-audit（内网 AD）、cloud-k8s-audit（云/容器合规）、gsc-sast（GSC MCP SAST/SCA）、scopesentry（商业平台 MCP）、ai-app-security（企业 AI 应用）、edr-bypass-re（红队运营）

### docs/ → 主题索引（57 项，†=Docker-only 后遗留/低相关）

- **规划/模式**：PLAN-ctf-focus.md（改造总纲）、ctf-mode.md（CTF 任务模式差异表）、XBOW_BENCHMARK.md
- **架构/运维**：ARCHITECTURE.md（代码级架构伴读）、OPS.md、SANDBOX.md、LANDLOCK.md、network-access.md、login-guard.md、scanner-user-agent.md、runtime-script-targets.md、llm-data-retention.md、local-models.md、maas-cache-affinity.md、context-telemetry.md、go-test-isolation.md†（dev）、local-systemd-deployment.md†、install-video-script.md†、bubblewrap-backend-plan.md†（历史决策）、sandbox-runtime-evaluation.md（历史研究）
- **流量/证据**：traffic-har / traffic-rewrite-rules / traffic-socks5 / traffic-socks5-udp / traffic-tamper-hooks / traffic-transparent、vulnerability-traffic-evidence.md、proof-bundles.md、identity-diff.md、injection-probes.md
- **场景 sidecar**：ghidra.md、android.md、binary-surface.md、code-graph.md、jepa.md、dreamer-proposal/background/settings.md（记忆巩固研究）、RSI.md、rsi-lessons.md、openapi-surface.md、external-surface-methodology.md、browser-navigation.md、browser-sessions.md
- **企业向**：vedas-catalog.md†、managed-execution-scope-and-audit.md†、operator-advisory-review.md†、ai-pr-review-technology.md†、chat-bridge.md、MCP_SERVER.md、MCP-CONTAINERS.md、task-archive-storage.md、clean-room-retest.md、docker-memory-lab.md†、examples/artex.service†（systemd 遗留）

**ARCHITECTURE.md 吻合度（仅本块视角）**：Package map（`docs/ARCHITECTURE.md:100-125`）列了 cmd/artex/config/db/agent/server/traffic/evidence/intercept/guard/egress/llmpool/mcphttp/notify/report/sidequestion/skills，但**缺 archivestore、cvss、telemetry、chatbridge、internal/\* 行**，archivestore 全文 0 次提及——P4 优化前应先补文档行。叙述（双图、~270 路由、embedui 前端）与实际目录吻合。

## 3. 关键入口与调用关系

- 面板启动：`cmd/artex/main.go:95` main → `RunExecShimIfRequested`（:98，Bash shim/MCP drop 复用同一二进制）→ `server.SealProcessEnv`（:100，起 listener 前把密钥逐出 /proc/environ）→ `run()`（:115，`-addr` 默认 127.0.0.1:8787、`-proxy` 8788、`-data`、config 快照日志 :38-67）。
- 配置解析：`config/config.go:115 Path()`（ARTEX_CONFIG→./config.json→二进制旁）；`:199 PostgresDSN()`（env 分件优先，percent-encode 密码）；`:71 KeyDir()`（ARTEX_JWT_KEY_DIR=/app/keys，绝不放可浏览的 data/）；`:523 Redact()`。
- 沙箱链路：面板 `server/sandbox.go:84`（ARTEX_SANDBOX=required 且无 runner 即拒跑）→ `sandbox/client.go:174-254`（/v1/health、/v1/tasks/{id}/exec、exec/{eid}/cancel、kill、DELETE、egress-dial、/mcp）→ runner `cmd/artex-runner/main.go:316`（:181 `buildBackend` 选 docker/kube；:303 无 ARTEX_RUNNER_TOKEN 拒启）→ `sandbox/runner.go:57-65` 路由 → `sandbox/docker.go` 每任务建 `artex-task-<id>` internal 网络、worker（read-only rootfs、uid 10001）+ `artex-egress-proxy`（`cmd/artex-egress-proxy/main.go:29-95`：scope/never-CIDRs/deny 规则/ADB 端点校验后起代理）。
- worker 内执行：runner 经 `artex-exec-wrap`（`cmd/artex-exec-wrap/main.go:3-25` 四角色）以 Landlock+超时运行 agent 命令；`nmap`/`adb` shim 都强制回落到任务代理。
- MCP：runner 建任务专属 MCP 容器（`Dockerfile.mcp-rea`），容器内 `artex-mcp-bridge`（`cmd/artex-mcp-bridge/main.go:1`，仅 Unix socket）。
- 归档：`server/server.go:244` 持 `archivestore.Store` → `server/task_archives.go:43 FromEnv()`（默认 local 返回 nil）→ 打包 `server/task_archive_package.go:748-790`（tar+zstd level 10）→ 远端 `server/task_archive_remote.go:26`（`archive_path` 以 `s3://` 前缀区分本地/远端；outbox journal 桥 PG 事务与对象存储）→ 元数据表 `db/schema.sql:646 task_archives`。

## 4. 构建与部署链路

**根 Dockerfile（面板）**：`web`（node:22 锁 digest，npm ci --ignore-scripts）→ `build`（golang:1.26.12，复用前端产物，经 build.sh 同一 flags 产 `/app/artex`）→ `tools`（钉版+逐资产 SHA-256 的 nuclei/httpx/subfinder/katana/ffuf/dalfox，sqlmap 浅克隆钉 commit；烘焙 nuclei-templates v10.5.1 钉 commit；**P1 词表构建期从 SecLists 2026.2 稀疏检出 4 文件+LICENSE 逐个 sha256**，:180-220）→ `runtime`（python:3.12-slim + apt recon 工具集 + `requirements/requirements-system.lock` 哈希装 pip + node 22 tarball 钉摘要 + bbot 3.1.0 独立 venv（orjson→meteorjson CVE 修补，:298-339）+ Playwright 三件套钉版 + 建 uid 10001 artex-exec 账号（:408）+ **删除全镜像 setuid 位**（:424）+ COPY skills + VOLUME data/keys + EXPOSE 8787/8788 + ENTRYPOINT start.sh）。

**其余镜像**：`Dockerfile.runner`/`Dockerfile.egress-proxy`（debian-slim 只装一个 Go 二进制，均断言 ELF 架构防 #1458）；`Dockerfile.worker`（read-only rootfs、uid 10001、cap_drop ALL，装 exec-wrap/nmap/adb 三件套/android-surface/ffuf，与根 Dockerfile 保持 FFUF/FRIDA/platform-tools 钉版一致，由 `sandbox/dockerfile_pins_test.go` 校验）；`Dockerfile.jepa`（PyTorch CPU 哈希锁）；`Dockerfile.mcp-rea`（temurin21+node24，装 bridge/exec-wrap/adb）。

**compose 形态**：基线 = postgres（pg:16-alpine 钉 digest， scram）+ artex + artex-runner 常驻，worker/egress-proxy 仅 `build-only` profile 供构建/拉取；网络三分：runner-net(internal)、egress-net(bridge)、capture-net(internal，任务代理链到 8788 录制)；runner 经 `ARTEX_CAPTURE_UPSTREAM` 链式抓取。Overlay：`sandbox`（0.7.1 后冗余兼容件）、`desktop`（bind→named volume 修 Windows/macOS 隔离自检失败）、`orbstack`（data-init + volume subpath）、`selinux`（:Z/:z 重标）、`egress`（egress-guard 宿主防火墙 NET_ADMIN，固定 172.31.250.0/24）、`ghidra`（外部镜像钉 digest、internal 网无宿主端口、read_only 4g 限额）、`jepa`（:8790 sidecar + train/fetch 一次性任务，ARTEX_JEPA_TOKEN 必填）、`bench`（**引用 git-ignored 的 Dockerfile.bench 与 bench/，fresh clone 无法运行——死配置**）。GHCR 预构建模式经 `.env` 四个 `ARTEX_*_IMAGE` 变量启用，`pull` 必须带 `--profile build-only`。

**脚本链**：`build.sh` 是唯一发布路径（--release 五目标 zip + SHA256SUMS 原子替换回滚；包内附 start.sh/start.bat + skills + config.example.json）；`install.sh` 两模式（全 Docker / 本地 go build，缺 Docker 时 **`curl get.docker.com | sh`** :159、生成 POSTGRES_PASSWORD/ARTEX_RUNNER_TOKEN 写 .env、compose up）；`update.sh`（git pull --ff-only 失败即中止、stamp ARTEX_VERSION/REVISION 进 .env、校验 docker.sock 权限后 compose build artex artex-runner + build-only 两件、DB 靠 schema.sql 幂等"重启即迁移"）；`start.sh` 仅做退避重启+信号转发。

## 5. 安全边界要点（AGENTS.md 关注项）

- 密钥/配置：`.env.example`（494 行）是配置面唯一清单；`ARTEX_SECRET_KEY` 空=首启生成 `keys/secret.key`（丢了密文作废）；`ARTEX_RUNNER_TOKEN` 在 compose 是 `:?` 必填（docker-compose.yml:232、287）；install/update.sh 自动补生成；面板 `SealProcessEnv` 起进程前清 /proc/environ；`config.Redact` 保证日志 DSN 不泄密。未读取 .env 实值。
- 端口暴露：8787 默认绑 127.0.0.1（`ARTEX_BIND_ADDR`，改 0.0.0.0 需操作者自觉）；8788 录制代理**硬绑 loopback**；runner :8789 仅 internal runner-net + Bearer；ghidra/jepa 无宿主端口；egress 模式下 artex DNS 指向 dnsmasq。
- 特权面：runner 是唯一 docker.sock 持有者，但 no-new-privileges + cap_drop ALL + CHOWN；panel 无 docker.sock；worker rootfs read-only、无 setuid 文件、uid 10001、cap_drop ALL；Landlock enforce 默认。CTF 改造**不得放宽**这些（红线）。
- 脚本行为：install.sh 会联网装 Docker（curl|sh，INSTALL.md 有说明但 README 未醒目提示）；update.sh 会 git pull 并重建；二者不迁移数据。`scripts/rotate-secrets.sh`/`reset-password.sh` 处理在线密钥，CTF 单机场景可用但注意 .env 权限。
- 依赖钉版质量高：全部基础镜像 digest 钉住、第三方二进制逐资产 SHA-256（不信任发布方 checksums）、pip 全哈希锁、CI 有 govulncheck——值得保持。

## 6. CTF 视角

### P3「特定场景目录移出仓库根」候选清单（含 PLAN 表未列的补充）

1. `jepa/`+`jepa_service/`+`docker/Dockerfile.jepa`+`docker-compose.jepa.yml`+`docs/jepa.md`+release.yml jepa 镜像矩阵 → **删或 `plugins/jepa/`**（世界模型，CTF 用不到；牵连 CI 矩阵与 .env.example 段）。
2. `ghidra/`+`docker-compose.ghidra.yml` → `plugins/ghidra/`（RE 场景件，保留能力但集中）。
3. `android/`+`cmd/artex-{adb,adb-broker,adb-relay,android-surface}`+worker Dockerfile 相关段 → `plugins/android/`（go build 路径牵连大，最后做）。
4. `binaryintel/`、`codegraph/` → `plugins/`（灰盒/二进制场景件）。
5. `extension/` → `integrations/browser-extension/`。
6. `chatbridge/`、`notify/` → `integrations/` 或直接精简（CTF 单机低频；server/ 引用面广）。
7. `deploy/helm` → `deploy/docker-compose/` 或并入 `docker/`；**K8s/helm 后端在 Docker-only 下本身可议删**（连带 ci.yml helm job、chartcheck）。
8. `screenshots/` → `docs/images/`。
9. **补充**：`docker-compose.bench.yml` → 直接删（引用的 Dockerfile.bench/bench/ 不在仓库，fresh clone 死配置）。
10. **补充**：`docs/examples/artex.service`、`docs/local-systemd-deployment.md`、`internal/clihelp` 双语残余 → P2 尾巴，随 P3 清。
11. 根 `Dockerfile` 暂留根目录（compose `build.context=.` 默认找根 Dockerfile；移动需同步 `dockerfile_pins_test.go` 与 release/ci）。

### archivestore/ 现状与优化方向（P4"需要优化的第一步"）

- **现状**：包内唯一实现文件 `s3.go`（375 行）+ 5 个测试文件（1210 行，测试:实现≈3:1）。存的是**冷任务整包 `task-<id>-<aid>-<sha>.tar.zst`**（workspace 全目录、transcripts、spill；zstd level 10，`server/task_archive_package.go:748`），元数据在 PG `task_archives` 表（`db/schema.sql:646`），`archive_path` 以 `s3://` 前缀切换本地/远端。**默认 `ARTEX_ARCHIVE_STORAGE=local` 时本包零参与**（`FromEnv` 返回 nil，`archivestore/s3.go:46-49`）；evidence/traffic 留在 PG，不进包。
- **实现评价**：质量高——HTTPS-only endpoint（loopback 例外）、强制 SSE(AES256/aws:kms 不可关)、prefix/bucket 严格校验、上传后分块全量回读验 SHA-256 + 版本钉死(IfMatch/VersionID)、验证失败删刚上传版本、禁 307/308 跨源重定向。代价：`aws-sdk-go-v2` 全家桶依赖（go.mod:8-12）、上传回读双倍流量、versioned-bucket 逻辑对 MinIO 类兼容存储未必适用。
- **优化候选（均需所有者点头再动）**：① CTF 自托管几乎只配 local → 把 S3 后端拆到子包/构建 tag，主链路去 aws-sdk 依赖；② 若留 S3，回读校验改为可选（默认服务端 checksum）降成本；③ 与 P4 联动先在 ARCHITECTURE.md 补 archivestore 行；④ 保留 `cmd/artex-archive-check` 作运维自检。

### 周边取舍（CTF）

- 需要改造：`report/`（CTF 交付重点是 flag 证据链不是企业报告，保留但降级）、`notify/`（可只留 webhook+email，9 通道缩编）、`chatbridge/`（低频可移 integrations）、`skills/` 中 ➖ 类 6 项（移除或随场景包）。
- 基本无用/可议删：`internal/vedascatalog`（企业漏洞目录）、`scripts/posture_check.py`、`scripts/assessment_waf_check.py`、`deploy/helm`、jepa 全套、`docker-compose.bench.yml`。
- 应保留：`evidence-verify`/`finding-evidence` skill/traffic 证据文档（CTF 证据链刚需）、`telemetry/`（默认 off）、`sidequestion/`、`scripts/benchmark/`+`xbow_bench.py`（CTF 基准）、`requirements/`、`.agents/skills/git-commit`。

## 7. 疑问与值得深入的点

1. `internal/clihelp` 仍在产出双语 banner/帮助串（`cmd/artex/main.go:88-90`）——P2"放弃多语言"是否应把 clihelp 一并退役？
2. `docker-compose.bench.yml` 依赖 git-ignored 文件，是删还是补进仓库？
3. ARCHITECTURE.md Package map 缺 archivestore/cvss/telemetry/chatbridge/internal 行——补文档是否并入 P4 第一步？
4. release.yml 继续构建推送 `artex-jepa` 到 GHCR；若 jepa 移出，矩阵与 `.env.example:175` 的 ARTEX_JEPA_IMAGE 需要同轮清理——执行时序？
5. archivestore 精简若去 S3，波及 `server/task_archive_remote*.go`、compose/env 的 12 个 `ARTEX_ARCHIVE_S3_*`、go.mod aws-sdk 依赖——按红线须所有者裁决，先出 RFC 还是直接试拆？
6. `artex-evidence-verify`/`artex-mcp-server`/`artex-archive-check` 不进任何镜像也不进 release zip，操作者需手搭 Go 环境——是否值得加进 worker 镜像或 release 产物？
7. helm/kube 后端（`sandbox/kube.go`、compose overlay 无）与 Docker-only 定位冲突到什么程度——P3 时删还是移 `deploy/` 保留？
8. `ARTEX_WORKER_EXTRA_BINDS`/`EXTRA_BIND_ROOTS` 的 default-deny 门很复杂（.env.example:57-90 注释）；CTF 场景是否可简化文档表述（不改语义）。
