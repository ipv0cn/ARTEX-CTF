// 0.4.8 guard additions: intranet jump hints and the flattened mode helper.
package guard

import "strings"

// intranetHint returns a jump-host hint when the command touches intranet
// addresses that are not directly reachable.
func (g *Guard) intranetHint(cmd string) string {
	if cmd == "" {
		return ""
	}
	g.mu.Lock()
	probe := g.intranetProbe
	g.mu.Unlock()
	if probe == nil {
		return ""
	}
	hosts := ExtractHosts(cmd)
	if len(hosts) == 0 {
		return ""
	}
	seen := make(map[string]bool)
	var missing []string
	for _, h := range hosts {
		if seen[h] {
			continue
		}
		seen[h] = true
		ok, _ := probe(h)
		if !ok {
			missing = append(missing, h)
		}
	}
	if len(missing) == 0 {
		return ""
	}
	return "命令里有内网地址但还没有可用跳板/隧道：" + strings.Join(missing, ", ") +
		"。直连大概率超时，先在已授权入口拿到 shell 或建 tunnel_* 再经它访问。"
}

// RoEConfigmode is the flattened pclntab name of RoEConfig.mode.
func RoEConfigmode(c RoEConfig) string { return c.mode() }
