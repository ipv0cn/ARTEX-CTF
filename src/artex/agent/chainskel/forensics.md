# chains-forensics L3 决策骨架(场景→判据→转向;适应 CTF 取证题)
- 场景:拿到磁盘/内存镜像|判据:先 file + hash + mmls/parted 看分区;内存镜像用 volatility 先做 imageinfo 指纹|转向:磁盘只读挂载或用 fls/icat 列删文件;内存按 profile 跑 pslist/cmdline/filescan
- 场景:PCAP 流量题|判据:先 tshark 协议分层统计,找出非常用协议/大流/异常请求;导出对象看文件|转向:HTTP 对象导出、DNS 隧道看子域编码、TLS 需密钥/证书;无流量特征转协议解析脚本
- 场景:隐写 / 音频 / 图片|判据:strings + exiftool + binwalk 先看明文与元数据;图片看 LSB/通道/PVD,zsteg/steghide 试空口令|转向:无果看文件结构(chunk/trailer)与熵;音频看频谱/反相/采样率
- 场景:日志 / 事件取证|判据:先时间线归一化(UTC/本地时区),再按用户/主机/进程做事件关联;找异常登录/执行/外连|转向:日志量大用脚本聚合;journal/evtx/registry 用专用工具解析
- 场景:Windows 注册表 / 用户痕迹|判据:先看 NTUSER.DAT 的 Run/NTFS/USB 与 Software 的持久化项;Hive 用 regripper/Registry Explorer|转向:时间篡改看 $MFT/logfile;找回删除看 $Recycle.Bin
- 场景:删除文件 / 凭据恢复|判据:先确认文件系统与是否被覆写;按魔数与 inode 扫描|转向:无 inode 转全盘 carve(scalpel/foremost);凭据看 SAM/LSA/Memory
- 场景:区块链 / 交易题|判据:给地址/tx hash → 区块链浏览器查交易与合约;给字节码先反汇编|转向:混币/Tornado 看关联地址;合约看事件与 internal tx
- 场景:信号 / 硬件侧信道|判据:先看采样率与周期;功耗/时序找密钥相关点做相关分析/模板|转向:未对齐先对齐(trigger/峰值);数据量大转分段统计
- 场景:取证题卡住|判据:回看题目描述每个词与时间范围——"何时/何人/何文件"往往限定了解法|转向:换视角(从攻击者留下的痕迹反推),检查隐藏分区/未分配空间/内存快照
