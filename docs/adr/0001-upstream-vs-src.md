# ADR 0001：上游只读，改动只在 src/artex

- 状态：已采纳
- 日期：2026-12-30
- 相关：`docs/01-architecture.md`、`scripts/bootstrap-src.sh`、`scripts/build.sh`

## 背景

上游发布包（0.4.3 权威源码 + 0.4.8 增量还原 + runtime 资产）既是行为/证据 oracle，也是运行时资产来源。直接在其上修改会失去比对基线，而且还原工具链（`_tooling/build_recon_043.py`）一旦运行会整树重建 source。

## 决策

1. `upstream/` 只读保存原始发布包与归档。
2. `src/artex/` 由 `scripts/bootstrap-src.sh` 从 `upstream/ARTEX-0.4.8-源码与武器知识库-20261211/source/` 复制而来，是唯一可编辑的源码树。
3. 构建默认读取 `src/artex/`；运行目录以符号链接引用 `upstream/.../runtime/` 中的大体积资产。

## 后果

- 优点：基线可回溯；改坏可 `make bootstrap FORCE=1` 重建；上游证据不被污染。
- 代价：工作副本约 67MB；上游若有新版本需要手动重新 bootstrap 并合入改动。
- 回滚：删除 `src/artex`，重新执行 `make bootstrap`。

## 备注

`_tooling/build_recon_043.py` 依赖的 `/home/xiaoliu/...` 路径在本机不存在；即使运行也只影响上游 source（不会影响 src），但仍禁止运行。
