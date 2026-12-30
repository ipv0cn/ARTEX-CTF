// RECOVERED IMPLEMENTATION for ARTEX 0.4.8 (R2 domain).
// Rotating the per-task mihomo selector between proxy-pool nodes.
package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	pgdb "github.com/Autumn-27/artex/db"
)

// taskChanPortOf resolves the local listener port for a task's channel.
func taskChanPortOf(taskID int64) int {
	ch := r2ChanPool.Get(taskID)
	if ch == nil {
		return 0
	}
	return ch.Port
}

// rotateTaskChannel moves the task's selector to the least-used healthy node,
// marking nodes that reject the switch as banned for this channel.
func (r *Manager) rotateTaskChannel(taskID int64) bool {
	ch := r2ChanPool.Get(taskID)
	if ch == nil {
		return false
	}
	if r == nil || r.pg == nil {
		return false
	}
	pp, err := r.pg.GetProxyPool()
	if err != nil || pp == nil {
		return false
	}
	if !pp.Enabled || len(pp.Nodes) == 0 {
		log.Printf("[taskchan] 代理池未启用或无节点，跳过轮换 (task=%d channel=%s)", taskID, ch.Group)
		return true
	}
	nodes := make([]string, 0, len(pp.Nodes))
	for _, n := range pp.Nodes {
		if name := strings.TrimSpace(n.Name); name != "" {
			nodes = append(nodes, name)
		}
	}
	if len(nodes) == 0 {
		return true
	}
	pick := r2ChanPool.PickNextNode(taskID, nodes)
	if pick == "" {
		log.Printf("[taskchan] 所有节点均已被通道 %s 禁用，重置后重选", ch.Group)
		r2ChanPool.ResetBanned(taskID)
		pick = r2ChanPool.PickNextNode(taskID, nodes)
	}
	if pick == "" {
		log.Printf("[taskchan] 通道 %s 无可用节点", ch.Group)
		return true
	}
	for i := 0; i < 3; i++ {
		if cur := taskChanCurrentByGroup(ch.Group); cur == pick {
			return true
		}
		err := taskChanSwitchTo(pick, ch.Index)
		if err == nil {
			log.Printf("[taskchan] 通道 %s 切换到节点 %s", ch.Group, pick)
			return true
		}
		r2ChanPool.MarkBanned(taskID, pick)
		log.Printf("[taskchan] 通道 %s 切换节点 %s 失败: %v", ch.Group, pick, err)
		pick = r2ChanPool.PickNextNode(taskID, nodes)
		if pick == "" {
			break
		}
	}
	log.Printf("[taskchan] 通道 %s 轮换失败，保留当前节点", ch.Group)
	return true
}

// taskChanSwitchTo points the selector group for index at node.
func taskChanSwitchTo(node string, index int) error {
	node = strings.TrimSpace(node)
	if node == "" {
		return fmt.Errorf("组名或节点为空")
	}
	group := fmt.Sprintf("TASK-%03d", index)
	body, _ := json.Marshal(map[string]string{"name": node})
	_, status, err := poolAPIWithTimeout(http.MethodPut, "/proxies/"+group, body, 8*time.Second)
	if err != nil {
		return err
	}
	if status < 200 || status >= 300 {
		return fmt.Errorf("mihomo 返回 HTTP %d", status)
	}
	return nil
}

// taskChanCurrent returns the node currently selected for the task's channel
// (empty on any error).
func taskChanCurrent(taskID int64) string {
	ch := r2ChanPool.Get(taskID)
	if ch == nil {
		return ""
	}
	return taskChanCurrentByGroup(ch.Group)
}

func taskChanCurrentByGroup(group string) string {
	data, status, err := poolAPI(http.MethodGet, "/proxies/"+group, nil)
	if err != nil || status != http.StatusOK {
		return ""
	}
	var out struct {
		Now string `json:"now"`
	}
	if json.Unmarshal(data, &out) != nil {
		return ""
	}
	return out.Now
}

// taskChanUsage returns per-task proxy usage counts derived from mihomo's
// selector table.
func taskChanUsage(taskIDs []int64) map[int64]int {
	out := make(map[int64]int, len(taskIDs))
	for _, id := range taskIDs {
		out[id] = 0
	}
	data, status, err := poolAPI(http.MethodGet, "/proxies", nil)
	if err != nil || status != http.StatusOK {
		return out
	}
	var proxies map[string]struct {
		Now   string `json:"now"`
		Type  string `json:"type"`
		Alive bool   `json:"alive"`
	}
	if json.Unmarshal(data, &proxies) != nil {
		return out
	}
	for _, id := range taskIDs {
		ch := r2ChanPool.Get(id)
		if ch == nil {
			continue
		}
		if p, ok := proxies[ch.Group]; ok && strings.TrimSpace(p.Now) != "" {
			out[id]++
		}
	}
	return out
}

// poolAPIWithTimeout is poolAPI with an explicit context deadline.
func poolAPIWithTimeout(method, path string, body []byte, timeout time.Duration) ([]byte, int, error) {
	base := fmt.Sprintf("http://127.0.0.1:%d", pgdb.ProxyPoolAPIPort)
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	var rdr io.Reader
	if len(body) > 0 {
		rdr = strings.NewReader(string(body))
	}
	req, err := http.NewRequestWithContext(ctx, method, base+path, rdr)
	if err != nil {
		return nil, 0, err
	}
	if len(body) > 0 {
		req.Header.Set("Content-Type", "application/json")
	}
	client := &http.Client{Timeout: timeout}
	resp, err := client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	return data, resp.StatusCode, err
}
