# 04b 审阅笔记：`extension/` 与 `android/`

> 审阅员：r-ext（只读）。范围：`extension/`（8 文件，约 7.4k 行，其中 5.2k 行测试）与 `android/`（10 文件，约 8.9k 行，其中 4.0k 行测试）。
> 仅做只读检查，未构建、未运行任何东西、未联网。

## 1. 一句话总述

- `extension/`：一个 MV3 Chrome/Edge 浏览器插件（"ARTEX Traffic Capture"），用 `chrome.debugger`（CDP Network 域，失败时回退 `chrome.webRequest`）录制标签页真实 HTTP 流量并批量 POST 给 ARTEX，同时把范围内的 cookie 与认证/CSRF 请求头持续同步到服务端**仅内存**的会话库，供 `AuthMatrix` 做双账号越权测试。
- `android/`：**不是** Kotlin/Gradle 应用，也不是 ADB 客户端，而是**纯 Go 的离线 APK 静态分析库**（读二进制 AndroidManifest、DEX、APK 签名块、split 容器），由 `cmd/artex-android-surface` CLI 输出版本化 JSON（`artex.android_surface.v1`），再由 `agent/` 的 `ingest_android_surface` 工具变成任务事实与 `android_apk` 覆盖前沿；设备侧操作（adb）不在本目录，而在 worker 的 shell + sandbox ADB 代理里。

## 2. 文件 → 作用表

### extension/（约 3.8k 行源码 + 5.2k 行测试）

| 文件/簇 | 作用 | 体量 | CTF 是否核心 |
|---|---|---|---|
| `manifest.json` | MV3 清单：`debugger`/`storage`/`tabs`/`cookies`/`webRequest` + `<all_urls>` host 权限，`incognito: spanning`，service worker `background.js` | 11 行 | 否（导流工具） |
| `background.js` | 核心逻辑：双 cookie jar（normal `storeId 0` / incognito `storeId 1`）录制、范围过滤、脱敏、批量 ingest、会话同步与撤销、webRequest 回退与升级、状态持久化 | 3310 行 | 否 |
| `popup.html` / `popup.js` | 配置与启停 UI：服务器 URL、JWT token、账号 label、allowedHosts、syncSession、redactHeaders | 80 + 273 行 | 否 |
| `test/*.test.mjs` | 用 vm 模拟 chrome API 的单元测试：`scope`(425)、`extra_info`(121)、`redirect`(171)、`sessions`(4448) | 5165 行 | 否 |

### android/（约 3.9k 行源码 + 4.0k 行测试）

| 文件/簇 | 作用 | 体量 | CTF 是否核心 |
|---|---|---|---|
| `surface.go` | 入口 `ParseAPK`：解 zip、读 `AndroidManifest.xml`、汇总 `Surface`（APK/App/权限/组件/NSConfig/URLs/Hosts/Secrets/NativeLibs/Assets/CodeAnchors/Truncated 等）、split 归档分支 | 841 行 | **是**（APK 题直接可用） |
| `axml.go` | 二进制 AndroidManifest（AXML）解析器（含字符串池/资源映射） | 441 行 | 是 |
| `staticfacts.go` | 补充 manifest 事实：自定义权限及 protectionLevel、<meta-data> 白名单与凭据类值脱敏+哈希、FileProvider 路径、备份规则、框架识别（Flutter/RN/Cordova…）、工作预算/上限 | 789 行 | 是 |
| `dex.go` | 轻量 DEX 遍历（无反编译）：定位 WebView/加密/日志/存储相关平台 API 的调用点与方法、字符串常量计数（`CodeAnchors`），有严格上限 | 1004 行 | 是 |
| `signing.go` | APK 签名信息：检测 v1/v2/v3/v3.1 方案存在性、签名者证书指纹、debug 证书识别；**只报告存在性，不验证签名** | 441 行 | 是（中低） |
| `split.go` | split APK 归档（`.apks`/`.xapk`/`.apkm`）成员枚举与合并、成员上限与被跳过计数 | 396 行 | 部分 |
| `*_test.go`（dex/staticfacts/surface/signing） | 单元测试（含恶意/超大样例与截断断言） | 1248+1388+696+209 行 | — |

## 3. 关键入口与核心逻辑

### extension/

- 权限与形态：`extension/manifest.json:1-10`（MV3、`incognito: spanning`、无 content script，只有 service worker）。
- 配置来源：`extension/background.js:1318` `getConfig()`，读 `chrome.storage.local` 的 serverUrl/token/allowedHosts/redactHeaders/syncSession/label*。
- 服务器 URL 校验：`extension/background.js:311` `validateServerUrl` —— 必须 https，只有 loopback（localhost/127.0.0.0/8/::1）允许 http；拒绝内嵌用户名密码；同时做 `canonicalServerUrl`（:286）。
- 范围匹配：`extension/background.js:329` `parseAllowedHosts`（精确主机或 `*.domain.tld`，非法通配丢弃）+ `:352` `hostnameMatchesScope` + `:366` `sameOriginAsServer`。
- 启动录制的入口：`extension/background.js:1946` `start()` —— 取活动标签页、拒绝捕获 ARTEX 面板自身标签、确定 jar/storeId、label 校验（`^[A-Za-z0-9_-]{1,24}$`，保留 `anon/signed_out/signed-out`）、确认目标 jar 与转储队列；:2012 起阻止两个 jar 同 tab/同 label。
- 抓包主路径：`extension/background.js:2845` `handleDebuggerEvent`（CDP Network 事件）→ `:2592` `queueExchange`（取 `Network.getResponseBody`、等待 ExtraInfo 拿到请求/响应完整头、范围/自身 token 过滤 → 决定是否脱敏 → 入队）→ `:2750` `flushOnce`（每批 10 条 POST `/api/traffic/ingest`，失败回队上限 200）。
- 回退路径：`extension/background.js:3024` `addWebRequestListener` / `:2955` `handleDebuggerDetach`，chrome.debugger 被拒时切 `webRequest`（无响应体，仅 URL/方法/头/状态），导航完成后 `:2340` `tryUpgradeDebugger` 升回 debugger。
- 会话同步：`extension/background.js:1714` `syncSessionNow`（`POST /api/traffic/sessions`）、`:1834` `revokeSession`（`DELETE /api/traffic/sessions/<label>`）、`:1401` `readScopedCookies`（按范围+分区策略挑 cookie）、`:1511` `observeRequestTokens`（识别认证/CSRF 头，限 200 条/罐）。
- 凭据剥离/脱敏：`:33` `SENSITIVE_HEADERS`、`:482` `redactSensitiveHeaders`；`:451` `headersCarryToken`/`:379` `normalizeTokenList` 用于排除插件自身 ARTEX JWT。
- 状态持久化：`:785` `saveState`、`:949` `restoreStateOnce` —— 只把非敏感录制归属信息写 `chrome.storage.session`，token/cookie 值只留内存。
- popup 交互：`extension/popup.js:160` 保存配置、`:189` start、`:215` stop、`:222` flush、`:227` retryDebugger；状态轮询 1.5s。

### android/

- 库入口：`android/surface.go:203` `ParseAPK(apkPath)` → `:209` `parseAPKFile`（zip 读取、manifest 存在性判断、split 归档分支 :234、哈希/上限）。
- 结构：`android/surface.go:160` `Surface` 是完整 JSON 文件契约；敏感相关模式在 `:184` 起（URL 正则、secret 正则：Google/AWS/私钥/JWT/Slack/GitHub/Stripe）。
- CLI 包装：`cmd/artex-android-surface/main.go:30` 调 `android.ParseAPK`，`-o` 写文件或 stdout；注释声明不执行包代码、不联网。
- 驱动方：`agent/android_ingest_tool.go` 导入 `github.com/Autumn-27/artex/android`，工具名 `ingest_android_surface`（:544 起描述），`androidSurfaceCells`（:133）把 Surface 转成前沿单元与资产；仅 `android_apk` profile 生效（:321）。
- 其他复用：`binaryintel/strings.go:578` 用 `android.IsThirdPartySDKHost` 给 hosts 打第三方标记。

## 4. 数据流与配合

### 浏览器插件

1. **抓流量**：插件只在 service worker 里跑；按标签页 attach `chrome.debugger`，监听 CDP `Network.*`；没有 content script。`FLUSH_AT=10` 成批发 `POST /api/traffic/ingest`，体量上限 256 KiB（`background.js:20`），跳过 image/font/audio/video/octet-stream 与 base64 体，超限截断。
2. **回传与鉴权**：`Authorization: Bearer <token>`（`background.js:2802`），token 即面板 `localStorage.artex_token`（用户在 popup 手填，存 `chrome.storage.local`）。服务端路由 `server/server.go:1453-1457` 均要求 `perm.Authenticated`。
3. **与 traffic/ 的关系**：插件只是 HTTP 客户端，不共享代码；服务端 `server/traffic_ingest.go:29` 调 `traffic.RecordExternal` 写入全局 traffic 存储（SQLite）；会话同步落 `traffic.SessionVault`（`traffic/session_vault.go`，纯内存），`AuthMatrix` 用 label 取用（`docs/browser-sessions.md`）。服务端对 ingest 还二次校验：拒绝 http(s) 以外 URL、拒绝面板自身 origin、拒绝携带调用者自身 JWT 的交换、每批 ≤50、单 body ≤256 KiB（`server/traffic_ingest.go:75-91,46-49,60-61`）；upsert session 也拒绝覆盖面板主机的 site/host（`server/traffic_sessions.go:56-87`）。
4. **生命周期**：正常流动 → 继续浏览；点 Stop → 先 flush 队列，再 `DELETE /api/traffic/sessions/<label>` 撤销并清内存 token（`background.js:2246` `stopJar` 及 `:1834` 起）；label 服务端统一小写（`traffic/session_vault.go:360-361`）。

### Android

1. **静态半程**：worker（镜像内已有 `artex-android-surface`）先算 SHA-256，运行 `artex-android-surface -o android_surface.json ./app.apk`（见 `docs/android.md:84-90`、`skills/android-surface/SKILL.md`），再用工具 `ingest_android_surface` 读取该 JSON。工具先校验 APK 哈希/应用范围，注册 app 资产，把范围内 host 变 ip/subdomain、内嵌 URL 变 endpoint（剥 userinfo/query/fragment），第三方/越界 host 记 `third_party_intel`，并生成 `db/android_frontier.go` 的前沿单元（`android_apk` profile，`db/coverage_frontier.go:56`）；后续用 `record_coverage`/`record_fact` 收口。
2. **设备半程（不在 android/ 目录内）**：由 `skills/android-device/SKILL.md` 指导 worker 用 shell + adb 执行（启动导出组件、深链、provider、logcat、存储、抓包），并受 sandbox 约束：`sandbox/adb_allow.go`、`sandbox/adbproto.go` 固定唯一 serial（`ARTEX_ADB_SERIAL`）与精确 `ARTEX_ADB_ENDPOINTS`（仅 SOCKS5、先精确匹配），拒绝 `reboot`/`tcpip`/跨设备命令等。
3. **运行形态**：不需要 Kotlin/Gradle/ADB 依赖；库与 CLI 纯 Go、确定性、无网络；仅读取调用方给的 APK 文件。真机/模拟器由任务侧的“给定设备”通过 adb 接入。

## 5. 安全边界要点

- **插件极度高权**：`debugger` + `cookies` + `<all_urls>` + `incognito spanning` 能读任意站点的完整请求/响应、cookie 与鉴权头；`incognito` 还需用户手动“Allow in Incognito”。扩展是 unpacked 安装（README:249、docs/browser-sessions.md:15-21），无商店签名/发布链路。
- **插件 token 存储**：ARTEX JWT 以明文存在 `chrome.storage.local`（popup 输入框 `type=password` 只是前端遮罩，`extension/popup.html:39-40`）；能访问该浏览器 profile 的人可读出。同步来的 cookie/token 值确实只留内存、不写入 local/session storage（`background.js:12-15` 声明与 `:785/:949` 实现）。
- **回传通道**：Bearer 鉴权 + 强制 HTTPS（仅 loopback 允许 http）；拒绝内嵌凭据；插件自身 JWT 的请求/cookie/头被排除，避免把管理员凭据回灌进流量库（`background.js:451`、`server/traffic_ingest.go:87`）。
- **范围控制**：默认只同步活动标签页主机；显式 allowedHosts 只接受精确主机或 `*.domain.tld`；面板 origin 始终排除；分区 cookie 冲突时 fail-closed 丢弃（`background.js:1459-1460`）。但 scope 只是插件侧“过滤”，可被用户在 popup 里改成任意 host —— 不是服务端授权边界。
- **脱敏分离**：`redactHeaders` **默认关闭**（`popup.html:51`、`background.js:1332`）；即便打开也只剥 `Authorization`/`Proxy-Authorization`/`Cookie`/`Set-Cookie`，自定义 `X-CSRF-Token`/`X-Api-Key` 与请求/响应体不会脱敏，且会持久化进 SQLite（`docs/browser-sessions.md:105-114`）。这是设计取舍，但默认值把“是否落库明文凭据”交给操作员。
- **APK 侧**：
  - 静态提取器不执行包代码、不联网；所有上限（`surface.go:24-34`、`dex.go:13-34`、`staticfacts.go:16-37`、`split.go:12-18`）用于对抗恶意/超大 APK，截断会如实标记（`truncated`/`*_truncated`）。
  - 凭据类 meta-data 值做脱敏预览 + SHA-256 指纹（`staticfacts.go:510-521`）；endpoint 剥 userinfo/query/fragment；README 提醒 <8 字符与纯数字值不按凭据处理。
  - **签名只报告存在性，不验证签名**（`android/signing.go`、`docs/android.md:40`），不能当“签名可信”证据。
  - 设备侧安全边界靠 sandbox ADB 白名单与 skill 规则（不绕过 TLS pinning/root/emulator 检测，只记录），代码不在 `android/`。

## 6. CTF 视角

- **android/ 对 CTF 直接有用**，但仅限“APK/移动类题目”或含 APK 附件的题目：它能在离线环境把 manifest/组件/NSConfig/内嵌 host 与密钥/原生库/DEX 调用点整理成结构化事实，并接入 `android_apk` 覆盖前沿驱动 agent 测试。工程上它是本仓库少见的**确定性、可离线复现、测试充分（4k 行测试）**组件。P3 把它移到 `plugins/android/` 在概念上合理；但移动会牵动 import 路径（`agent/android_ingest_tool.go`、`binaryintel/strings.go`、测试）、`cmd/artex-android-surface`、`skills/android-surface` 与 `android-device`、`docs/android.md`、`Dockerfile.worker`、`db/android_frontier.go`/`coverage_frontier.go` 的 `android_apk` profile —— 不是“纯移动”。若 CTF 赛题不含 APK 类，这套组件是可选插件级能力（保留但可降优先级）。
- **extension/ 对 Web CTF 作用有限、偏运营型**：它解决的是“人工在真实浏览器里登录有 SSO/MFA/CAPTCHA 的目标后，把已认证流量和双账号会话交给 AuthMatrix”的问题。CTF 里认证通常简单（注册+登录+自有 cookie），agent 可直接 curl/HTTP 复放；而该插件需要人工开浏览器、配 token、点 Start，自动化成本高。按“CTF 聚焦”标准更像 `integrations/` 里的可选导流件，P3 移到 `integrations/browser-extension/` 合理；注意 README、`docs/browser-sessions.md`、CI（`.github/workflows/ci.yml:602` 的 `node --test "extension/test/*.test.mjs"`）都引用该路径，移动需同步改。
- 与 `docs/PLAN-ctf-focus.md` 的一致性：P3 表格两行与本审阅结论方向一致（`android/`→`plugins/android/`、`extension/`→`integrations/browser-extension/`）。execute 时建议两目录分开提交，并明确 `extension/` 是否保留 5.2k 行测试及其对 CI 的依赖。

## 7. 疑问与值得深入的点

1. `extension/test/sessions.test.mjs` 单文件 4448 行、总计 5.2k 行测试对应约 3.6k 行源码，且 CI 需 node 22。CTF 聚焦下是否保留全套测试/CI 步骤，需要所有者定调（删除或降级为可选）。
2. `redactHeaders` 默认 `false`：是否存在误把含明文 Cookie/Authorization 的浏览器流量写进 SQLite 的实际事故面？若 CTF 保留插件，是否考虑默认开启或在服务端对 ingest 的敏感头默认脱敏？（属边界改动，须先提议经批准。）
3. Android 设备半程完全依赖 `sandbox/adb_*` 与 skill 文字约束，而不是 `android/` 代码；若 P3 把 `android/` 移走后，`skills/android-device`、`cmd/artex-android-surface`、`db/android_frontier.go` 是否跟着进 `plugins/`？需要统一布局定义。
4. 签名“只存在性不验证”是否会被 agent 误读为可信证据？是否需要在 `docs/android.md` 或 `Surface` 字段注释（已有）之外再做提示？
5. `extension` 里的 label 允许大写（`LABEL_RE` 允许 A-Z），服务端会小写化（`traffic/session_vault.go:360`）；插件侧 `normalizedLabel` 大小写不敏感比较，但用户在 `AuthMatrix` 里必须用服务端返回的小写 label。这是否会让操作员误解？建议文档澄清。
6. `android/dex.go` 的 `code_anchors` 只到调用点、不做数据流；真实 CTF 中是否会因反射/native/Flutter 漏检而给出“无问题”错觉？文档已声明（`docs/android.md:44`），但评估工具实际召回率需要样例验证。
7. 插件在 `webRequest` 回退模式下无法拿响应体、且依赖 `chrome.storage.session` 在 MV3 挂起后恢复录制归属；跨 worker 挂起/多标签切换的边界在 4448 行测试里有覆盖，但本次只读未审逐条断言，若保留插件建议做一次动态冒烟确认。
8. `binaryintel/strings.go` 复用 `android.IsThirdPartySDKHost`，是 `android/` 包对外的一处隐式依赖；P3 移动该包时需一并评估 `binaryintel/` 的归属（PLAN 里已列“待议”）。
