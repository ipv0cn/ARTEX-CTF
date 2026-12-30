# 验收代理协议（第四轮）

目标：不是“能编译”，而是验证**行为正确**并修复偏差。每个代理对自己的域负责到底。

## 环境
- 工程：`/home/xiaoliu/桌面/ARTEX/ARTEX-0.4.8-逆源码/`
- 只改：`/home/xiaoliu/桌面/ARTEX/_re/overlay/`
- 证据：`_re/decomp/`、`_re/asm/`、`_reverse/0.4.8-{structs,interfaces}.txt`、二进制字符串
- 运行中的验收实例：`http://127.0.0.1:8787`（**不要杀**）
  - 登录：`POST /api/auth/login {"username":"ARTEX","password":"testpass123"}` → token
  - DB：`postgres://postgres:Artex%232026@127.0.0.1:5432/artex_test`，可用 psql 校验落库
- 构建（必须加锁）：`flock /tmp/artex-build.lock bash -c 'cd _re && python3 -I build_recon.py && cd OUT && goimports -w . && go build ./...'`
- 禁止调用：`/api/system/restart`、`/api/update/apply|rollback`、删除类接口只在自建数据上调用。

## 验收方法（每个接口）
1. **静态对照**：读对应的 Ghidra 伪 C/汇编，确认状态码、SQL、字段名、错误文案、副作用。
2. **动态测试**：用真实 JSON 负载调用，检查 HTTP 码、响应字段、以及 DB/文件副作用（psql / ls）。
3. **前端契约**：在 `_re/carved-web/_next/static/chunks/*.js` 里找该 API 的调用与读取字段，响应字段必须对得上。
4. **修复**：发现偏差就改 overlay，重建，再测一次。避免改动其它域文件；跨域问题只报告不改。

## 重点排查
- 返回 200 但没落库/没执行；空对象占位；错误被吞。
- handler 注册了但请求体/路径参数名与前端不一致。
- 状态码 200/201/400/404/409 与二进制不一致。
- list 接口分页/排序/字段名；mask 脱敏；secret 加密读写。
- 后台 goroutine（sync、backfill、scheduler）是否真的启动/停止。
- 与 0.3.15 基线相比被 0.4.8 改过的语义（结构体/接口/字段类型）。

## 交付
报告：验收用例数、通过/失败、发现并修复的缺陷（文件+行为）、未修复项及原因、跨域阻塞。
