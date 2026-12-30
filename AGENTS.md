# AGENTS.md

本文件约定 AI 协作者在本仓库（ARTEX CTF fork）工作时必须遵守的原则。

## 项目方向

本 fork 唯一目标：**CTF**。非破坏性改动向 CTF 靠拢；任何授权模型或安全边界
（scope、target gate、egress、sandbox/landlock、intercept、认证、密钥）的
改动必须先提议、获所有者批准后才能实施。"CTF 实验室"不是放宽边界的理由。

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

