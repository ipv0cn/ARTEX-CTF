package server

// IP 代理池的 HTTP 接口。
//
// 路由（在 server.go 的 mux 里注册）：
//   GET  /api/proxy-pool              读配置 + 实时状态
//   POST /api/proxy-pool/fetch        贴订阅 URL，拉取并解析节点
//   POST /api/proxy-pool/enable       启用（拉起 mihomo + 写 global_proxy）
//   POST /api/proxy-pool/disable      停用（杀 mihomo + 清 global_proxy）
//   POST /api/proxy-pool/switch       手动切到指定节点
//   POST /api/proxy-pool/test         逐个测延迟
//
// 与 egress_proxies 的关系：
//   启用时会 upsert 一条名叫 db.ProxyPoolEggressName 的出口记录，url 指向
//   本地 mihomo（http://127.0.0.1:17890），并把它设为 active。
//   这样「设置 → 出口」页面里能看到"IP 代理池"这一项，也能和别的出口互相切换。

import (
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"net"
	"strconv"

	"github.com/Autumn-27/artex/db"
)

// proxyPoolState 是 GET /api/proxy-pool 的响应体。
type proxyPoolState struct {
	db.ProxyPool
	MihomoRunning bool     `json:"mihomo_running"`
	CurrentNode   string   `json:"current_node"` // 策略组实际在用的节点
	EgressURL     string   `json:"egress_url"`   // localhost 代理地址
	LogTail       []string `json:"log_tail"`     // 最近日志（排错）
	GlobalProxy   string   `json:"global_proxy"` // 当前 settings.global_proxy
	// 经代理池出去时外界看到的 IP。顶栏显示的也是这个值（同一个出口），
	// 两边必须一致 —— 用户要的是"我以为在用哪个 IP"和"实际是哪个 IP"对得上。
	// 池类型：subscription / gateway。前端据此切换表单。
	Kind          string            `json:"kind"`
	Gateway       *db.GatewayConfig `json:"gateway,omitempty"`
	ExitIP        string            `json:"exit_ip"`
	ExitError     string            `json:"exit_error"`
	ExitCheckedAt string            `json:"exit_checked_at"`
}

func (s *Server) proxyPoolState(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	p, err := pg.GetProxyPool()
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	// 先在锁内把状态和日志拷出来，**立刻放锁**。
	// 不能像上一版那样持锁做健康检查和数据库写入 —— 那会在同一个 goroutine 里
	// 二次 Lock，自己锁自己，整个接口挂死（前端 5 秒轮询会迅速堆积）。
	poolMgr.mu.Lock()
	running := poolMgr.running
	logs := append([]string(nil), poolMgr.logTail...)
	poolMgr.mu.Unlock()

	// 健康自检：running 是内存标记，mihomo 崩了它不会自动变。
	// 不纠正的话界面一直显示"运行中"，用户以为在走代理、实际全直连 ——
	// 尤其跑任务时这个错误状态会误导决策。
	// 判据用 API 端口能否连上：进程活着一定在监听，进程死了连接被拒。
	if running && !portListening(db.ProxyPoolAPIPort) {
		poolMgr.mu.Lock()
		poolMgr.running = false
		poolMgr.mu.Unlock()
		running = false
		p.LastError = "mihomo 已退出（端口不再监听），代理池停止工作，请重新「启用」"
		_ = pg.SaveProxyPool(p)
	}

	k := p.Kind
	if k == "" {
		k = db.PoolKindSubscription
	}
	st := proxyPoolState{
		ProxyPool:     *p,
		Kind:          k,
		MihomoRunning: running,
		EgressURL:     db.ProxyPoolURL(),
		LogTail:       logs,
		GlobalProxy:   s.m.GlobalProxy(),
	}
	// 密码不回传给前端。前端保存时留空 = 沿用已保存的值 ——
	// 之前直接把 password 放进响应，等于每次打开页面都把凭据明文送到浏览器。
	if p.Gateway != nil {
		masked := *p.Gateway
		masked.Password = ""
		st.Gateway = &masked
	}
	if running {
		st.CurrentNode = poolCurrentNode()
		// 出口 IP：默认用 30 秒缓存；前端点刷新或刚切完节点时带 ?probe=1 强制探测。
		force := r.URL.Query().Get("probe") == "1"
		// 非 force 走异步：接口立即返回，探测在后台跑（否则一次轮询能挂几十秒）
		ip, at, perr := poolExitIPAsync(force)
		st.ExitIP = ip
		// 探测失败时补一句分级诊断：是前置代理挂了，还是服务商侧的问题。
		// 不给这个提示的话，"前置客户端忘了开"和"余额用完了"看起来一模一样。
		if perr != "" && ip == "" && p.Gateway != nil {
			if hint := diagnoseUpstream(p.Gateway.Upstream); hint != "" {
				perr = perr + " · " + hint
			}
		}
		st.ExitError = perr
		if !at.IsZero() {
			st.ExitCheckedAt = at.Format(time.RFC3339)
		}
	}
	writeJSON(w, 200, st)
}

// NOTE: 0.4.8 no longer exposes POST /api/proxy-pool/fetch (the release mux has
// no such route and returns 404); subscription pull+publish is done through the
// gateway/static configuration instead. The former handler was removed so the
// restored route table matches the binary.

// proxyPoolEnable 启用代理池：拉起 mihomo、把 localhost 地址写进 global_proxy。
func (s *Server) proxyPoolEnable(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	p, err := pg.GetProxyPool()
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if len(p.Nodes) == 0 {
		writeErr(w, 400, "还没有节点，先贴订阅地址并拉取")
		return
	}

	if err := s.startMihomo(p); err != nil {
		p.LastError = err.Error()
		_ = pg.SaveProxyPool(p)
		writeErr(w, 500, err.Error())
		return
	}

	// 记住启用前的 global_proxy —— 停用时恢复它。
	// 用户本来可能配着自建 SS / 机场客户端（127.0.0.1:7892 之类），
	// 被代理池覆盖后停用不该退化成直连。
	if cur := s.m.GlobalProxy(); cur != db.ProxyPoolURL() {
		p.PrevProxy = cur
	}

	// 写 global_proxy：所有既有流量路径（agent bash env / WebFetch / MITM 上游）自动跟着变
	if err := s.m.SetGlobalProxy(db.ProxyPoolURL()); err != nil {
		s.stopMihomo()
		writeErr(w, 500, "设置全局代理失败: "+err.Error())
		return
	}

	p.Enabled = true
	resetBanRotate() // 局面变了，旧的耗尽判定作废
	// 启用代理池的目的就是"被封了换 IP"，所以默认把自动切换打开。
	// 之前这个字段从创建起就是 false（Go 零值），前端也没有开关 ——
	// 等于封禁检测那条链路永远走不到，功能形同虚设。
	p.AutoSwitch = true
	p.LastError = "" // 清错误；Skipped 保留（剔除坏节点是正常降级，要展示给用户）
	p.FailCount = 0
	if err := pg.SaveProxyPool(p); err != nil {
		writeErr(w, 500, err.Error())
		return
	}

	invalidatePoolExit()  // 出口变了，缓存作废
	s.refreshBanHandler() // 开关变了，guard 的判定逻辑要跟着变
	writeJSON(w, 200, map[string]any{
		"ok":           true,
		"global_proxy": db.ProxyPoolURL(),
		"current_node": poolCurrentNode(),
	})
}

// proxyPoolDisable 停用：杀进程、清 global_proxy、清活跃标记。
func (s *Server) proxyPoolDisable(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	s.stopMihomo()

	// 恢复启用前的代理。若当前 global_proxy 已不是代理池地址（用户手动改过），
	// 尊重用户的改动，不覆盖。
	restored := ""
	if cur := s.m.GlobalProxy(); cur == db.ProxyPoolURL() {
		p0, _ := pg.GetProxyPool()
		restored = ""
		if p0 != nil {
			restored = p0.PrevProxy
		}
		if err := s.m.SetGlobalProxy(restored); err != nil {
			writeErr(w, 500, err.Error())
			return
		}
	}

	p, _ := pg.GetProxyPool()
	if p != nil {
		p.Enabled = false
		p.FailCount = 0
		resetBanRotate()
		p.PrevProxy = "" // 已恢复，清掉备忘
		_ = pg.SaveProxyPool(p)
	}
	invalidatePoolExit()
	s.refreshBanHandler()
	writeJSON(w, 200, map[string]any{"ok": true, "restored_proxy": restored})
}

// proxyPoolSwitch 手动切节点。
//
// name 传空表示清除手动选择、回到按延迟自动选。
func (s *Server) proxyPoolSwitch(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	var body struct {
		Name string `json:"name"`
	}
	if err := decode(r, &body); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	p, err := pg.GetProxyPool()
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if !poolMgr.running {
		writeErr(w, 400, "代理池未启用")
		return
	}

	body.Name = strings.TrimSpace(body.Name)
	if body.Name != "" {
		// 校验节点存在
		found := false
		for _, n := range p.Nodes {
			if n.Name == body.Name {
				found = true
				break
			}
		}
		if !found {
			writeErr(w, 404, "节点不存在")
			return
		}
		if err := poolSwitchTo(body.Name); err != nil {
			writeErr(w, 500, err.Error())
			return
		}
	}

	p.ActiveName = body.Name
	resetBanRotate()
	p.FailCount = 0
	if err := pg.SaveProxyPool(p); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	// 手动切换后要让 mihomo 重新生成配置（select 组 vs url-test 组不同）
	if err := s.startMihomo(p); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	invalidatePoolExit() // 换了节点，出口 IP 变了
	writeJSON(w, 200, map[string]any{"ok": true, "current_node": poolCurrentNode()})
}

// proxyPoolTest 逐个测延迟，结果写回节点列表。
func (s *Server) proxyPoolTest(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	p, err := pg.GetProxyPool()
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	// 未启用时没有 mihomo，测不了真实代理延迟，但可以测 TCP 连通性 ——
	// 拉完订阅先筛一遍死节点，比"必须启用了才能测"实用得多。
	// 注意 TCP 通不代表代理能连（还有认证/协议/SNI），所以返回 mode 让前端说明。
	mode := "proxy"
	if !poolMgr.running {
		mode = "tcp"
		for i := range p.Nodes {
			ms := tcpProbe(p.Nodes[i].Server, p.Nodes[i].Port, 3*time.Second)
			p.Nodes[i].Delay = ms
			p.Nodes[i].Alive = ms > 0
		}
	} else {
		for i := range p.Nodes {
			d := poolNodeDelay(p.Nodes[i].Name, 4000)
			p.Nodes[i].Delay = d
			p.Nodes[i].Alive = d > 0
		}
	}
	if err := pg.SaveProxyPool(p); err != nil {
		writeErr(w, 500, err.Error())
		return
	}

	alive := 0
	for _, n := range p.Nodes {
		if n.Alive {
			alive++
		}
	}
	writeJSON(w, 200, map[string]any{
		"ok":           true,
		"alive":        alive,
		"total":        len(p.Nodes),
		"nodes":        p.Nodes,
		"mode":         mode, // proxy = 真实代理延迟；tcp = 仅连通性（未启用）
		"current_node": poolCurrentNode(),
	})
}

// proxyPoolRotateNow 立刻切到下一个可用节点（给 agent 封禁检测调用，也可手动点）。
func (s *Server) proxyPoolRotateNow(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	p, err := pg.GetProxyPool()
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if !poolMgr.running {
		writeErr(w, 400, "代理池未启用")
		return
	}
	name, err := s.poolRotate(p)
	if err != nil {
		p.FailCount++
		p.LastError = err.Error()
		_ = pg.SaveProxyPool(p)
		writeErr(w, 500, err.Error())
		return
	}
	p.FailCount = 0
	p.LastError = ""
	_ = pg.SaveProxyPool(p)
	invalidatePoolExit() // 换了节点，出口 IP 变了
	writeJSON(w, 200, map[string]any{"ok": true, "switched_to": name})
}

// tcpProbe 测到 host:port 的 TCP 握手耗时（毫秒），失败返回 0。
//
// 用途：代理池未启用（没有 mihomo）时给节点做个连通性粗筛。
// 它不验证代理协议本身能不能用，只是排除"地址根本连不上"的死节点。
func tcpProbe(host string, port int, timeout time.Duration) int {
	if host == "" || port <= 0 {
		return 0
	}
	start := time.Now()
	conn, err := net.DialTimeout("tcp", net.JoinHostPort(host, strconv.Itoa(port)), timeout)
	if err != nil {
		return 0
	}
	_ = conn.Close()
	return int(time.Since(start).Milliseconds())
}

// proxyPoolSetAutoSwitch 开关「命中封禁自动换节点」。
//
// 这个开关此前没有任何 API 也没有界面，AutoSwitch 恒为 false，
// 封禁检测那条链路（guard.banCheck → makeBanHandler）走不到，
// 用户会以为"配了就会自动换"，实际封了也不动。
func (s *Server) proxyPoolSetAutoSwitch(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	var body struct {
		Enabled bool `json:"enabled"`
	}
	if err := decode(r, &body); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	p, err := pg.GetProxyPool()
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	p.AutoSwitch = body.Enabled
	if err := pg.SaveProxyPool(p); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	s.refreshBanHandler()
	writeJSON(w, 200, map[string]any{"ok": true, "auto_switch": p.AutoSwitch})
}

// ===== [0.4.8 DELTA] symbols absent from 0.4.3 source =====
// probeProxyURL (0.4.8 delta; original line 455)
/* Ghidra pseudo-C:

/* WARNING: Removing unreachable block (ram,0x01174e15) * /
/* WARNING: Removing unreachable block (ram,0x01174e73) * /
/* WARNING: Removing unreachable block (ram,0x01174f97) * /
/* WARNING: Removing unreachable block (ram,0x01174fef) * /
/* WARNING: Removing unreachable block (ram,0x01174fab) * /
/* WARNING: Removing unreachable block (ram,0x01174fb4) * /
/* WARNING: Removing unreachable block (ram,0x01174ebd) * /
/* WARNING: Removing unreachable block (ram,0x01174edc) * /
/* WARNING: Removing unreachable block (ram,0x01174f21) * /
/* WARNING: Unknown calling convention: __fastcall * /

undefined8 __fastcall server_probeProxyURL(void)

{
  long lVar1;
  undefined8 uVar2;
  long unaff_RBX;
  long *in_R11;
  long unaff_R14;
  undefined1 auStack_60 [8];
  undefined8 *puStack_58;
  undefined8 uStack_50;
  undefined8 *puStack_48;
  code *pcStack_28;
  long lStack_20;
  code **ppcStack_18;

                    /* github.com/Autumn-27/artex/server.probeProxyURL * /
  while (auStack_60 <= *(undefined1 **)(unaff_R14 + 0x10)) {
    func_0x00491ce0();
  }
  lVar1 = func_0x005f92e0();
  if ((unaff_RBX == 0) && (*(long *)(lVar1 + 0x30) != 0)) {
    puStack_48 = (undefined8 *)func_0x00425b00();
    *puStack_48 = &UNK_007e5940;
    if (iRam0000000002fe92c0 != 0) {
      puStack_48 = (undefined8 *)func_0x00493560();
      *in_R11 = lVar1;
    }
    puStack_48[1] = lVar1;
    lVar1 = func_0x00425220();
    if (iRam0000000002fe92c0 != 0) {
      lVar1 = func_0x00493560();
      *in_R11 = (long)puStack_48;
    }
    *(undefined8 **)(lVar1 + 0xa8) = puStack_48;
    *(undefined8 *)(lVar1 + 0xe0) = 5000000000;
    *(undefined8 *)(lVar1 + 0x110) = 6000000000;
    pcStack_28 = server_probeProxyURL_deferwrap1;
    ppcStack_18 = &pcStack_28;
    lStack_20 = lVar1;
    puStack_58 = (undefined8 *)func_0x004265c0();
    *puStack_58 = &UNK_02e42c20;
    if (iRam0000000002fe92c0 != 0) {
      puStack_58 = (undefined8 *)func_0x00493560();
      *in_R11 = lVar1;
    }
    puStack_58[1] = lVar1;
    uVar2 = 9000000000;
    puStack_58[5] = 9000000000;
    func_0x004f3d80();
    uStack_50 = uVar2;
    func_0x0079ec20();
    (**ppcStack_18)();
    return 0;
  }
  return 0;
}

*/
func probeProxyURL(raw string) (int64, bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return 0, false
	}
	tr := &http.Transport{
		Proxy:                 http.ProxyURL(u),
		TLSHandshakeTimeout:   5 * time.Second,
		ResponseHeaderTimeout: 6 * time.Second,
	}
	defer tr.CloseIdleConnections()
	client := &http.Client{Transport: tr, Timeout: 5 * time.Second}
	start := time.Now()
	resp, err := client.Get("https://www.gstatic.com/generate_204")
	if err != nil {
		return 0, false
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 500 {
		return 0, false
	}
	return time.Since(start).Milliseconds(), true
}

// (*Server)proxyPoolDetectUpstream (0.4.8 delta; original line 482)
// POST /api/proxy-pool/detect-upstream — probe well-known local proxy ports.
func (r *Server) proxyPoolDetectUpstream(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "只接受 POST"})
		return
	}
	// 0.4.8 回包 items 是对象数组（url/port/delay_ms），不是字符串数组；
	// 前端据此显示"地址 + 延迟"并让用户点选。
	type cand struct {
		URL     string `json:"url"`
		Port    int    `json:"port"`
		DelayMS int64  `json:"delay_ms"`
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	var found []cand
	for _, port := range v2a1UpstreamPorts {
		if portFree(port) {
			continue
		}
		wg.Add(1)
		go func(port int) {
			defer wg.Done()
			raw := fmt.Sprintf("http://127.0.0.1:%d", port)
			ok, latency := v2a1ProbeUpstream(raw)
			if ok {
				mu.Lock()
				found = append(found, cand{URL: raw, Port: port, DelayMS: latency})
				mu.Unlock()
			}
		}(port)
	}
	wg.Wait()
	sort.Slice(found, func(i, j int) bool { return found[i].DelayMS < found[j].DelayMS })
	out := make([]cand, 0, len(found))
	out = append(out, found...)
	p := (*db.ProxyPool)(nil)
	if r != nil && r.m != nil && r.m.pg != nil {
		p, _ = r.m.pg.GetProxyPool()
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"items":   out,
		"current": upstreamOf(p),
	})
}

// upstreamOf (0.4.8 delta; original line 537)
/* Ghidra pseudo-C:

/* WARNING: Unknown calling convention: __fastcall * /

undefined8 __fastcall server_upstreamOf(void)

{
  long in_RAX;
  undefined8 uVar1;
  long lVar2;
  long unaff_RBX;
  long unaff_R14;
  undefined8 uStack_38;
  undefined8 uStack_30;
  undefined8 uStack_28;
  undefined8 uStack_20;
  undefined8 uStack_18;
  undefined8 *puStack_10;

                    /* github.com/Autumn-27/artex/server.upstreamOf * /
  while (&uStack_38 <= *(undefined8 **)(unaff_R14 + 0x10)) {
    func_0x00491ce0();
  }
  if (in_RAX == 0) {
    return 0;
  }
  lVar2 = *(long *)(in_RAX + 0x10);
  if ((lVar2 != 0) && (unaff_RBX = *(long *)(lVar2 + 0x60), unaff_RBX != 0)) {
    return *(undefined8 *)(lVar2 + 0x58);
  }
  lVar2 = *(long *)(in_RAX + 0x18);
  if ((lVar2 != 0) && (unaff_RBX = *(long *)(lVar2 + 0x28), unaff_RBX != 0)) {
    return *(undefined8 *)(lVar2 + 0x20);
  }
  puStack_10 = *(undefined8 **)(in_RAX + 0x30);
  lVar2 = *(long *)(in_RAX + 0x38);
  while( true ) {
    if (lVar2 < 1) {
      return 0;
    }
    uStack_38 = puStack_10[5];
    uStack_30 = puStack_10[6];
    uStack_28 = puStack_10[7];
    uStack_20 = puStack_10[8];
    uStack_18 = puStack_10[9];
    if (((2 < (long)puStack_10[1]) && (*(int3 *)*puStack_10 == 0x2d5453)) &&
       (uVar1 = server_staticNodeURL(), unaff_RBX != 0)) break;
    puStack_10 = puStack_10 + 10;
    lVar2 = lVar2 + -1;
  }
  return uVar1;
}

*/
func upstreamOf(p *db.ProxyPool) string {
	if p == nil {
		return ""
	}
	if p.Gateway != nil && strings.TrimSpace(p.Gateway.Upstream) != "" {
		return strings.TrimSpace(p.Gateway.Upstream)
	}
	if p.Static != nil && strings.TrimSpace(p.Static.Upstream) != "" {
		return strings.TrimSpace(p.Static.Upstream)
	}
	for _, n := range p.Nodes {
		if strings.HasPrefix(n.Name, "ST-") {
			if u := staticNodeURL(n); u != "" {
				return u
			}
		}
	}
	return ""
}

// staticNodeURL (0.4.8 delta; original line 561)
/* Ghidra pseudo-C:

/* WARNING: Unknown calling convention: __fastcall * /

undefined8 __fastcall server_staticNodeURL(void)

{
  long lVar1;
  undefined8 *puVar2;
  undefined8 uVar3;
  long lVar4;
  long unaff_R14;
  undefined1 auVar5 [16];
  long in_stack_00000020;
  long in_stack_00000028;
  long in_stack_00000038;
  long in_stack_00000050;
  long lStack_150;
  long lStack_148;
  undefined8 uStack_140;
  undefined8 uStack_138;
  undefined8 uStack_130;
  undefined8 uStack_128;
  undefined *puStack_120;
  undefined8 uStack_118;
  undefined8 uStack_110;
  undefined *puStack_108;
  long lStack_100;
  undefined *puStack_f8;
  undefined8 uStack_f0;
  undefined8 uStack_e8;
  long lStack_e0;
  undefined *puStack_d8;
  undefined8 uStack_d0;
  undefined8 uStack_c8;
  long lStack_c0;
  undefined *puStack_b8;
  undefined8 uStack_b0;
  undefined8 uStack_a8;
  long lStack_a0;
  undefined *puStack_98;
  undefined8 uStack_90;
  undefined8 uStack_88;
  undefined8 uStack_80;
  undefined *puStack_78;
  long lStack_70;
  undefined *puStack_68;
  undefined8 uStack_60;
  undefined8 uStack_58;
  long lStack_50;
  undefined *puStack_48;
  undefined8 uStack_40;
  undefined8 uStack_38;
  long lStack_30;
  undefined *puStack_28;
  undefined8 uStack_20;
  undefined8 uStack_18;
  undefined8 uStack_10;

                    /* github.com/Autumn-27/artex/server.staticNodeURL * /
  while (&lStack_150 <= *(long **)(unaff_R14 + 0x10)) {
    func_0x00491ce0();
  }
  func_0x00531220();
  puStack_120 = (undefined *)func_0x0052fd40();
  uStack_110 = func_0x00531220();
  if (in_stack_00000038 == 0) {
    in_stack_00000038 = 4;
    puStack_120 = &UNK_0130c0c0;
  }
  if ((in_stack_00000020 != 0) && (0 < in_stack_00000028)) {
    lStack_148 = in_stack_00000020;
    if (in_stack_00000050 == 0) {
      lVar4 = 0;
      lStack_150 = 0;
      uStack_118 = 0;
      uVar3 = 0;
    }
    else {
      puVar2 = (undefined8 *)func_0x0040cc40(8,in_stack_00000050,puStack_120,&UNK_0131648d);
      if ((undefined *)*puVar2 == &UNK_02d2c498) {
        uStack_128 = *(undefined8 *)puVar2[1];
        lVar4 = ((undefined8 *)puVar2[1])[1];
      }
      else {
        lVar4 = 0;
        uStack_128 = 0;
      }
      puVar2 = (undefined8 *)func_0x0040cc40(8,uStack_128,lVar4,&UNK_01315f1d);
      uVar3 = uStack_128;
      if ((undefined *)*puVar2 == &UNK_02d2c498) {
        uStack_118 = *(undefined8 *)puVar2[1];
        lStack_150 = ((undefined8 *)puVar2[1])[1];
      }
      else {
        lStack_150 = 0;
        uStack_118 = 0;
      }
    }
    if (lVar4 != 0) {
      if (lStack_150 == 0) {
        uStack_130 = func_0x005f8e00();
        uStack_18 = func_0x00413b40();
        puStack_78 = puStack_120;
        uStack_60 = 3;
        puStack_68 = &UNK_0130b6ac;
        uStack_58 = uStack_130;
        uStack_40 = 1;
        puStack_48 = &UNK_020f7428;
        lStack_30 = lStack_148;
        uStack_38 = uStack_110;
        uStack_20 = 1;
        puStack_28 = &UNK_020f48f8;
        uStack_10 = 10;
        lStack_70 = in_stack_00000038;
        lStack_50 = lVar4;
        uVar3 = func_0x0046f300(7);
        return uVar3;
      }
      uStack_138 = func_0x005f8e00();
      lVar1 = lStack_150;
      uStack_140 = func_0x005f8e00();
      uStack_88 = func_0x00413b40();
      puStack_108 = puStack_120;
      uStack_f0 = 3;
      puStack_f8 = &UNK_0130b6ac;
      uStack_e8 = uStack_138;
      uStack_d0 = 1;
      puStack_d8 = &UNK_020f48f8;
      lStack_c0 = lVar1;
      uStack_c8 = uStack_140;
      uStack_b0 = 1;
      puStack_b8 = &UNK_020f7428;
      lStack_a0 = lStack_148;
      uStack_a8 = uStack_110;
      uStack_90 = 1;
      puStack_98 = &UNK_020f48f8;
      uStack_80 = 10;
      lStack_100 = in_stack_00000038;
      lStack_e0 = lVar4;
      uVar3 = func_0x0046f300(9);
      return uVar3;
    }
    auVar5 = func_0x00413b40(lStack_150,0,puStack_120,in_stack_00000038,uVar3);
    uVar3 = func_0x0046f740(&UNK_0130b6ac,3,auVar5._8_8_,in_stack_00000038,uStack_110,lStack_148,
                            auVar5._0_8_,10);
    return uVar3;
  }
  return 0;
}

*/
func staticNodeURL(n db.ProxyPoolNode) string {
	scheme := strings.ToLower(strings.TrimSpace(n.Type))
	if scheme == "" {
		scheme = "http"
	}
	host := strings.TrimSpace(n.Server)
	if host == "" {
		return ""
	}
	hostport := net.JoinHostPort(host, strconv.Itoa(n.Port))
	if n.Raw != nil {
		user, _ := n.Raw["username"].(string)
		pass, _ := n.Raw["password"].(string)
		if user != "" {
			if pass != "" {
				return scheme + "://" + user + ":" + pass + "@" + hostport
			}
			return scheme + "://" + user + "@" + hostport
		}
	}
	return scheme + "://" + hostport
}
