# upstream — 只读上游发布包

本目录是 ARTEX 0.4.8 发布包的原始归档与解包结果，**只读**，不在此修改。

## 内容

- `ARTEX-0.4.8-源码与武器知识库-20261211/` — 解包目录
  - `source/` — 0.4.3 权威源码 + 0.4.8 增量还原（可编译工程；可编辑工作副本见 `../../src/artex`）
  - `runtime/` — 发布包运行时资产：`data/tools`、`redteam`（knowledge.db / cve.db / pocs / kb-tgsec）、`skills`、`nuclei-templates`
  - `完整包说明.md`、`source/源码解读与交接清单.md` — 上游说明（已知与实物有偏差，见 `docs/01-architecture.md` 第 12 节）
- `archive/老魏ARTEX-0.4.8-源码与武器知识库-20261211.tar.gz` — 原始归档（587MB）
- `SHA256SUMS` — 归档校验和（`cd upstream && sha256sum -c SHA256SUMS`）

## 规则

- 不改本目录任何文件；改动只在 `src/artex/`。
- 大文件不复制；运行目录用符号链接引用 `runtime/`。
- 不运行 `source/_tooling/build_recon_043.py`（路径写死为不存在的 `/home/xiaoliu/...`，且会重建 source 树）。
- 工作副本可用 `make bootstrap FORCE=1` 从 `source/` 重新生成（⚠ 会丢弃 src 改动）。
