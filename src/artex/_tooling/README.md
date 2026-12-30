# 还原工具与可编辑源（_tooling）

本目录用于复现/继续还原，不属于运行时。

- `overlay_043/`：v2 唯一可编辑源。`build_recon_043.py` 每次从 0.4.3 权威源码重建工程后，
  用它覆盖生成树。
- `build_recon_043.py`：v2 生成器。需 0.4.3 源码位于 `/home/xiaoliu/桌面/ARTEX-private`，
  输出到 `/home/xiaoliu/桌面/ARTEX/ARTEX-0.4.8-逆源码-v2`。路径可按需修改文件头常量。
- `build_recon.py`：v1 生成器（对照用，基线 0.3.15）。
- `AGENT_PROTOCOL.md` / `ACCEPTANCE_PROTOCOL.md`：多代理还原/验收规范。
- `delta_real_new_043_048.json`：0.4.3→0.4.8 的 401 个真实新增函数清单。
- `routes_recovered.txt`：从 0.4.8 Handler 解析的路由→处理函数表。
- `e2e/`：假 LLM（mock_llm.py）、全链路验收（run_e2e.py）、原版差分（diff_v2.py / diff_api.py）。
  运行前按文件头修改二进制路径、端口、数据库名。
- `ghidra_scripts/`：批量建函数/反编译脚本（Ghidra 11.4.2 headless）。
- `scripts/`：pclntab 导出、embed 前端挖取、汇编生成、源码差分。
- `patched/`：原版二进制授权旁路补丁说明与脚本（仅本地研究用；不含二进制）。

## 构建

```bash
flock /tmp/artex-build.lock bash -c '
  cd /home/xiaoliu/桌面/ARTEX/_re &&
  python3 -I build_recon_043.py &&
  cd /home/xiaoliu/桌面/ARTEX/ARTEX-0.4.8-逆源码-v2 &&
  $HOME/go/bin/goimports -w . &&
  GOTOOLCHAIN=go1.27.0 GOFLAGS=-mod=mod go build ./...
'
```

若目录不同，请同时调整 `build_recon_043.py` 顶部的 `BASE`、`OUT`、`OVERLAY`。
