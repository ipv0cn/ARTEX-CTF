# 05 · 安全执行层审阅笔记（r-sec，只读）

审阅对象：`sandbox/ landlock/ guard/ egress/ egress-guard/ hardening/ evidence/ oob/ wire/`
+ `cmd/artex-exec-wrap`、`cmd/artex-runner`、`cmd/artex-egress-proxy`、`cmd/artex-evidence-verify` 的沙箱侧接口。
方法：读包注释与核心实现，`grep` 反查调用点；结论以代码为准，与 docs 不符处已标注。
时间：2026-12-30。所有路径相对仓库根 `/data/ARTEX-CTF`。

---

## 1. 一句话总述

这一层负责**把 agent 的每一次命令与每一次出站连接，落到"容器隔离 + 内核文件系统白名单 + 独立出口代理 + 只追加审计"四道强制点上，并把结果固化成可离线校验的证据链**——即"权限从哪来（scope/target gate）→ 在哪执行（runner/worker/wrap）→ 能连谁（egress policy）→ 留下了什么（evidence/oob）"。

---

## 2. 目录 → 作用表

| 目录 | 作用 | 机制类型 | 体量（非测试 Go 行数量级） | CTF 是否必须保留 |
|---|---|---|---|---|
| `sandbox/` | worker 执行后端契约与**唯一的出口策略实现**：runner HTTP API（bearer）、Docker/K8s 后端建 worker+egress 代理+internal 网络、exec 校验、`EgressPolicy`（allow/deny/never/DNS pin/CONNECT/SOCKS5/panel-dial）、ADB 协议过滤、extra binds 白名单 | **内核强制（经由 Docker daemon 的 namespace/caps/ro rootfs/cgroup）+ 用户态策略（代理）+ 审计（JSONL）** | ~42k 行（含大量测试；`docker.go` 3605、`policy.go` 2124、`kube.go` 2200） | **必须**。删掉就没有隔离与 scope 落地，只剩"提示词自律" |
| `landlock/` | 内核 Landlock  LSM 绑定 + **worker 文件系统白名单本身**（`WorkerPolicy()`），`artex-exec-wrap` 在 exec 前把它套到自己及全部后代线程 | **内核强制**（唯一一处真正的进程级、不可扩权、跨 setsid/双 fork 继承） | 1543 行 | **必须**。防逃逸/防误读面板密钥与别的 task 工作区 |
| `guard/` | 工具调用前置钩子的**装配层**：PreToolUse 顺序（歧义 JSON key → intercept 规则/judge → target gate → stateful baseline → advisor）、失败归因（Observer/G5）、审计 ring | **用户态检查**（每工具调用一次，进程内；本身不含策略数据，策略在 `intercept/`+DB） | 3001 行（`guard.go` 623 + 测试） | **必须保留接线**，但可按 CTF 场景精简规则集与 judge |
| `egress/` | **不是出口授权**：平台自有 HTTP 请求（WebFetch/http 自定义工具/enrich）的**噪声治理器**——令牌桶、每主机与全局并发、抖动、429/503 退避、GET 合并缓存、UA、JS 反爬 checkpoint 识别、pace 标记 | **用户态限速/重试策略**（无 allow/deny） | 2697 行 | CTF 基本可关（默认 `off` 已是直通）；`backoff`/`BotCheckpoint` 可留 |
| `egress-guard/` | 独立的**主机 netfilter 方案**（dnsmasq + ipset + iptables `DOCKER-USER`）：DNS 驱动的域名→IP 放行、反欺骗、bootstrap fail-closed deny | **内核强制（netfilter）**，但仅覆盖"面板直跑"的非 sandbox 部署 | 12 文件，shell 为主（`entrypoint.sh` 469） | 与 per-task 代理功能重叠；CTF+Docker 沙箱下**优先级低**，可列为可选/精简候选 |
| `hardening/` | 一包**可选 intercept 规则**（第三方代码获取前的操作员批准）+ 应用脚本 + 规则回归测试 | **用户态绊线**（README 自称 "tripwire, not a boundary"） | 4 文件（仅 1 个 Go 测试） | 可选；CTF 里 clone/pip 是日常，规则默认不播种、不开启 |
| `evidence/` | finding 与流量快照的**不可变绑定**：内容寻址 blob（sha256）、事务绑定/跨任务拒绝、蜜罐(decoy)流量剔除、PoC bundle（可重放步骤+断言+参数化密钥）、离线 ZIP 校验 | **完整性/审计**（非控制） | 10357 行（`poc_bundle.go` 4349、`exportverify/verify.go` 819） | **强烈建议保留**：CTF 交题/复盘/防幻觉全靠它 |
| `oob/` | 自托管带外验证：HMAC token 探针分配（绑 task/intent）、纯 Go HTTP + RFC1035 UDP/TCP 权威 DNS 监听、出站索引回绑、回调→exchange 归因 | **能力（入站监听）**，非边界 | 3085 行（`oob.go` 1191） | **CTF 必需**（SSRF/盲注/RCE 无回显时唯一证据） |
| `wire/` | **原始 HTTP/1.1+HTTP/2 收发层**（不经 net/http 规范化）+ 走私/反走私/竞争/WAF 差分原语。确认：**是"线路(wire)格式"含义，不是内部 RPC 协议** | **攻击原语**；安全性取决于**注入的 dialer** | 8903 行（`rawhttp.go` 1169、`race.go` 951、`waf_evasion.go` 1102） | **CTF 核心武器**（走私/竞态/desync 是高频题型） |
| `sandbox/rea/`（子目录） | 仅 `package.json`/`package-lock.json`：钉住 REA(Frida) MCP 的 npm 依赖，由 `sandbox/dockerfile_pins_test.go:363-410` 与两个 Dockerfile 的 `FRIDA_VERSION` 对齐 | 供应链固定 | 无 Go 代码 | 场景件（P3 候选），与执行边界无关 |

> 注：`sandbox/` 名义上是"沙箱"，实质是**三种东西的合集**：runner 服务端契约（`runner.go`/`validate.go`/`types.go`）、后端生命周期（`docker.go`/`kube.go`/`docker_mcp.go`）、以及 **egress 代理与策略**（`policy.go`/`proxy.go`/`never.go`/`panel_dial.go`/`upstream.go`/`adb*.go`）。审阅/改造时应把第 3 组当成独立子系统看。

---

## 3. 关键入口与核心类型/函数

### 3.1 契约与入口

- `sandbox/types.go:15-161` — 钉死的常量集：`ModeRequired`/`ModeOff`、`WorkerUID/GID=10001`、端口 `3128/1080/3129/3130/8789`、`MaxTimeoutMS=3600000`、`MaxOutputBytes=1MiB/流`、`MaxDenyRules=4096`、`WorkerExtraBindRoot=/mnt/extra`、标签 `artex.task/component/managed_by/landlock/worker_memory_profile`。
- `sandbox/types.go:445` — `ModeFromEnv()`：**`ARTEX_SANDBOX` 未设即 `required`**（默认安全）。
- `sandbox/types.go:462` — `CheckRunnerToken()` 拒绝未展开的 `$(`/`${`，防止"把生成命令当密钥"。
- `sandbox/runner.go:40-67` — `NewRunnerServer()`：空 token 直接拒绝启动；**9 条路由全部 `withAuth`，含 `GET /v1/health`**。
- `sandbox/runner.go:80-93` — `withAuth()`：`subtle.ConstantTimeCompare` 比 bearer。
- `sandbox/runner.go:20-28` — `Backend` 接口（`Ping/Recover/WorkerCount/Exec/CancelExec/Kill/Delete`）= 后端边界。
- `sandbox/client.go:30` — 面板侧客户端显式 `Proxy: nil` 且关 keep-alive（注释点명 issue 1191：曾出现 worker 输出串进后续响应状态行）。

### 3.2 exec 校验（"命令进来"这一步）

- `sandbox/validate.go:199` — `ValidateExecRequest()`：argv 非空/无 NUL、task id、exec id、超时、scope 归一化（`canonScopeDomain:319`/`canonScopeCIDR:399`，**非法条目丢弃并记录**）、capture CA 校验（`validateCapture:423`）。
- `sandbox/validate.go:105` — `IsForbiddenEnvName()`：`ARTEX_*`、`PG*`、`AWS_*`、`GCP_*`、`AZURE_*`、`*_KEY/_TOKEN/_PASSWORD/_SECRET` 一律 400。
- `sandbox/validate.go:127` — `isReservedEnvName()`：`PATH`、四个 `*_PROXY`、五个 CA 变量、`WGETRC`、`LD_*`、`BASH_ENV/ENV/IFS/PS4/SHELLOPTS/PROMPT_COMMAND`、`PYTHONPATH/PYTHONHOME/PYTHONSTARTUP`、`NODE_OPTIONS/PERL5OPT/RUBYOPT/JAVA_TOOL_OPTIONS/GIT_SSH_COMMAND` —— 命令**不能自己改代理与信任链**。
- `sandbox/validate.go:181` — `FilterPanelEnv()`：面板环境过一遍才下发，`HOME/XDG_CACHE_HOME` 永不覆盖。

### 3.3 容器强制（Docker 后端）

- `sandbox/docker.go:2237-2273` — worker spec：`Cmd=[/usr/local/bin/artex-exec-wrap --init]`（PID 1 收尸）、`User=10001:10001`、`ReadonlyRootfs`、`CapDrop ALL`、`SecurityOpt no-new-privileges:true`、`PidsLimit 512`、`Memory`、`NanoCpus 2e9`、tmpfs `/tmp:rw,noexec,nosuid,size=512m`、`Binds` 仅 `/workspace:rw`（+ 操作员 extra binds、skills ro、capture CA ro）、`NetworkMode=artex-task-<id>`。
- `sandbox/docker.go:852` + `:2354` — `ensureNetwork(netName, internal=true)`：**任务网络是 internal，worker 没有任何出站路由**；`egress-net` 非 internal 但 worker 不入内。
- `sandbox/docker.go:798` — `taskBridgeOptions()` = `com.docker.network.bridge.*` 隔离网关 + inhibit IPv4；`:736 checkNetwork()` 逐一新建/复用网桥上复核，daemon 静默丢弃即清理并 fail closed；`:721 isPodman()` + `ARTEX_ALLOW_UNISOLATED_PODMAN_BRIDGE` 默认拒绝。
- `sandbox/docker.go:2463-2517` — proxy spec：**只有代理容器挂 `/audit:rw`**（worker 读不到、截断不了审计日志）；入 `egress-net`，链式或 panel-dial 时再入 internal `capture-net`。
- `sandbox/docker.go:3243` — `wrappedExecArgv()`：`exec-wrap [--landlock=M] [--allow-read/write=..] [--exec-id=..] <timeout_ms> -- argv...`，**零 shell 插值**。
- `sandbox/docker.go:3405/3409` — `kill-exec` / `kill-uid 10001` 通过 worker 内 exec-wrap 执行（保留 `--cap-drop ALL`，不需 `CAP_KILL`）。
- `sandbox/kube.go:846 podSecurity()`、`:916 proxyPodObj()`、`:1116/:1135 NetworkPolicy`、`:1971 kubeExecArgv()` — K8s 后端把同一套契约翻成 Pod/Service/NetworkPolicy（含 gVisor runtimeClass 选项）。
- `sandbox/extra_binds.go:68 staticRefusedHostRoots` + `:220 normalizeExtraBind()` — extra bind 必须落在操作员白名单根、目标必须是 `/mnt/extra/<sub>`、拒绝 socket/FIFO/不安全 inode 与越界前缀。

### 3.4 egress 策略（核心，务必看这几个点）

- `sandbox/policy.go:200-249` — `EgressPolicy`：`Domains/CIDRs/exactSet/*PortSet/portCIDRs`、`Never`、`ADBEndpoints/ADBSerial`、`denyDomains/denyIPs/denyCIDRs`、`Reload`（面板侧每调用重读）、`failClosedErr`。
- `sandbox/policy.go:26-49` — `defaultDeniedPrefixes`：RFC1918、loopback、link-local/IMDS、`100.64.0.0/10`、四多云 metadata、`2002::/16`、文档段等。
- `sandbox/policy.go:1500 resolveAndCheck()` — **唯一的判定函数**：字面 IP 必须命中 scope CIDR；域名先 `deniedDomain` 再 `domainMatchForPort`，解析后逐个 IP 复核 deny/management/never/需要 CIDR 的三类；双栈优先 IPv4；**解析到"本机网卡地址"直接拒**（`0.0.0.0` 服务也答那里）。
- `sandbox/policy.go:1619 Check` / `:1795 DialPinned` — 判定后**只 dial 已钉住的地址**，无 rebind 窗口。
- `sandbox/policy.go:1645 CheckPinned` — 客户端带来的 pinned IP **永不放宽**：代理自己再解析一次，pinned 必须落在解析结果内且不撞 deny，否则 `deny_pinned_mismatch`。
- `sandbox/policy.go:1757 checkTarget` — ADB 例外：**仅 SOCKS5、仅精确 ip:port、deny 仍优先、HTTP CONNECT/明文 HTTP 永不走**。
- `sandbox/policy.go:1890-2049` — `CheckURL*`/`CheckURLPinned`（WebFetch 与每个重定向跳点）。
- `sandbox/never.go:17-43` — `neverCIDRs` 从 `internal/managementnet.MetadataEndpoints()/Prefixes()` 枚举生成（注释明说"曾经一个个漏过，所以改成枚举"），并附 6to4 形式；`:87 withNAT64Never()` 给每个被拒 IPv4 段补 NAT64 形式。
- `sandbox/proxy.go:214 ServeHTTP`/`:325 handleConnect`/`:407 handlePlainHTTP`/`:534 checkHostOverride`/`:548 ServeSOCKS5` — CONNECT 与明文分别判定；**URL 定目标、`Host` 头只当数据**，但被 deny 规则命中的 `Host` 仍拒。
- `sandbox/panel_dial.go:121 handlePanelDial` + `:103 verifyPanelDialAuth` — `:3130` 只接受 `CONNECT`，`Basic base64("panel:<token>")` 常量时间比较，token 随机 ≥32 hex（`:37 IsValidPanelDialToken`），工具名消毒（`:61`），`X-Artex-Pinned-IP` 只允许单值。
- `sandbox/upstream.go:68 ParseUpstreamProxy`/`:100 UseUpstreamProxy`/`:212 socks5` — 操作员上游代理：两处独立校验、12s 超时、失败 fail closed、代理自身地址入 never。
- `sandbox/adbfilter.go:27 relayADBFilteredWith` + `sandbox/adbproto.go:369 ADBAllowedDeviceService`/`:463 ADBFilterDevicesPayload` — 在代理侧解析 ADB 控制流：拒 `host:kill`、换设备、`host:forward`、`reboot`、`tcpip`，设备列表只留钉住的 serial。
- `sandbox/wire_host.go:46 wireConn` — 记录代理→直连 leg 的 `Host` 覆盖通道（第五字段 base64url + 常量时间 token）。

### 3.5 Landlock

- `landlock/landlock_linux.go:16 ABI()`、`:36 rightsFor(abi)`（ABI2 加 `REFER`，ABI3 加 `TRUNCATE`）、`:103/:114 Restrict()` — `O_PATH|O_CLOEXEC`；目录型授权走 `Openat2(RESOLVE_NO_SYMLINKS)`；`ENOENT` 只跳过不加权；文件/软链冒充目录授权直接失败；`PR_SET_NO_NEW_PRIVS` 后 `landlock_restrict_self`。**绑定在调用线程**，因此 exec 前 `runtime.LockOSThread`（`cmd/artex-exec-wrap/main.go:695`）。
- `landlock/worker_policy.go:37-95 WorkerPolicy()` — 白名单数据本身（`/workspace /home/exec` RWX、`/tmp` RW 无 X、`/usr /bin /sbin /lib* /opt` RX、`/app/skills`、`/mnt/extra` RX、`/etc /proc /sys /dev /run /var` 只读、六个字符设备 + `/dev/pts`、`/dev/kvm` 可写、pycache 前缀 RW）。
- `landlock/worker_policy.go:100-127` — `grantRefusedRoots = /app /data /keys /root /proc /sys /dev` 永不可授权；`ValidateGrantPath` 面板/runner/包装器同一函数。
- `landlock/worker_policy.go:134 WorkerPolicyWith()` — **额外授权只能加 read/write，不能加 execute**。
- `landlock/access_request.go:39 PathAccessToolDefinition()` — `path_access` 工具的说明文字由 `WorkerPolicy()` 反推，**文案与内核策略不可能漂移**。
- `landlock/notices.go:12/:15` — `DegradedNotice`/`RefusedNotice` 是 runner↔wrap 的协议标记。
- `sandbox/landlock_policy.go:27 ParseLandlockMode()` — **空值 = `enforce`**（可被内核不支持时降级为"不加约束 + 一条 stderr 警告"）；`required` 才 fail closed（exit 126）。

### 3.6 guard

- `guard/guard.go:105 preToolUse` — 判定顺序（见 §4）。
- `guard/guard.go:291 applyIntercept` — 先 `UnwrapExtraTool`（内层工具与 wrapper 都判，**取更严者**，`:446 consider`/`:421 actionRank` deny>ask>allow，`HumanOnly` 的 ask 不被 Turbo 接走）；target-only guard 仍执行**内置 deny 底线**（`:301 MatchBuiltinCall`）；无规则命中才跑 LLM fallback judge（`:356`）。
- `guard/guard.go:199 gateScope` — **target gate 默认关**（`scope.Enabled()`），关时任何调用都不会进 gate；此时 egress 是唯一底线。
- `guard/guard.go:185-195 targetGate` 接口 + `:464 requestTargets` — 真正的目标门在 `intercept/target_gate.go:231 CheckTargets` 与 `intercept/target_request.go:135 RequestTargets`；一轮调用最多复核 3 次（`targetPasses`），地址反复变化则挂 `TargetApprovalPending`。
- `guard/guard.go:538 systemBlockMessage` / `:507 TargetBlockMessage` + `:482 targetGuidance` — 把拦截明确标成"平台治理，不是目标防御"，并给"改写命令/换工具/换成 IP"这类绕过冲动逐条堵住。
- `guard/guard.go:567-591 postToolUse` — `403|forbidden|waf|blocked|rate.?limit|429|captcha|denied` 归因计数，供 planner 换策略。

### 3.7 evidence / oob / wire

- `evidence/store.go:38 hashPath` `blobs/<2hex>/<hash>.bin`；`:67 writeBody` 临时文件 + sha256 + `Sync` + rename + `syncDir`（`evidence/sync_dir_unix.go`）；`:48 verifyFile` 读回校验长度与哈希；`:561 Collect`/`:620 RunGC`（24h 宽限、目录 0700）。
- `evidence/store.go:282 Record` / `:297 Bind` / `:307 BindForTask` / `:319 BindAllowUnowned` / `:339 BindBetterForTask` — 全在 `WithEvidenceTx` + `LockTaskEvidenceTx` 内；跨任务 exchange 一律拒（`errFindingOfAnotherTask`）；疑似 decoy 直接失败回滚；`New()` 里 `pg.SetDecoyTrafficChecker(tr.SuspectedDecoys)` 把蜜罐检测接到 db 层。
- `evidence/poc_bundle.go:71 PoCBundle`（schema `artex.poc_bundle.v1`）、`:88 PoCParam`（**密钥只留占位符，原文不入库**）、`:110 PoCAssertion`（状态/content-type/location/body contains/not-contains/最小字节/基线差比）、`:122 PoCStep`（`Mutating`/`NonReplayable`/`WeakAssertion`）、`:263 BuildPoCBundle`、`:650 EvaluatePoCStep`、`:734 EvaluatePoCVerdict`、`:978 RenderReproPython`/`:1596 RenderReproShell`、`:201 DecodeHTTPBody`（gzip/deflate/zlib/br）。
- `evidence/exportverify/verify.go:1-20` — 包注释把话说得很死：**内部一致性任何能重写归档的人都能重造，真正确认"字节未变"必须靠接收方另行取得的可信 SHA-256**；`:93 Pin matched|mismatched|absent`、`:102 Outcome pass|fail|no-bound-traffic|refused`、`:67 DefaultLimits`（拒 ZIP64、条目/展开上限、`maxFailures=100`）。
- `cmd/artex-evidence-verify/signature.go:15/:48` — ed25519 签名覆盖 `"ARTEX evidence export SHA256 v1\n" + pin`。
- `oob/oob.go:30-53` — 六个 env 与上限（全局 1024 探针 / 每任务 128 / 每探针 256 次交互）；`:500 Allocate` token = `oob_ + hex(HMAC-SHA256(secret, "task|intent|label|seq|nonce"))[:32]`；`:373 NewStoreWithSecret` secret 缺省随机 → **纯内存、无持久化，重启即失效**；`:561 ReleaseTask`；`:598 IndexOutgoing` 把含 token 的出站 exchange 绑为 origin；`:686 RecordCallback` / `:729 RecordDNSCallback`。
- `oob/dns_listener.go:56 DNSListener` — 纯 Go RFC1035 权威服务（UDP+TCP），`maxDNSUDPPacketBytes 4096 / reply 512 / label 63 / name 255 / pointer 跳 16 / TCP 并发 64 / 每连接 8 查询 / 5s deadline / TTL 60`。
- 调用点：`server/oob.go:50-76` 启动监听，`traffic/oob.go:16 SetOOBStore` 由记录代理做关联，`server/finding_traffic.go:75-88` 把交互作为 finding 证据（按 `AccessOrigin` 排除自回调）。
- `wire/rawhttp.go:1-4` 包注释 = "不经 net/http 规范化的原始 HTTP/1.1+HTTP/2"；`:105 DialContext` 由调用方注入 —— 这就是策略生效的位置；`:483 DoRawHTTP`/`:616 DoRawHTTPSequence`。
- `agent/wiretools.go:433 wirePolicyDial` → `:458 useSandboxProxy := SandboxTaskDialEnabled()` → `:469/502 SandboxTaskDial(Pinned)`（沙箱内）或 `:504 intercept.PinnedDialerVia`（非沙箱，带 gate 钉住 IP）。**wire 工具自身零授权代码，安全完全依赖注入的 dialer。**
- `wire/chunked.go:11-22` 严格 RFC 9112 chunk 解析（注释指出"trim 一下就会看到目标看不到的 body"——desync 正确性基础）；`wire/waf_evasion.go:23 MaxWAFVariants=24`、`:125 CompileWAFDifferential`、`:1006 WAFDifferential(ctx, req, dial)`；`wire/race.go` 竞争模式 + h2/hpack；`wire/attack_v2.go` 结果分桶/差分（引入 `jepa`）。

---

## 4. 执行链与各边界的相互关系

```
模型产出工具调用 (Bash / py_exec / RawHTTP / WebFetch / shell_*)
   │
   ├─(1) guard/guard.go:105 preToolUse
   │        · 顶层 JSON 重复或大小写折叠同键 → 直接 block（避免规则/审计/解码看到不同字段）
   │        · 内层工具优先，取更严决策（ExecuteExtraTool 不可当逃逸通道）
   │        · intercept 规则（内置 deny 底线永在）→ LLM fallback judge → target gate → stateful baseline → advisor
   │        性质：用户态、进程内、按"这一次调用"的字符串/参数判定
   │
   ├─(2) 面板把授权数据取出：server/sandbox.go:340
   │        SELECT ... FROM task_scope
   │        WHERE task_id=$1 AND approved_by_operator=true AND COALESCE(expanded,false)=false
   │        （+ 批准时冻结的 company grants、操作员 task allow/block 规则 → DenyRules）
   │        → agent.SandboxRunInfo{TaskID, ScopeDomains, ScopeCIDRs, DenyRules, PathGrants}
   │
   ├─(3) Bash/py_exec 路径：agent/sandbox.go → sandbox.Client → POST /v1/tasks/{id}/exec（Bearer）
   │        → sandbox/runner.go withAuth → ValidateExecRequest → DockerBackend.Exec
   │        → docker exec: artex-exec-wrap --landlock=M [grants] <timeout> -- argv
   │             ├─ 内核: Docker namespace/caps-drop/ro rootfs/no-new-privs/cgroup（sandbox/docker.go:2250）
   │             └─ 内核: Landlock 域（cmd/artex-exec-wrap/main.go:695 → landlock Restrict）
   │        worker 侧 HTTP_PROXY/HTTPS_PROXY=artex-egress-<id>:3128, ALL_PROXY=:1080
   │        **worker 不在 egress-net、任务网 internal:true ⇒ 除代理外无路可走**
   │
   ├─(3') 面板直跑的原生工具路径（RawHTTP/RaceHTTP/DesyncProbe/WAFDifferential/AuthMatrix/WebFetch/verify_*）
   │        agent/sandbox.go:409 SandboxTaskDialPinned
   │        → POST /v1/tasks/{id}/egress-dial（带当前 scope/deny/capture 指纹，agent/sandbox.go:232）
   │        → runner 复核/重建代理，返回 {addr, token}
   │        → CONNECT 到 :3130（Basic panel:<token>，常量时间；sandbox/panel_dial.go:103）
   │        失败即 fail closed，绝不回落成面板直连（agent/sandbox.go:230 "no direct panel fallback"）
   │
   ├─(4) 出口判定（唯一实现，进程 = artex-egress-<id> 容器，uid 10001 与 worker 同）
   │        sandbox/proxy.go ServeHTTP / handleConnect / handlePlainHTTP / handleSOCKS5Conn
   │        → sandbox/policy.go:1500 resolveAndCheck（deny 规则 → scope → DNS → never/management/local-iface → port）
   │        → DialPinned 钉住 IP 直连（无 rebind 窗口）
   │        可选链式：sandbox/proxy.go:86 CaptureChain → 记录代理 artex:8788 → 回到 :3129 direct leg 用同一策略再判
   │        上游代理：sandbox/upstream.go（先判策略，再交给操作员代理；失败 502/upstream_proxy_error）
   │        ADB：sandbox/adbfilter.go 在已授权的精确端点上再解析 ADB 控制流
   │
   ├─(5) 记录与落库
   │        /app/data/egress-audit/<id>/egress.jsonl（只代理容器可写，worker 读不到）+ stdout
   │        traffic 记录代理 exchange → evidence.Store 内容寻址 blob + 事务绑定到 finding
   │        oob.Store 关联回调 → server/finding_traffic.go 作为证据
   │        导出 md-zip → cmd/artex-evidence-verify 离线校验（内部一致性 + 独立 pin + ed25519）
   │
   └─(6) 终止：POST /v1/tasks/{id}/kill → exec artex-exec-wrap --kill-uid 10001（扫 /proc，不信任何 agent 可写状态）
            命令超时/取消/exec 流断 → 移除 worker 容器（连带杀 Detached children；同任务其它命令返回 ErrWorkerReplaced / HTTP 410）
```

要点：**授权数据只有一条通路**——DB(`approved_by_operator=true`) → 面板 `SandboxRunInfo` → runner 请求体 → 代理容器环境变量（`ARTEX_SCOPE_DOMAINS/CIDRS`、`ARTEX_NEVER_CIDRS`、`ARTEX_DENY_RULES`）。命令自己无法参与：`ARTEX_*` 环境变量被 `validate.go:105` 拒绝，代理变量被 `:127` 保留，worker 拿不到 docker.sock 也拿不到 runner token。

---

## 5. 安全边界现状清单（AGENTS.md 关注项）

| 边界 | 实现位置 | 强度 | 默认是否生效 | 可绕过性（诚实评估） |
|---|---|---|---|---|
| **scope（授权范围）** | DB 真值 `task_scope.approved_by_operator`（`db/task_scope.go:478-501`、`AddOperatorScope:619` vs `AddAgentScope:668`）；读取 `server/sandbox.go:340`；落地判定 `sandbox/policy.go:1500` | **强**（判定发生在独立容器内，worker 无第二条路由） | 生效。无批准 scope ⇒ 全部拒绝（default-deny） | 模型侧无：agent 自行 `add_task_scope` 只写 coverage-only 行。风险在**数据侧**：Turbo 模式会把新识别资产自动升为 `approved_by_operator=true, source='turbo'`（`db/task_scope.go:661-663`、`db/turbo.go:265-320`），仅被 never 列表（`sandbox.IsNeverAllowedIP/Prefix`，含 NAT64/6to4）与全局/任务 block 规则拦；`0.0.0.0/0` 这类宽 scope 也不会隐式开放 loopback/本机网卡 |
| **target gate（目标审批门）** | 判定在 `intercept/target_gate.go:231 CheckTargets` / `target_request.go:135 RequestTargets`（**不在 `guard/`**，guard 只是接线，`guard/guard.go:185-190` 定义接口、`:366` 调用） | **中（用户态）**：每次工具调用读工具入参字符串+解析目标 | **默认关闭**（`guard/guard.go:199-202` 需 `scope.Enabled()` 为真） | 明确的设计边界：gate 批准**不扩权**，`sandbox/policy.go:196` 的错误文案直接写明"target-gate approval only clears the tool gate and does not widen worker egress"；反之 URL-only / fuzzy-IP deny 规则**只有** gate 能管（原始 socket 无等价物，`docs/SANDBOX.md:101`）。绕过面：gate 读的是"这一次调用的文本"，跨调用的间接执行（函数在上一轮定义、`subprocess` 起子进程）看不到目标——docs 与 `guard.go:153 toolAuditCommand` 一致承认 |
| **egress（出站）** | 策略实现 `sandbox/policy.go`（2124 行，一份代码两处运行：代理容器 + 面板 `EgressPolicy` dialer）；代理 `sandbox/proxy.go`；hard-deny `sandbox/never.go`；面板通道 `sandbox/panel_dial.go`；上游 `sandbox/upstream.go` | **强（用户态代理，但位置不可避）** | 生效 | 代理是用户态 Go，但 (a) 任务网 internal，(b) `*_PROXY`/`NO_PROXY`/`LD_*` 被 exec 校验保留，(c) 审计日志在 worker 不可写路径。已知不覆盖：**UDP/ICMP 不中继**（`docs/SANDBOX.md:728`，故"绕过代理直发 UDP"仅在能拿到路由时可能，internal 网络下拿不到）；`nmap` 是 `cmd/artex-nmap` 的 SOCKS5 shim，`/usr/bin/nmap` 原生结果一律 `filtered(net-unreach)`=不确定；SOCKS5 流量**不进记录代理**，故 worker 内 `ALL_PROXY` 类连接只有 egress 审计、没有 traffic 证据 |
| **sandbox（执行隔离）** | 契约常量 `sandbox/types.go`；HTTP API `sandbox/runner.go`；后端 `sandbox/docker.go`、`sandbox/kube.go`；进程包装 `cmd/artex-exec-wrap/main.go:1-25` | **内核级（Docker/K8s daemon 强制）+ 用户态 kill switch** | `ARTEX_SANDBOX` 未设即 `required`；runner 不可用 ⇒ 拒起新任务并暂停在跑任务，**不回落本地执行**（`agent/sandbox.go:763-791`、`:1033`） | 关键澄清：**仓库里没有 bubblewrap/自写 namespace/seccomp 代码**。`docs/bubblewrap-backend-plan.md:1-14` 与 `docs/sandbox-runtime-evaluation.md:5-13` 明确该方向**已被 Docker 后端取代**；`intercept/argv_compound.go:613` 出现 `bwrap` 只是把它当**包装命令解开**以免 agent 借 bwrap 躲规则。隔离强度 = Docker 本身（共享宿主内核，非 gVisor/KVM 级）；`ARTEX_WORKER_KVM=on` 会把 `/dev/kvm` 交给 worker，注释自称"widens the sandbox"（`docs/SANDBOX.md:206`），默认 off |
| **landlock（文件系统）** | 策略数据 `landlock/worker_policy.go:37`；内核绑定 `landlock/landlock_linux.go:103-184`；应用者 `cmd/artex-exec-wrap`（`--landlock=`、`--lockdown`）；模式 `sandbox/landlock_policy.go:27` | **内核强制，不可扩权**，跨 setsid/nohup/双 fork/脱离进程组继承；目录授权用 `RESOLVE_NO_SYMLINKS` | **默认 `enforce`＝"能加则加，不能加就警告后放行"**（`sandbox/landlock_policy.go:13-16`）。要严格必须显式 `ARTEX_LANDLOCK=required` | 三条硬限制（LANDLOCK.md 与代码一致）：(1) **不区分 mount 来源**——bind 进来的东西只要挂在被允许的层级下就可读，"面板数据/密钥/他人工作区不要挂进 worker"是前提；(2) 覆盖范围止于 FS：网络(ABI4)、ioctl(ABI5)、后续 ABI 的 UDP/能力/namespace 域**均未使用**；(3) `enforce` 在旧内核/gVisor 上等于**没有文件约束**，只有 stderr 一行警告；truncation 控制需 ABI 3+。额外授权只能 read/write（`WorkerPolicyWith:141` 拒 execute 授权），`/app /data /keys /root /proc /sys /dev` 永不可授权 |
| **认证（服务间/人）** | runner：`sandbox/runner.go:80-93` 全端点 bearer + 常量时间；面板-dial：每任务随机 token `sandbox/panel_dial.go:103`；记录代理 capture token：`sandbox/types.go:292-303` + `sandbox/proxy.go:267 recorderCredential`；A 端 broker 凭据；人：`server/auth.go`（bcrypt 口令、HS256 JWT、`session_active` 会话有效性、只接受 HS256 且必须带 exp） | **强**（都是常量时间比较，token 生成走 crypto/rand） | 生效；runner 无 token 直接不启动（`cmd/artex-runner/main.go:303`） | runner token 是**单一全局 bearer**（每部署一个，非每任务），HTTP 明文（`http://artex-runner:8789`），信任域 = internal docker 网络；capture token 由记录代理启动时生成、随每次 exec 下发（面板重启即换新，旧代理链会 407→502） |
| **密钥（凭据不落 worker）** | 存放：`config/config.go:61 KeyDir`（`jwt.key`/`secret.key`），加固：`server/isolation_unix.go:90-170`（0700 目录、0600 密钥、`Unreadable` 自检清单）、`server/execpriv_unix.go:312`；下发过滤：`sandbox/validate.go:105 IsForbiddenEnvName` + `FilterPanelEnv:181`；容器侧：worker 只挂 `/workspace` | **多层叠加（env 名黑名单 + 文件权限 + Landlock 拒 `/keys /data /app /root` + worker 不挂面板数据目录）** | 生效 | 三处已知"密钥可见"面：(a) ADB/上游代理的 **URL 凭据在 runner 与 egress 代理容器的环境里**，`docker inspect` 可见（`docs/SANDBOX.md:706` 明确承认）；(b) `ARTEX_SANDBOX=off` 退化模式下命令直接在面板进程里跑，Landlock 域不存在（`docs/LANDLOCK.md:429`）；(c) MCP 容器**不在 Landlock 策略内**（`sandbox/docker_mcp.go` 用镜像自带 argv、不带 `--landlock` 标志，`docs/LANDLOCK.md:202-205/431`），它们是管理员自带镜像 + 自己的挂载，隔离只剩 Docker 层 |

---

## 6. CTF 视角评价

### 6.1 必须保留（防逃逸、防误伤非目标——动了就失去"平台"含义）

1. **`sandbox/types.go` + `validate.go` + `runner.go` 的契约三件套**：argv 无 shell 插值、env 黑名单（`ARTEX_*`/`*_TOKEN`/`LD_*`/`BASH_ENV`/`PYTHONPATH`/`NODE_OPTIONS`/`GIT_SSH_COMMAND`）、`*_PROXY`/CA 变量保留、runner 全端点鉴权。这是"命令不能自己改安全参数"的唯一保证，成本极低、CTF 无副作用。
2. **`sandbox/policy.go` 的 `never` 与 management/local-interface 判定**（`:26-49`、`never.go:17-43`、`:1343 isLocalInterface`、`CheckPinned` 的"代理自己再解析一次"）：CTF 环境里靶机常和平台同网段甚至同主机，**这是防"顺手打了宿主/其它题目/元数据服务"的唯一硬底线**。注意 CTF 靶机常常就在 RFC1918 内网，所以保留机制的同时，操作员**必须**显式给靶机网段加 scope CIDR（`needsScopeCIDR` 这条路径），而不是放宽默认。
3. **任务网 `internal:true` + 每任务独立代理 + 只有代理可写 `/audit`**（`docker.go:852/2354/2480`）：worker 逃逸到别的任务或面板的最小结构性防线，也是审计可信的前提。
4. **Landlock 的机制层与 `grantRefusedRoots`**：`/keys`、`/data`、`/app`、`/root` 永不可授权这一条，是"模型读到自己家密钥"的最后防线。CTF 场景尤其要留——题库脚本、其它选手的 workspace、平台 DB 都在这些路径下。
5. **`evidence/`（store + poc_bundle + exportverify）**：CTF 的核心痛点是"证据可信 + 可复现"。内容寻址 blob、跨任务绑定拒绝、decoy 剔除、密钥参数化的 PoC bundle、离线 ZIP 校验 + 独立 SHA-256 pin——这套在 CTF 比在企业更有价值（交题、申诉、赛后复现），不建议精简。唯一可考虑的是把 `better_proof`/repair baseline 等运营面收敛。
6. **`wire/` 全套 + `oob/`**：题型直接依赖。wire 的安全前置条件是"必须注入策略 dialer"，改造时**不得**给 wire 工具加任何直连 fallback。
7. **kill switch（`--kill-uid 10001` 扫 `/proc`）**：CTF 里"起个挖矿/反弹 shell 挂在后台"是常态，这条保证 stop 真能清干净，且不依赖 agent 可写的状态。

### 6.2 企业场景才有意义、可精简或降级为可选

| 项 | 判断 | 理由 |
|---|---|---|
| `egress-guard/` 整个目录 + `docker-compose.egress.yml` | **候选删除/降级为文档** | 它解决的是"非 sandbox 部署下面板直跑工具"的主机级兜底，且与 per-task 代理语义重复、更弱（一份全局 allowlist 不分任务、**IPv4-only**、gateway/`INPUT` 绕过面、需 `NET_ADMIN` 改宿主 `DOCKER-USER`）。fork 已收敛 Docker-only 且 `ARTEX_SANDBOX` 默认 required，保留它反而留下"两条出口边界语义不一致"的维护债 |
| `hardening/` | **保留但明确标注为可选、不默认启用** | CTF 里 `git clone`/`pip install`/`curl \| python` 是核心动作，默认绊线会天天打断流程；它本身也不宣称是边界（README:29-33）。唯一建议留下的是 priority 72 那条"读 `/app/keys/*`、`/proc/<pid>/environ`、DSN = deny"，这条在 CTF 也仍有意义 |
| `egress/` 噪声治理（RPS/抖动/并发/缓存） | **保留代码、默认 `off` 即可（现状已是）**；`quiet/balanced/aggressive` 三档可考虑砍到只剩 backoff + BotCheckpoint | 限速是"企业资产友好/防被 WAF 打死"的诉求；CTF 靶机自残风险自担，且限速会明显拖慢爆破类题型 |
| `sandbox/kube.go` + `kube_client.go` + `sandbox/never.go` 的 Helm/NetworkPolicy 联动（约 2.7k 行 + `deploy/helm`） | **P3 候选：若 fork 只做 Compose，K8s 后端可整块移出** | 与 Docker 后端平行实现同一契约，双份维护；`docs/PLAN-ctf-focus.md:80` P2 已定 Docker-only，但**没提 K8s 后端**——需要所有者裁决。删除前注意 `types.go`/`validate.go`/`policy.go` 是两后端共享的，不能连带删 |
| `sandbox/mcp.go`/`docker_mcp.go`/`docker_mcp_memory.go`、`sandbox/rea/`、ADB 三文件（`adb_allow/adbfilter/adbproto` ≈ 870 行）+ `cmd/artex-adb*` | **随 `android/` 场景件一起移出根目录（P3 表格已列 android，但漏了 sandbox 内的 ADB/REA 部分）** | 纯移动端题目件；留在根目录会让"执行层"读起来比实际职责大得多 |
| `evidence/` 的企业运营面（`better_proof` 竞争、repair baseline、导出 staging 的事务锁与并发上限） | 可精简实现，不动结论语义 | 服务的是多人协作/交付流程 |
| `guard/` 的 LLM fallback judge + Advisor 通道 | 可考虑默认关闭 | 与 AGENTS.md 红线无关（不是放宽边界，是放宽"自动裁决"），但自动 allow 在 CTF 里增加不可预测性 |

### 6.3 与 `docs/PLAN-ctf-focus.md` 的关系 / 冲突

- **一致**：P1/P2 已完成项不触碰本块；`sandbox/dockerfile_pins_test.go:363-410` 已把 SecLists/词表 pin 与 REA 的 `FRIDA_VERSION` 一致性纳入测试，删词表时**该测试文件是联动点**（PLAN `:71` 已列 `sandbox/extra_binds.go`、`dockerfile_pins_test.go`，正确）。
- **P3 需要补充的条目**：PLAN 的候选表只列了根目录的 `android/`、`ghidra/` 等，**本块的场景件散在 `sandbox/` 内部**（ADB、REA、MCP memory 预算、K8s 后端），移动时会改 `sandbox/` 自身，属"结构移动 + 引用改写"，与 P3 定性一致，但必须在提议里点名，不能被"顶层目录归置"一句带过。
- **红线冲突点（必须提醒所有者，不要顺手改）**：
  1. `ARTEX_LANDLOCK` 默认 `enforce` 是**可降级**模式。CTF 里更保守的选择是改成 `required`——但这是**加强**不是放宽，仍需按 AGENTS.md 先提议（改动默认值属于"安全边界"变更）。
  2. **Turbo 模式自动把资产升为 `approved_by_operator=true`**（`db/turbo.go:265`、`db/task_scope.go:661-663`）。PLAN 的红线写了"不主动提出放宽 scope"，而 Turbo 恰恰是"自动放宽 scope 的唯一通道"。CTF 场景若允许 Turbo，等于把靶机网段发现即授权（只被 never 列表拦）。**建议单独提出来讨论：CTF 默认关 Turbo，或让 Turbo 只允许 public IP 资产。**
  3. `target_gate` 默认关闭（`guard/guard.go:199`）。若 CTF 想要"每题一个人工批准目标"，需要显式打开；关闭时唯一底线是 egress scope——这一点在文档与代码里都是一致的，但容易在读代码时被误认为"gate 是默认防线"。
  4. `ARTEX_WORKER_KVM` 若为移动题打开，等于允许 agent 起 VM（`docs/SANDBOX.md:206` 自己承认 widen），属于放宽边界的开关，**不该出现在"CTF 默认配置"里**。

---

## 7. 疑问与值得深入的点

1. **`enforce` 作为 Landlock 默认是否与 fork 定位匹配？** 代码 `sandbox/landlock_policy.go:13-16` 与 `docs/LANDLOCK.md:171-176` 一致：宿主 <5.13 或 gVisor 拒 `landlock_create_ruleset` 时，命令**照常运行且只有 stderr 一行警告**，`enforce` 的"降级"对用户不可见（面板只在结果里带 `landlock_warning`）。Docker Desktop / WSL2 / RHEL9 都在"需自查 `landlock_abi`"一档（`LANDLOCK.md:131-141`）。要不要把 fork 默认改 `required`（加强方向），请所有者定。
2. **runner token 是部署级单一 bearer + 明文 HTTP。** `sandbox/runner.go:80` 常量时间比较正确，但 (a) 无 rotation 机制痕迹，(b) 一个被攻陷的 MCP 容器/其它入 `runner-net` 的容器即可代任意任务 exec。`client.go:43-50` 的重试策略（dial 失败可重试、5xx 仅读操作重试）说明作者已考虑重复执行风险。值得查：`runner-net` 上到底有哪些容器可达。
3. **`0.0.0.0/0` scope 的语义边界值得专门验证。** `IsNeverAllowedPrefix`/`needsScopeCIDR`/`isLocalInterface` 三层叠加，但 `docs/SANDBOX.md:63-67` 承诺"宿主其它地址（LAN/公网）在 scope 覆盖时仍可达"。CTF 若给宽 scope，"同一内网的其它题目"是否可达需实测；`sandbox/policy_nat64_test.go`、`port_scope_test.go`、`policy_deny_hostinscope_test.go` 这些测试存在但本次未运行（任务禁止构建/测试）。
4. **UDP/ICMP 与 `nmap` shim 的证据缺口。** `docs/SANDBOX.md:560/728` 说 SOCKS5 流量不进记录代理、UDP/ICMP 不被中继；`cmd/artex-nmap` 每端口一次 SOCKS5 CONNECT。结论：DNS/UDP 类探测（以及 `dig @8.8.8.8`）在沙箱里到底是被 internal 网络挡住还是被代理挡住，以及"扫描结果只有 open 才算证据"这条纪律在 `agent/` 侧是否真被 `ingest_scan_output` 强制，值得单独追一遍（涉及 `r-ops`/`traffic` 范围）。
5. **MCP 容器不在 Landlock 域内**（`docs/LANDLOCK.md:203-206/432`，代码 `sandbox/docker_mcp.go:321-328` 有 ro rootfs/cap-drop/no-new-privs 但无 wrap 策略标志），且 `ValidateProfileEnv:153` 允许 MCP profile 设 `WGETRC`。对"管理员自带镜像"这一信任假设，在 CTF 平台若允许用户上传 MCP 配置就会失效——值得查 MCP profile 文件的写入权限面。
6. **evidence 的可信度上限需要写进用户文档。** `exportverify/verify.go:5-15` 的措辞很诚实（内部一致性可被任何能重写归档的人重建；无独立 pin 时结论只能是 `absent`），但 `server/finding_evidence_verify*` 与 UI 是否把这一点如实呈现给用户（而不是显示"校验通过"），需要 r-ui/r-data 交叉确认。
7. **`oob.Store` 纯内存 ⇒ 面板重启后所有在途探针失效**，且无持久化/无跨进程一致性；同时它是**入站监听器**（`server/oob.go:66-76` 起 HTTP+DNS），一旦操作员把它暴露到公网，就是一个未认证（token 即能力）的公开服务——目前只见 `limitUTF8Bytes`/包长上限级别的防护。CTF 里 oob 域名要进 egress scope（代码里**没有**自动放行 OOB 域名的逻辑，`grep -rn oob server/sandbox.go` 为空），这条使用前提在文档里也没找到，值得确认。
8. **`guard/` 里"内置 deny 底线"具体包含哪些规则**，本次未展开（`intercept/MatchBuiltinCall`，`intercept/intercept.go:1648-1656` 起，含 80/90/100 三档优先级）。它属于 `intercept/` 包（不在我范围），但它是 CTF 最容易被触碰的边界（DELETE/PUT 等破坏性动作、持久化工具审批），建议 lead 指派 r-intercept 与本文 §5 的 target gate 行对齐结论。
