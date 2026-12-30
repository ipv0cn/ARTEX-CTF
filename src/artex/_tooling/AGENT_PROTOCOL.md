# 源码还原子代理协议（必读）

目标：把 ARTEX 0.4.8 桩函数按二进制证据重写成真实 Go 实现，优先让前端所有接口可用。

## 工作目录
- 工程（只读）：`/home/xiaoliu/桌面/ARTEX/ARTEX-0.4.8-逆源码/`
- **只改**：`/home/xiaoliu/桌面/ARTEX/_re/overlay/<相同包路径>/*.go`
- 证据：`/home/xiaoliu/桌面/ARTEX/_re/decomp/`（Ghidra 伪 C）、`/home/xiaoliu/桌面/ARTEX/_re/asm/`（汇编）
- 投影/类型：`/home/xiaoliu/桌面/ARTEX/_re/0.4.8-source-projection.txt`、`0.4.8-structs.txt`、`0.4.8-interfaces.txt`
- 上游 0.3.15 基线：`/home/xiaoliu/桌面/ARTEX/_re/artex-0.3.15-src/github.com/Autumn-27/artex@v0.3.15/`

不要改 `build_recon.py`，不要直接改工程目录（每次构建会重建，只有 overlay 保留）。
overlay 里同名方法/函数按 (接收者, 名字) 自动覆盖工程里的桩，所以**用完全相同的接收者和函数名**定义即可。

## 找证据
```bash
grep -rl "artex/server.NAME" /home/xiaoliu/桌面/ARTEX/_re/decomp
grep -rl "artex/db.(*DB).NAME" /home/xiaoliu/桌面/ARTEX/_re/decomp
ls /home/xiaoliu/桌面/ARTEX/_re/asm/<pkg> | grep NAME
```
字符串常量在二进制 .rodata，VA 转文件偏移减 `0x400000`；需要时用 python 读取。

## 签名规则
- **HTTP handler 桩**在工程里已是 `func (r *Server) Name(w http.ResponseWriter, req *http.Request)`；overlay 用同样签名，把 501 换成真实逻辑。
- 普通函数：按反编译 + 调用点推断最精确签名，以 `go build` 报错修正。不要保留 `args ...any) any`，除非确实无法确定且所有调用点可接受。
- 接口方法必须与 `_reverse/0.4.8-interfaces.txt` 中的方法签名逐字一致。
- 未导出的辅助函数留在同包 overlay 文件里，文件名加域前缀，避免冲突。

## 构建（必须加锁）
```bash
flock /tmp/artex-build.lock bash -c '
  python3 -I /home/xiaoliu/桌面/ARTEX/_re/build_recon.py >/dev/null &&
  cd /home/xiaoliu/桌面/ARTEX/ARTEX-0.4.8-逆源码 &&
  $HOME/go/bin/goimports -w <你改过的相对路径...> >/dev/null 2>&1;
  go build ./... 2>&1
'
```
只看你负责文件相关的报错；其他域未完成的报错可忽略。构建会重新生成工程，所以**编辑后先构建再判断**。

## 完成标准
- 你域内的 handler 501 全部替换为可用实现（DB/文件/内存真实逻辑，合理错误码）。
- 你域内普通桩尽量实现；实现不了的保留 `panic` 并在报告里列出。
- 你改动的文件不再引入编译错误。
- 最终报告：已完成文件/函数数、未完成清单、依赖的跨域桩。

## 优先级
1. HTTP handler 桩（用户直接点击的接口）；
2. 这些 handler 的 Manager/DB/Store 直接依赖；
3. 后台工作流（session/c2/tunnel/stage 等）。
