# 06b 情报层审阅：codegraph / sourceintel / binaryintel（r-intel）

任务：tree-7f75e525c837c0c1 / task-12（拆自 task-6）。只读审阅，结论以代码为准。

## 1. 一句话总述

三个纯 Go、离线、确定性的静态"情报"库：`sourceintel` 从 Web 源码/OpenAPI 提取路由、鉴权提示与危险 sink 的表面文档（`artex.source_surface.v1`）；`codegraph` 在其上建函数级索引，提供符号查询、调用图、污点切片与"缺守卫路由"矩阵；`binaryintel` 不反汇编地读取 ELF/PE/Mach-O 元数据（加固项、导入分类、地址与密钥预览，`artex.binary_surface.v1`）。三者都不执行目标代码、不联网、不调用外部工具（无 ghidra/objdump/exec），只被 `agent/` 的 worker 工具包装成 `code_*` / `ingest_*_surface` 供 LLM 调用。注意 `sourceintel` 还承担全项目的共享角色：密钥脱敏（`RedactSecrets`）、代码遮罩（`Mask`）、语言识别/目录跳过（`LanguageOf`/`SkipDir`），被 `notify/`、`openapi/`、`evidence/`、`server/` 等引用。

## 2. 目录/功能簇 → 作用表

| 目录 | 作用/输入输出 | 体量 | CTF 是否核心 |
|---|---|---|---|
| `sourceintel/`（根：`extract.go` `types.go` `leads.go` `dataflow.go` `calls.go` `languages.go` `mask.go` `sourcemap.go` `first_party.go`） | 输入源码目录/`os.Root`，输出 `*Surface`（routes/auth_hint/params/sinks/entrypoints/stats）；`Leads()` 把 route×sink 组合成待测线索；`Mask` 保留偏移地抹去注释/字符串；`RedactSecrets`/`BoundSnippet` 全项目通用脱敏与截断 | 29 文件约 16k 行 | 高：Web 源码审计题的核心静态提取；脱敏工具更是全局基础设施（不能整体移走） |
| `sourceintel/lang_{c,rust,ruby,csharp}.go` + 主表 `extract.go` | 逐语言路由/sink/entrypoint 规则：Go/Python/JS/TS/Java/PHP 在 `extract.go`，C/C++/Rust/C#/Ruby 在独立文件（`moreLanguages`，`languages.go:47`）；共 11 种语言 | 随上 | 中：CTF Web 常见 Python/PHP/JS/Go/Java，C 系主要辅 Pwn 源码 |
| `codegraph/` 根（`codegraph.go` `load.go` `index.go` `read.go` `resolve.go` `names.go` `lex.go` `brace.go` `indent.go` `imports.go` `declare.go` `decl.go` `golang.go`） | `Load`→`Build` 生成不可变 `*Index`（文件、符号、调用、导入）；Go 用 `go/parser`，其余按 token 分析；纯内存结构，无持久化 | 约 40 文件，最大簇 | 高（源码审计的定位/调用链）；但索引仅驻内存、有上限 |
| `codegraph/query.go` + `taint*.go` | 查询 API：`FindSymbols`/`Graph`（callers/callees，exact/name/ambiguous 三档确定性）；污点切片 `Slice`（source→sink 路径、checks、sanitizers、unmatched） | 随上 | 高：直接对应 Web 审计找源到汇 |
| `codegraph/matrix*.go` | `Matrix`：按路由分组比较守卫（鉴权/CSRF/tenant…），输出 `Invariant`/`MatrixOutlier`（3/4 邻居有守卫而它没有即离群） | 随上 | 中高：越权/缺失鉴权题有用 |
| `codegraph/diff.go` `diff_walk.go` `diff_map.go` `diff_read.go` `diff_guard.go` + `codegraph/gitobj/` | `DiffSurface`/`PatchSurface` 分析一次 git 变更/补丁触及的路由、守卫变化、危险调用；`gitobj/` 是纯 Go 读 `.git` 对象/树/补丁/历史的实现（不调 `git` 二进制，测试里才用 `os/exec`） | 约 15 文件 + gitobj 约 15 文件 | 中：黑盒→白盒的"变更面"分析；CTF 单题里 git 历史较小众 |
| `binaryintel/` 根（`surface.go` `elf.go` `pe.go` `macho.go` `sections.go` `imports.go` `strings.go` `toolchain.go`） | `Analyze(io.ReaderAt, size)` 解析三种格式：加固检查表（PIE/NX/RELRO/canary/cet/ASLR/DEP/entitlements 等）、导入按类聚合（`importTable` 闭集：命令执行、无界拷贝、格式化字符串、弱加密、反序列化…）、节熵/加壳启发、工具链/Go 模块/Rust crate/包管理器线索、端点与密钥预览（只留首尾字符与 sha256，不留明文）、值得读的字符串 | 16 文件约 8.2k 行 | 高（Pwn/RE 的 ELF/PE 快速画像）：但只需元数据，不做反汇编，是 `ghidra/` 的轻量前置 |
| `binaryintel/surface.go`（top） | 明确"hostile input 在 server 进程内读"，不用 `debug/elf` 的复制语义，所有表/名/列表都有上限（`maxHeaders` 等） | 随上 | — |

## 3. 关键入口与核心类型/函数

**sourceintel**
- 入口：`sourceintel.ExtractDir(root string, opts)` / `ExtractRoot(*os.Root, opts)`（`sourceintel/extract.go:162,193`）；`ExtractOptions`（`types.go:58`）；`Surface`（`types.go:90`），schema 常量 `artex.source_surface.v1`；`Surface.Leads()`（`leads.go:69`）→ `Lead`；`Surface.SurfaceHash()`（`types.go:1205`）幂等键；`ParseSurfaceJSON`（`types.go:1254`）。
- 共享工具：`RedactSecrets`（`types.go:326`）、`BoundSnippet`（`types.go:614`）、`Mask(lang,src,text)`（`mask.go:28`）、`LanguageOf/LanguageOfFile/SkipDir`（`languages.go:67-87`）、`FirstPartySource`（`first_party.go:67`）、`IsSourceMap`（`sourcemap.go:24`）。
- 常量：sink 类别 10 种（`types.go:34-45`）；默认上限 2000 文件 / 512KiB / 500 路由 / 200 sink（`types.go:48-55`）。

**codegraph**
- 入口：`Load(ctx, *os.Root, Limits)`（`load.go:163`）→ `*Source`；`Fingerprint(ctx, root, lim)`（`load.go:143`）；`Build(ctx, src, lim)`（`index.go:20`）→ `*Index`；`DiffSurface(ctx, *gitobj.Repo, DiffQuery, lim)`（`diff.go:227`）、`PatchSurface(ctx, *Source, patch, q, lim)`（`diff.go:263`）。
- 核心类型：`Limits`（4000 文件/512KiB/32MiB/60000 符号/400000 调用，`codegraph.go:23`）；`Index`（`Files`/`Symbols`/`Calls`/`Truncated`，只读并发安全，`codegraph.go:183`）；`Symbol`（`codegraph.go:70`）；`Call`（三档确定性 `Exact/ByName/Ambiguous`，`codegraph.go:124-146`）；`FileInfo` 内嵌 `sourceintel.FileScan` 与 `Masked`（`codegraph.go:163-170`）。
- 查询：`Index.FindSymbols(SymbolQuery)`（`query.go:52`）、`Index.Graph(GraphQuery)`（`query.go:262`）、`Index.Slice(context, SliceQuery)`（`taint.go:36`）、`Index.Matrix(ctx, MatrixQuery)`（`matrix.go:40`）。

**binaryintel**
- 入口：`Analyze(r io.ReaderAt, size int64, opts Options)`（`surface.go:222`）→ `*Surface`，schema `artex.binary_surface.v1`，`ErrUnknownFormat`（`surface.go:50`）；`Options{Deadline}`（`surface.go:53`）。
- 核心类型：`Surface{Size,SHA256,Format,Images,Endpoints,Secrets,Strings,Truncated,Warnings}`（`surface.go:60`）；`Image`（arch/bits/hardening/imports/exports/build/toolchain/sections，`surface.go:76`）；`Check`/`ImportGroup`/`Endpoint`/`Secret`/`Note`（`surface.go:138-186`）。
- 各格式：`openELF`（`elf.go:46`）、`openPE`（`pe.go:58`）、`openMachO`（`macho.go:146`，含 universal 多架构 `openUniversal` `macho.go:90`）；导入分类表 `importTable`（`imports.go:10`）；字符串/端点/密钥扫描 `strings.go`（`newScanner` `strings.go:174`，`addSecret` `strings.go:1515`）。

## 4. 与 agent/、server/、db/ 的交互

**被 agent/ 包装成 worker 工具（均在 `ToolSet.WorkerTools`，参见 `agent/deferred_builtin_test.go:221`）**
- `code_symbols` / `code_callgraph` / `code_taint_slice`：`agent/code_tools.go:50,78,127`，调 `t.codeIndex`→`codegraph.Fingerprint/Load/Build`。
- `code_auth_matrix`：`agent/code_tools_matrix.go:28`，调 `ix.Matrix`，结果经 `sourceExposures.noteLeads` / `record_fact` 落线索或事实。
- `git_diff_surface`：`agent/code_tools_diff.go`，调 `codegraph.DiffSurface/PatchSurface`，`target_host` 时把路由/sink 交给 `ingest_source_surface` 逻辑。
- `ingest_source_surface`（`agent/source_ingest_tool.go:513`）：输入 `surface_json` / `path` / `source_dir`（或 `source_dir` 走 `sourceintel.ExtractRoot`，`agent/source_ingest_tool.go:498`），要求 `target_host` 在声明 scope 内；写 `source_surface` fact + 种 coverage_frontier 单元格 + 线索走内存 `sourceExposures`。
- `ingest_openapi_surface`：`agent/openapi_ingest_tool.go` + `openapi/openapi.go`，读 OpenAPI/Swagger 生成 `*sourceintel.Surface`（文档见 `docs/openapi-surface.md`），同样喂给 source surface 管线。
- `ingest_binary_surface`（`agent/binary_ingest_tool.go:70,193`）：`binaryintel.Analyze`，写 fact、把 scope 内端点/host 注册为资产、按需开 frontier 单元格（`docs/binary-surface.md`）。
- 附带：`agent/source_exposure.go` 用 `sourceintel.FirstPartySource/ExtractRoot/Leads` 统计"读了/没读多少源码行"，并在 `agent/filetools.go:177` 挂钩读文件工具，把 `source_exposure` 注入图概览；`agent/source_leads.go` 把 Leads 映射成 planner 的 `source_confirm_missing_authorization` 等提案。

**跨模块引用（重要）**
- `sourceintel.RedactSecrets`：`notify/redact.go`、`server/clean_room_replay.go`、`evidence/poc_bundle.go`、`openapi/openapi.go`、`agent/probe_jwt.go`、`agent/probe_graphql_read.go`、`agent/code_tools.go:295`（JSON 字符串脱敏）。即 `sourceintel` 是脱敏基座，不是可随意移走的场景件。
- `sourceintel.Mask`/`LanguageOf`/`SkipDir`：`codegraph` 依赖之（`codegraph.go:19`、`load.go:17`、`read.go`、`declare.go`、`taint.go`）。
- `binaryintel` 仅依赖 `sourceintel`（`strings.go` 复用脱敏）；`codegraph` 依赖 `sourceintel` 与 `codegraph/gitobj`；三者均不被 `db/` 或 `server/` 直接 import（server 只用 `sourceintel.RedactSecrets`）。

**数据存放**
- `codegraph.Index`：纯内存，由 `agent/code_tools.go:429` 的 `codeIndexes` 缓存（每任务按 `dir+Fingerprint` 键，最多 4 份/约 256MiB/闲置 15 分钟）。
- `sourceintel.Surface`：本身不落库；经 `ingest_source_surface` 变成 exploration 图的 `source_surface` fact 与 coverage frontier 单元格；线索只在内存 `sourceExposures`（有上限）。
- `binaryintel.Surface`：经 `ingest_binary_surface` 变成 fact / `third_party_intel` fact / 资产（endpoint/host）/ frontier 单元格。

## 5. 安全边界要点

- **不执行、不联网、不调外部工具**：三个包均无 `os/exec`/`net/http`（`codegraph` 测试中的 `os/exec` 只用于建 git 测试仓库，`gitobj` 自身手读 `.git` 对象；`binaryintel` 只 import `net/netip`/`net/url` 做字符串解析；`sourceintel` 无网络）。不依赖 ghidra/objdump/binutils，也"不解包/不反汇编"。这不改变它属于"服务端读宿主文件"的信任面：文件内容由 Go 解析器/自定义读取器在 **server 进程内** 处理，所以有大量防 DoS 上限（见下）。
- **文件系统访问限制**：走 `os.Root` 沙箱（`os.OpenRoot`），拒绝逃逸。
  - `sourceintel/extract.go:81` `resolveSymlinkInRoot`：逐段 `Lstat`，拒绝 `..`、绝对链接、越界链接，跳数上限 40；`FirstPartySource` 只认第一方路径。
  - `codegraph/load.go:64` `walk`：不跟随符号链接（symlink 计入 `Skipped`），`open_unix.go` 用 `O_NOFOLLOW|O_NONBLOCK|O_NOCTTY` 打开；文件被替换会 `os.SameFile` 检出；`MaxFiles/MaxFileBytes/MaxTreeBytes` 有硬上限。
  - agent 层：`agent/code_tools.go:308` `codePlace` 只允许工作目录或 `../shared`（`sharedDirCall`），拒绝绝对路径和 `..` 逃逸；`inCodeDir` 逐段 Lstat 拒符号链接再 `OpenRoot`。`agent/binary_ingest_tool.go:168` 用 `openScanOutputInBase`（`agent/scan_ingest_tool.go:117`：拒符号链接/硬链接/非普通文件/超过 256MiB）；`agent/source_ingest_tool.go:442` 在 `RunAsFileToolIdentity` 下以文件工具身份打开工作目录。
- **scope 校验在打开文件之前**：`ingest_source_surface`/`ingest_binary_surface`/`ingest_openapi_surface`/`git_diff_surface`/`code_auth_matrix` 的 `target_host`（或 `android_package`）必须在任务 declared scope 内，否则 fail-closed 报错，工具**从不扩大 scope**（`binary_ingest_tool.go:138-166`）。`binaryintel` 只把 scope 内 host 的 URL 变成资产；scope 外 host 归入 `third_party_intel` fact（最多 50 条名）。
- **敏感数据**：`binaryintel` 只输出密钥首尾字符 + SHA-256，从不出明文（`surface.go:173` `Secret`）；所有字符串/注释经 `sourceintel.RedactSecrets`（`binaryintel/strings.go:18`）；`sourceintel` 自身在生成 sink 片段时先脱敏（`types.go:621` `sanitizeSinkSnippet`）；agent 输出再经 `redactJSONStrings` 与 `BoundSnippet`。
- **资源/DoS 边界**：`binaryintel` 对恶意二进制把表/名/列表/纹理全部封顶（`surface.go:34-47` 常量），并显式避开 `debug/elf` 的无限分配（包注释 `surface.go:6-10`）；`sourceintel Mask` 有线性时间测试（`mask_test.go:176`）；`codegraph` 有 90s/60s 超时、答案 28KB 截断、索引缓存上限（`code_tools.go:29-37`）。
- **无 egress**：三者都不发网络请求；产出只写本进程内存或经 agent backend 写 DB。

## 6. CTF 视角

- **Web 源码审计题（白盒/灰盒）**：`sourceintel` + `codegraph` 是直接生产力。`ingest_source_surface`（或 `source_dir`）自动抽路由/鉴权提示/sink，`code_symbols`/`code_callgraph`/`code_taint_slice` 定位"输入→危险调用"的路径，`code_auth_matrix` 给缺失鉴权的离群路由。`docs/PLAN-ctf-focus.md` P3 把 `codegraph/` 列为 plugins/ 待议——**不能简单整体移走**：它是 `sourceintel` 的直属消费者，且 `sourceintel` 因脱敏被全项目依赖；若为 CTF 瘦身，更合理的是把 `codegraph`/`binaryintel` 做成可选 plugin（在 `agent/` 工具注册处做条件启用），而非把 `sourceintel` 连根搬走。`codegraph/gitobj` 与 `diff_*`（变更面分析）在 CTF 单题中价值最低，是最可裁剪的子集。
- **Pwn/RE 二进制题**：`binaryintel` 提供开箱的 ELF/PE 加固画像（NX/PIE/RELRO/canary/ASLR/DEP 等）、导入函数分类（无界拷贝/格式化字符串/弱加密/反序列化…）、节熵/加壳启发、Go/Rust/工具链线索、内嵌端点与密钥预览——对应 `skills/binary-security-review/SKILL.md` 的首步。它**不反汇编**，真正的逆向仍靠 `ghidra/`（P3 计划移入 `plugins/ghidra/`）或 REA；所以 `binaryintel` 是 ghidra 的轻量前置，对 CTF 的 Pwn 题直接有用（快速判保护、找危险导入、找硬编码串），P3 若把两者一起放 plugins/ 需保证 `ingest_binary_surface` 在 CTF 配置下仍启用或有替代。
- **可精简/移出候选**（与 P3 一致）：`codegraph/gitobj` + `codegraph/diff*.go`（git 历史/补丁面）——CTF 很少给 git repo 比历史；`binaryintel` 的 Mach-O/PE 深度字段（CTF 多为 Linux ELF，但 PE 在 Windows Pwn/RE 题仍有用，谨慎裁）；`sourceintel` 的 C/C++/C#/Ruby 语言表（若 CTF 聚焦 Web 六语言 + 少量）。
- **不可移出/需谨慎**：`sourceintel` 的 `RedactSecrets`/`Mask`/`BoundSnippet`/`LanguageOf`/`SkipDir` 是 `notify`、`server`、`openapi`、`evidence`、`agent` 的公共依赖，物理移动会牵动全局 import 路径（可考虑先拆成内部小包，但不属于"纯移动"范围）。
- 与 `PLAN-ctf-focus.md`：P3 表把 `binaryintel/`、`codegraph/` 列为 `plugins/`（待议），`ghidra/` 去 `plugins/ghidra/`——本审阅确认这二者确实是"灰盒二进制/源码场景件"，但 `codegraph` 强耦合 `sourceintel`，移动时必须连同 `sourceintel` 的定位一并决策（见第 7 节疑问）。

## 7. 疑问与值得深入的点

1. `codegraph` 与 `sourceintel` 的依赖方向是 `codegraph → sourceintel`；P3 若把 `codegraph/` 移入 `plugins/` 而 `sourceintel/` 留根目录，会形成"plugin 依赖核心"的反向布局——是否接受？还是把 `codegraph` 保留为根（它不是"场景件"而是通用源码分析库）？
2. `sourceintel` 目前既是"Web 源码面提取器"又是"全局脱敏/遮罩工具库"；是否应把 `RedactSecrets`/`Mask`/`BoundSnippet` 拆到一个更小的 shared 包，使场景件移动时不受牵连？（需所有者批准，属结构调整，非纯移动）
3. `binaryintel` 的 Mach-O/PE（Windows）在 CTF 中的实际使用比例？若未来只保 ELF 可显著缩减（`pe.go`/`macho.go` 约 1/3 体量），但当前 Windows Pwn/RE 题仍可能需要，待所有者确认。
4. `codegraph` 的索引仅存内存（每任务 4 份/256MiB），大批 CTF 源码题（超大仓库/单文件超大）会触发截断；是否需要调上限或落盘缓存？当前 `docs/code-graph.md` 已说明截断行为，属既定设计。
5. `code_auth_matrix` 的启发式（3/4 邻居有守卫而它没有）在 CTF 小型应用里路由少、邻居不足时可能漏报；是否需为 CTF 场景调阈值？属行为改动，应先在笔记/规划提出。
6. `sourceintel` 的 Python `skills/greybox-source/scripts/extract_source_surface.py` 只支持 6 语言，而 Go 包支持 11 语言；CTF 若依赖 skill 脚本会有语言覆盖差，是否统一到 Go 包？
7. `binaryintel` 文档说"不反汇编，代码用 Ghidra/REA"，但 `ghidra/` 在 P3 计划移入 `plugins/ghidra/`；CTF 默认配置下 `ingest_binary_surface` 与 ghidra 的启用关系需要明确，避免 P3 后二进制题能力缺口。
8. `server/clean_room_replay.go`、`notify/redact.go`、`evidence/poc_bundle.go` 对 `sourceintel` 的引用都是脱敏单函数，移动 `sourceintel` 的连带面比"仅三个情报目录"更大；建议 P3 先做依赖图核对再定移动方案。
