# ARTEX Fork 规划：CTF 聚焦与瘦身（未开始执行）

> 记录日期：2026-12-30。来源：所有者口述规划。**所有条目均为"待批准后执行"**，
> 执行前不在任何无关提交里顺手改。原则与红线见文末。

## 北极星

本 fork 的产品目标是 **CTF**。所有非破坏性改动（默认值、文案、结构、测试组织）
向 CTF 场景靠拢；触及授权模型或安全边界（scope 校验、target gate、egress、
认证、密钥、sandbox 强度）的改动**一律先提议、经批准后再动**。

## 已完成（背景）

- `ec2b0360`：GHCR 预构建模式并入 `docker-compose.yml`（四个 `ARTEX_*_IMAGE`
  变量 + `.env.example` 注释块），删除 `docker-compose.ghcr.yml` 与
  `ARTEX_IMAGE_TAG`，文档五语同步。

## 待执行清单（所有者说"开始"后成套实施）

> P4（archivestore）不在下列执行项内：归档功能保留，列为**需要优化的第一步**
> （内容/实现待审），不随 P1–P3 一起动。

### P1 删除 `wordlists/`（内置精选词表）

所有者判断：把词表精简后写进项目目录是坏设计；应在**构建镜像时下载**，
仓库不携带词表文件。

- 删除：`wordlists/`（4 个 .txt + README + fetch-seclists.sh）。
- 改：`Dockerfile` 与 `docker/Dockerfile.worker` 增加构建期下载步骤
  （来源与版本需钉住；建议 SecLists 子集或等价清单，**注明上游许可**，
  不再声称 in-house/AGPL）。
- 联动更新（全部指向 `/opt/wordlists` 或 `./wordlists/`）：
  - `agent/worker.go`（worker 提示词中的路径与 `wordlist_run` 要求）
  - `agent/discovery_gate.go` + `agent/coverage_ledger_test.go` +
    `agent/discovery_gate_extra_test.go` + `agent/discovery_gate_test.go`
  - `skills/api-security/SKILL.md`、`skills/bbot-recon/SKILL.md`
  - `sandbox/extra_binds.go`、`sandbox/dockerfile_pins_test.go`
  - `build.sh`、`scripts/verify.sh`、`scripts/test-build-packaging.sh`
  - `intercept/alwaysallow_denylist_test.go`
  - README/INSTALL + `docs/i18n/*`（若 P2 先做则只剩英文层）
  - CHANGELOG 记入 Unreleased Changed（含迁移说明）
- 决策点（开始时确认）：下载源清单；`network: none` 的构建环境如何降级。

### P2 Docker-only + 放弃多语言

- 支持矩阵收敛：**官方支持仅 Docker**（本地二进制/`install.sh` 一键路径降级为
  尽力而为或移除，范围待确认）；Windows/macOS 经 Docker Desktop。
- 删除 `docs/i18n/` 全部 8 份译文（README.de/id/zh-CN + INSTALL.de/id/ja/ru/zh-CN）。
- 删除前端 `web/src/i18n/` 词典机制及其脚本（`package.json` 的
  `test:i18n`、相关组件调用点）——**默认理解为连前端一起放弃多语言**，待确认。
- 联动：README 顶部语言行、引用 i18n 的 CI/workflow/脚本、文档互链。

### P3 顶层目录归置（特定场景件移出根目录）

所有者判断：特定场景的功能目录平铺在仓库根，结构差。先例：上游自己做过
`12b25109`（28 个根文件入子目录），但 Dockerfile/compose/启动脚本仍留在根。

候选移出（建议布局，执行前可再议）：

| 现路径 | 建议去向 | 理由 |
|---|---|---|
| `jepa/`、`jepa_service/` | `plugins/jepa/` 或删 | 可选世界模型，CTF 用不到 |
| `ghidra/` | `plugins/ghidra/` | 逆向 sidecar 场景件 |
| `android/` | `plugins/android/` | APK 场景件（含 `cmd/artex-android-surface`） |
| `binaryintel/`、`codegraph/` | `plugins/`（待议） | 灰盒/二进制场景件 |
| `extension/` | `integrations/browser-extension/` | 浏览器插件导流 |
| `chatbridge/`、`notify/` | `integrations/`（待议） | IM 运营件，CTF 低频 |
| `deploy/` | 并入 `docker/` 或 `deploy/docker-compose/` | 部署件集中 |
| `screenshots/` | `docs/images/` | 文档资产 |
| 根 `Dockerfile` | 移 `docker/` 或保留（compose context 依赖根路径，动前验证） | 唯一面板构建入口 |

每步都是纯移动 + 引用改写（compose/Dockerfile/workflows/docs/测试路径），
单独提交，禁止与功能改动混提。

### P4 保留，列为「需要优化」的第一步：`archivestore/`

所有者 2026-12-30 决定：**归档功能用得上，不删**；质疑点在于包里提交的
内容/实现是否合理，因此把它列为**需要优化的第一步**，后续单独审视。
本项**不在待执行清单内**，不要在 P1–P3 里连带动手。

- 事实澄清：提交的是 S3 客户端**代码**，非数据；归档数据本就在运行时卷。
  默认 `ARTEX_ARCHIVE_STORAGE=local`（不依赖本包），仅显式配 S3 才启用。
- 待审问题（后续评估用）：哪些 S3 能力在此 fork 实际可用得上、
  包内测试/配置面是否过重、是否只需保留 local 归档路径。
- 若日后决定删：波及 `server/task_archive_remote*.go`（含测试）、
  `cmd/artex-archive-check`、面板 API 分支、`go.mod` 中 aws-sdk 依赖；
  本地 `./data` 归档路径不受影响。**须所有者明确点头才可执行。**

## 红线（对 fork 内所有 agent 生效）

- 不主动提出放宽：scope/target gate、egress/egress-guard、sandbox/landlock、
  intercept 强规则、认证与密钥掩码。"为了 CTF 方便"不构成豁免理由。
- 历史 CHANGELOG 条目不改写；新变更记 Unreleased。
- 一次提交一个逻辑变更，遵循 Conventional Commits。

## 开放问题（执行开始时先要答案）

1. P1 构建期词表源与许可标注方案？
2. P2 前端 i18n 是否同删？"Docker-only"是否意味着删除 install.sh/预编译二进制路径？
3. P3 目标布局名（plugins/ vs scenarios/ vs integrations/）由所有者定。
4. P4 不再确认删除：archivestore 保留，列为需要优化的第一步（内容/实现待审）。
