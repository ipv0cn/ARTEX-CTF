# ARTEX 0.4.8 还原工程 v2（0.4.3 权威源码 + 0.4.8 增量）

## 来源
- 基线：`/home/xiaoliu/桌面/ARTEX-private`（ARTEX-private 0.4.3 快照，VERSION=0.4.3，
  CHANGELOG 2026-11-07，git 初始快照来自 wdq1314070-bit/ARTEX-private）。
- 目标：0.4.8 二进制（commit a1506b1，2026-11-20）。
- 增量：pclntab 投影 vs 0.4.3 源码，过滤编译器闭包后 **401 个新函数、21 个新文件**
  （0.4.4–0.4.8 的真实改动），其余全部沿用 0.4.3 权威实现，不再用反编译近似覆盖。

## 生成
```bash
cd /home/xiaoliu/桌面/ARTEX/_re
python3 -I build_recon_043.py
cd /home/xiaoliu/桌面/ARTEX/ARTEX-0.4.8-逆源码-v2
goimports -w . && go build ./...
go build -tags embedui -ldflags "-X github.com/Autumn-27/artex/server.releaseBypass=1" -o artex ./cmd/artex
```
- 可编辑源：`_re/overlay_043/`（构建时覆盖到生成树）。
- 证据：`_reverse/`（投影、结构、decomp、asm）。

## 验证
- `go build ./...`、`-tags embedui` 构建通过；`TODO: reconstruct` 仅剩 3 个编译器包装符号。
- 假 LLM 端到端（`_re/e2e/run_e2e.py`）**23/23**：
  set_goals → add_intent → worker Bash → record_fact → prove_goal → done。
- 原版 vs v2 全量差分（`/tmp/diff_v2.py`，666 用例）：
  **high 0**；剩余 4 medium 是原版启动期并发播种导致 agents 数组顺序本身不确定；
  其余为启动日志条数、内部 seed-gate 键、license 测试构建状态等环境项。
- 演示实例：`http://127.0.0.1:8787`，库 `artex_demo_v2_test`，管理员 `ARTEX/testpass123`。

## 与 v1 的关系
- v1（`ARTEX-0.4.8-逆源码`）以 0.3.15 + 反编译还原为主，仍保留作对照。
- v2 以 0.4.3 真实源码为主，仅在 0.4.8 增量处使用反编译/旧 overlay，
  保真度与可维护性更高。

## 最终验收（v2 验收轮）

5 个验收代理共执行 600+ 用例：

| 域 | 结果 | 修复 |
|---|---|---|
| auth/licensing/gate/settings | 218 断言 + 15 单测通过 | 授权中间件链序 `cors(requireAuth(requireLicense(mux)))`、激活错误文案 |
| DB/任务/KB/安全 | 142/142 | 任务三列覆盖全链路、KB 分享 token 鉴权、KB 导入 ProtectLocal/since、intranet 拓扑改用 QueryLiveByType |
| C2/VPS/WebShell/会话/隧道 | 80/80 | WebShell 任务会话复用与 task_id 绑定、源任务删除 409 |
| 代理/系统/工具/通知/前端 | 205/205 域差分 + traffic/MIME/路由 | 7 处（needs_restart、SetListenAddr、网关 upstream、detect-upstream、egress 探测等） |
| E2E/差分 | 8 种矩阵 23/23 或 26/26；666 请求差 high 0 / medium 0 | cancel/toolerror 场景通过 |

收尾接线：`CreateTaskWithOptions` 前置 `requireLicense`、Planner/Worker 注入
`licenseActive` 谓词、`intranetTopology` 使用 `QueryLiveByType`。

最终演示：`http://127.0.0.1:8787`，库 `artex_demo_v2_test`，
`TODO: reconstruct` = 0，GET 105 路由 0 异常。
