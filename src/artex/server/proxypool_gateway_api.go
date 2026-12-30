package server

// 网关型代理池的 HTTP 接口。
//
// 与现有订阅型接口的分工：
//   POST /api/proxy-pool/fetch    订阅型：拉订阅 → 解析节点
//   POST /api/proxy-pool/gateway  网关型：存配置 → 生成 N 个 sid 节点
//
// 两者写入同一份配置，靠 Kind 区分。启用/停用/测速/切换/自动换 IP 全部共用，
// 因为对 mihomo 来说它们都只是"一组节点"。

import (
	"fmt"
	"log"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Autumn-27/artex/db"
)

// proxyPoolSetGateway 保存网关配置并生成 sid 节点（不启用）。
func (s *Server) proxyPoolSetGateway(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	var body struct {
		Host        string `json:"host"`
		Port        any    `json:"port"`
		Username    string `json:"username"`
		Password    string `json:"password"`
		Duration    any    `json:"duration"`
		NodeCount   any    `json:"node_count"`
		Scheme      string `json:"scheme"`
		Upstream    string `json:"upstream"`
		Account     string `json:"account"`
		Region      string `json:"region"`
		SessionType string `json:"session_type"`
	}
	if err := decode(r, &body); err != nil {
		writeErr(w, 400, err.Error())
		return
	}

	// 密码留空 = 沿用已保存的。前端拿不到明文密码（后端不返回），
	// 所以「只改地区/节点数」时用户不需要重新输一遍密码。
	prev, _ := pg.GetProxyPool()
	password := body.Password
	if strings.TrimSpace(password) == "" && prev != nil && prev.Gateway != nil {
		password = prev.Gateway.Password
	}

	gw := &db.GatewayConfig{
		Host: body.Host, Username: body.Username, Password: password,
		Scheme: body.Scheme, Upstream: body.Upstream,
		Account: body.Account, Region: body.Region, SessionType: body.SessionType,
		Port: toIntAny(body.Port), Duration: toIntAny(body.Duration),
		NodeCount: toIntAny(body.NodeCount),
	}
	if err := normalizeGateway(gw); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	// 前置代理（0.4.8）：用户没填、或填的地址当前不可用时，自动挑一个可用的
	// 本机前置 —— 先沿用静态池已经验证过的前置，再退回端口探测。没有这一步，
	// 网关流量会直接暴露本机 IP / 根本连不出去。
	if up := strings.TrimSpace(gw.Upstream); !upstreamReachable(up) {
		chosen := staticUpstreamOf(prev)
		if chosen == "" {
			if cands := detectBestUpstream(); len(cands) > 0 {
				chosen = cands[0]
			}
		}
		if chosen != "" && chosen != up {
			log.Printf("[proxy-pool] 网关前置不可用，自动使用 %s", maskSecrets(chosen))
			gw.Upstream = chosen
		}
	}
	nodes := buildGatewayNodes(gw)
	if len(nodes) == 0 {
		writeErr(w, 400, "没有生成任何节点")
		return
	}
	// 静态节点保留：网关是兜底池，改它不该把主出口（静态 IP）弄丢。
	if prev != nil {
		var kept []db.ProxyPoolNode
		for _, n := range prev.Nodes {
			if strings.HasPrefix(n.Name, staticNodePrefix) {
				kept = append(kept, n)
			}
		}
		nodes = append(kept, nodes...)
	}

	p, _ := pg.GetProxyPool()
	if p == nil {
		p = &db.ProxyPool{}
	}
	switching := poolKind(p) != db.PoolKindGateway
	p.Kind = db.PoolKindGateway
	p.Gateway = gw
	p.Nodes = nodes
	resetBanRotate()
	p.Skipped = nil
	p.LastError = ""
	p.LastFetchAt = time.Now()
	if switching {
		// 从订阅型切过来：订阅地址留着没意义，清掉避免界面混乱
		p.SubscriptionURL = ""
		p.ActiveName = ""
	}
	if err := pg.SaveProxyPool(p); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	// 网关配置变了，正在跑的话要重建 mihomo 配置
	if poolMgr.running {
		if err := s.startMihomo(p); err != nil {
			p.LastError = err.Error()
			_ = pg.SaveProxyPool(p)
			writeErr(w, 500, err.Error())
			return
		}
		invalidatePoolExit()
	}
	// 回包里的 gateway 同样要脱敏 —— 这条是和 state 并行的第二条泄露路径，
	// 漏了的话每次「生成节点」都会把明文密码回给浏览器。
	safeGW := *gw
	safeGW.Password = ""
	writeJSON(w, 200, map[string]any{"ok": true, "count": len(nodes), "nodes": nodes, "gateway": safeGW})
}

// proxyPoolRefreshGateway 换一批 IP：重建全部 sid。
//
// 用途：整个池子的 IP 都被目标拉黑了，一次性换掉所有出口。
func (s *Server) proxyPoolRefreshGateway(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	p, err := pg.GetProxyPool()
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if poolKind(p) != db.PoolKindGateway {
		writeErr(w, 400, "当前不是网关型代理池")
		return
	}
	if err := refreshGatewayNodes(p); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if err := pg.SaveProxyPool(p); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	invalidatePoolExit()
	if poolMgr.running {
		// 节点数量不变，只是换了 sid —— 热重载就够
		if err := s.reloadPoolConfig(p); err != nil {
			if err2 := s.startMihomo(p); err2 != nil {
				p.LastError = fmt.Sprintf("重载失败(%v)，重启也失败(%v)", err, err2)
				_ = pg.SaveProxyPool(p)
				writeErr(w, 500, p.LastError)
				return
			}
		}
	}
	writeJSON(w, 200, map[string]any{"ok": true, "count": len(p.Nodes), "nodes": p.Nodes})
}

// proxyPoolRotateSID 只换当前节点的 sid（换它的出口 IP，不换节点）。
//
// 为什么需要它：某个 IP 被封了，但节点本身（延迟、地区）是好的。
// 换 sid 比"换到另一个节点"更快 —— 不用等测速，也不用丢掉一个好的线路。
func (s *Server) proxyPoolRotateSID(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	p, err := pg.GetProxyPool()
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if poolKind(p) != db.PoolKindGateway {
		writeErr(w, 400, "当前不是网关型代理池")
		return
	}
	if !poolMgr.running {
		writeErr(w, 400, "代理池未启用")
		return
	}
	cur := poolCurrentNode()
	if cur == "" {
		writeErr(w, 500, "读不到 mihomo 当前节点")
		return
	}
	gw := p.Gateway
	if gw == nil {
		writeErr(w, 500, "网关配置缺失")
		return
	}
	base := stripSessionParams(gw.Username)
	dur := gw.Duration
	if dur <= 0 {
		dur = gatewayDefaultDuration
	}
	newUser := fmt.Sprintf("%s-sid-%s-t-%d", base, randSID(), dur)

	changed := false
	for i := range p.Nodes {
		if p.Nodes[i].Name != cur {
			continue
		}
		if p.Nodes[i].Raw != nil {
			p.Nodes[i].Raw["username"] = newUser
		}
		changed = true
		break
	}
	if !changed {
		writeErr(w, 404, "当前节点不在池里")
		return
	}
	if err := pg.SaveProxyPool(p); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	// 只改了一条凭据，用热重载即可 —— 不重启进程，端口不断。
	// 重载失败才回退到完整重启（那种情况多半是 mihomo 已经不在跑了）。
	if err := s.reloadPoolConfig(p); err != nil {
		if err2 := s.startMihomo(p); err2 != nil {
			writeErr(w, 500, fmt.Sprintf("重载失败(%v)，重启也失败(%v)", err, err2))
			return
		}
	}
	invalidatePoolExit()
	writeJSON(w, 200, map[string]any{"ok": true, "node": cur, "username": newUser})
}

// ── 小工具 ──

// toIntAny 把 JSON 里可能是数字也可能是字符串的值转成 int。
// 前端 input 有时传 "3010" 字符串，有时传 3010 数字，两种都要吃。
func toIntAny(v any) int {
	switch x := v.(type) {
	case int:
		return x
	case int64:
		return int(x)
	case float64:
		return int(x)
	case string:
		n, _ := strconv.Atoi(strings.TrimSpace(x))
		return n
	case nil:
		return 0
	}
	return 0
}

// ===== [0.4.8 DELTA] symbols absent from 0.4.3 source =====
// upstreamReachable (0.4.8 delta; original line 28)
/* Ghidra pseudo-C:

/* WARNING: Unknown calling convention: __fastcall * /

ulong __fastcall server_upstreamReachable(void)

{
  ulong unaff_RBX;
  long unaff_R14;
  ulong uStack0000000000000010;

                    /* github.com/Autumn-27/artex/server.upstreamReachable * /
  while (uStack0000000000000010 = unaff_RBX, &stack0x00000000 <= *(undefined1 **)(unaff_R14 + 0x10))
  {
    func_0x00491ce0();
    unaff_RBX = uStack0000000000000010;
  }
  func_0x00531220();
  if (unaff_RBX == 0) {
    return 0;
  }
  server_probeProxyURL();
  return uStack0000000000000010 & 0xffffffff;
}

*/
func upstreamReachable(raw string) bool {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return false
	}
	_, ok := probeProxyURL(raw)
	return ok
}

// detectBestUpstream (0.4.8 delta; original line 43)
/* Ghidra pseudo-C:

/* WARNING: Unknown calling convention: __fastcall * /

undefined8 __fastcall server_detectBestUpstream(void)

{
  char cVar1;
  undefined8 uVar2;
  undefined8 *puVar3;
  long lVar4;
  long lVar5;
  long lVar6;
  undefined1 *puVar7;
  undefined1 *unaff_RBP;
  undefined1 *puVar8;
  undefined8 uVar9;
  undefined8 uVar10;
  undefined8 uVar11;
  undefined8 *in_R11;
  long unaff_R14;

  do {
                    /* github.com/Autumn-27/artex/server.detectBestUpstream * /
    puVar7 = (undefined1 *)register0x00000020;
    puVar8 = unaff_RBP;
    if (*(undefined1 **)(unaff_R14 + 0x10) < register0x00000020) {
      puVar8 = (undefined1 *)((long)register0x00000020 + -8);
      *(undefined1 **)((long)register0x00000020 + -8) = unaff_RBP;
      puVar7 = (undefined1 *)((long)register0x00000020 + -0x80);
      *(undefined8 *)((long)register0x00000020 + -0x88) = 0x1179dfe;
      uVar2 = func_0x00425220();
      *(undefined8 *)((long)register0x00000020 + -0x18) = uVar2;
      *(undefined8 *)((long)register0x00000020 + -0x88) = 0x1179e19;
      uVar2 = func_0x00425e60();
      *(undefined8 *)((long)register0x00000020 + -0x10) = uVar2;
      *(undefined8 *)((long)register0x00000020 + -0x88) = 0x1179e34;
      uVar2 = func_0x00427460();
      *(undefined8 *)((long)register0x00000020 + -0x20) = uVar2;
      *(undefined8 *)((long)register0x00000020 + -0x88) = 0x1179e4a;
      uVar2 = func_0x0041b780();
      *(undefined8 *)((long)register0x00000020 + -0x48) = uVar2;
      *(long *)((long)register0x00000020 + -0x38) = lRam0000000002f3d780;
      *(long *)((long)register0x00000020 + -0x50) = lRam0000000002f3d788;
      lVar6 = 0;
      lVar4 = lRam0000000002f3d780;
      lVar5 = lRam0000000002f3d788;
      while (lVar6 < lVar5) {
        *(long *)((long)register0x00000020 + -0x58) = lVar6;
        *(undefined8 *)((long)register0x00000020 + -0x60) = *(undefined8 *)(lVar4 + lVar6 * 8);
        *(undefined8 *)((long)register0x00000020 + -0x88) = 0x1179e9e;
        cVar1 = server_portFree();
        if (cVar1 == '\0') {
          *(undefined8 *)((long)register0x00000020 + -0x88) = 0x1179eb3;
          func_0x004a16a0();
          *(undefined8 *)((long)register0x00000020 + -0x88) = 0x1179ec9;
          puVar3 = (undefined8 *)func_0x004265c0();
          *puVar3 = server_detectBestUpstream_func1;
          if (iRam0000000002fe92c0 == 0) {
            uVar2 = *(undefined8 *)((long)register0x00000020 + -0x20);
            uVar9 = *(undefined8 *)((long)register0x00000020 + -0x48);
            uVar10 = *(undefined8 *)((long)register0x00000020 + -0x18);
            uVar11 = *(undefined8 *)((long)register0x00000020 + -0x10);
          }
          else {
            *(undefined8 *)((long)register0x00000020 + -0x88) = 0x1179ef7;
            puVar3 = (undefined8 *)func_0x004935c0();
            uVar2 = *(undefined8 *)((long)register0x00000020 + -0x20);
            *in_R11 = uVar2;
            uVar9 = *(undefined8 *)((long)register0x00000020 + -0x48);
            in_R11[1] = uVar9;
            uVar10 = *(undefined8 *)((long)register0x00000020 + -0x18);
            in_R11[2] = uVar10;
            uVar11 = *(undefined8 *)((long)register0x00000020 + -0x10);
            in_R11[3] = uVar11;
          }
          *(undefined8 **)((long)register0x00000020 + -0x40) = puVar3;
          puVar3[1] = uVar2;
          puVar3[2] = uVar9;
          puVar3[3] = uVar10;
          puVar3[4] = uVar11;
          *(undefined8 *)((long)register0x00000020 + -0x88) = 0x1179f45;
          puVar3 = (undefined8 *)func_0x00425e60();
          *puVar3 = server_detectBestUpstream_gowrap1;
          if (iRam0000000002fe92c0 == 0) {
            uVar2 = *(undefined8 *)((long)register0x00000020 + -0x40);
          }
          else {
            *(undefined8 *)((long)register0x00000020 + -0x88) = 0x1179f65;
            puVar3 = (undefined8 *)func_0x00493560();
            uVar2 = *(undefined8 *)((long)register0x00000020 + -0x40);
            *in_R11 = uVar2;
          }
          puVar3[1] = uVar2;
          puVar3[2] = *(undefined8 *)((long)register0x00000020 + -0x60);
          *(undefined8 *)((long)register0x00000020 + -0x88) = 0x1179f7f;
          func_0x0045e000();
        }
        lVar4 = *(long *)((long)register0x00000020 + -0x38);
        lVar5 = *(long *)((long)register0x00000020 + -0x50);
        lVar6 = *(long *)((long)register0x00000020 + -0x58) + 1;
      }
      *(undefined8 *)((long)register0x00000020 + -0x88) = 0x1179f8f;
      func_0x004a1940();
      if (*(long *)(*(long *)((long)register0x00000020 + -0x10) + 8) == 0) {
        return 0;
      }
      *(undefined8 *)((long)register0x00000020 + -0x88) = 0x1179fa9;
      func_0x00489e60();
      *(code **)((long)register0x00000020 + -0x30) = server_detectBestUpstream_func2;
      *(undefined8 *)((long)register0x00000020 + -0x28) =
           *(undefined8 *)((long)register0x00000020 + -0x10);
      *(undefined8 *)((long)register0x00000020 + -0x88) = 0x1179fd3;
      func_0x0063ad40();
      if ((*(undefined8 **)((long)register0x00000020 + -0x10))[1] != 0) {
        return *(undefined8 *)**(undefined8 **)((long)register0x00000020 + -0x10);
      }
      *(undefined8 *)((long)register0x00000020 + -0x88) = 0x117a006;
      func_0x00493920();
    }
    *(undefined8 *)(puVar7 + -8) = 0x117a00c;
    func_0x00491ce0();
    register0x00000020 = (BADSPACEBASE *)puVar7;
    unaff_RBP = puVar8;
  } while( true );
}

*/
// detectBestUpstream probes the well-known local proxy ports and returns the
// reachable candidates, fastest first.
func detectBestUpstream() []string {
	type cand struct {
		url   string
		delay int64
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
			ok, delay := v2a1ProbeUpstream(raw)
			if ok {
				mu.Lock()
				found = append(found, cand{raw, delay})
				mu.Unlock()
			}
		}(port)
	}
	wg.Wait()
	sort.Slice(found, func(i, j int) bool { return found[i].delay < found[j].delay })
	out := make([]string, 0, len(found))
	for _, c := range found {
		out = append(out, c.url)
	}
	return out
}

// staticUpstreamOf (0.4.8 delta; original line 81)
/* Ghidra pseudo-C:

/* WARNING: Unknown calling convention: __fastcall * /

undefined8 __fastcall server_staticUpstreamOf(void)

{
  char cVar1;
  long in_RAX;
  undefined8 *puVar2;
  undefined8 uVar3;
  long unaff_RBX;
  long lVar4;
  long unaff_R14;
  bool bVar5;
  long lStack0000000000000008;
  undefined8 uStack_88;
  undefined8 uStack_80;
  undefined8 uStack_78;
  undefined8 uStack_70;
  undefined8 uStack_68;
  undefined8 *puStack_60;
  undefined8 uStack_58;
  undefined8 uStack_50;
  undefined8 uStack_48;
  undefined8 uStack_40;
  undefined8 uStack_38;
  undefined8 uStack_30;
  undefined8 uStack_28;
  undefined8 uStack_20;
  undefined8 uStack_18;
  undefined8 uStack_10;

  lStack0000000000000008 = in_RAX;
                    /* github.com/Autumn-27/artex/server.staticUpstreamOf * /
  while (&uStack_88 <= *(undefined8 **)(unaff_R14 + 0x10)) {
    func_0x00491ce0();
  }
  if (lStack0000000000000008 != 0) {
    if (((*(long *)(lStack0000000000000008 + 0x18) != 0) &&
        (unaff_RBX = *(long *)(*(long *)(lStack0000000000000008 + 0x18) + 0x28), unaff_RBX != 0)) &&
       (cVar1 = server_upstreamReachable(), cVar1 != '\0')) {
      return *(undefined8 *)(*(long *)(lStack0000000000000008 + 0x18) + 0x20);
    }
    if (*(long *)(lStack0000000000000008 + 0x18) == 0) {
      bVar5 = false;
    }
    else {
      unaff_RBX = *(long *)(*(long *)(lStack0000000000000008 + 0x18) + 8);
      func_0x00531220();
      bVar5 = unaff_RBX != 0;
    }
    if (bVar5) {
      lVar4 = *(long *)(*(long *)(lStack0000000000000008 + 0x18) + 0x18);
      unaff_RBX = *(long *)(*(long *)(lStack0000000000000008 + 0x18) + 8);
      if (lVar4 == 0) {
        lVar4 = 4;
      }
      puVar2 = (undefined8 *)server_parseStaticLines(lVar4);
      if (unaff_RBX != 0) {
        uStack_58 = *puVar2;
        uStack_50 = puVar2[1];
        uStack_48 = puVar2[2];
        uStack_40 = puVar2[3];
        uStack_38 = puVar2[4];
        uStack_30 = puVar2[5];
        uStack_28 = puVar2[6];
        uStack_20 = puVar2[7];
        uStack_18 = puVar2[8];
        uStack_10 = puVar2[9];
        uVar3 = server_staticNodeURL();
        if (unaff_RBX != 0) {
          return uVar3;
        }
      }
    }
    puStack_60 = *(undefined8 **)(lStack0000000000000008 + 0x30);
    lVar4 = *(long *)(lStack0000000000000008 + 0x38);
    while( true ) {
      if (lVar4 < 1) {
        return 0;
      }
      uStack_88 = puStack_60[5];
      uStack_80 = puStack_60[6];
      uStack_78 = puStack_60[7];
      uStack_70 = puStack_60[8];
      uStack_68 = puStack_60[9];
      if (((2 < (long)puStack_60[1]) && (*(int3 *)*puStack_60 == 0x2d5453)) &&
         (uVar3 = server_staticNodeURL(), unaff_RBX != 0)) break;
      puStack_60 = puStack_60 + 10;
      lVar4 = lVar4 + -1;
    }
    return uVar3;
  }
  return 0;
}

*/
func staticUpstreamOf(p *db.ProxyPool) string {
	if p == nil || p.Static == nil {
		return ""
	}
	if up := strings.TrimSpace(p.Static.Upstream); up != "" {
		if upstreamReachable(up) {
			return up
		}
	}
	if strings.TrimSpace(p.Static.Lines) != "" {
		nodes, _ := parseStaticLines(p.Static.Lines, p.Static.Scheme)
		for _, n := range nodes {
			if u := staticNodeURL(n); u != "" {
				return u
			}
		}
	}
	return upstreamOf(p)
}
