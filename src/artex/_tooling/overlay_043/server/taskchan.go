// RECOVERED IMPLEMENTATION for ARTEX 0.4.8 (R2 domain).
// Per-task mihomo selector channels: each running task owns one channel whose
// group name is TASK-<index> and whose local listener port is 25300+index.
package server

import (
	"fmt"
	"log"
)

const (
	r2TaskChanBasePort = 25300
	r2TaskChanCount    = 128
)

// r2ChanPool is the process-wide channel pool.
var r2ChanPool = newTaskChanPool()

func newTaskChanPool() *taskChanPool {
	p := &taskChanPool{
		byTask:  make(map[int64]*taskChan),
		nodeUse: make(map[string]int),
		free:    make([]int, 0, r2TaskChanCount),
	}
	for i := 0; i < r2TaskChanCount; i++ {
		p.free = append(p.free, i)
	}
	return p
}

// Acquire returns the task's channel, allocating one of the free slots. It
// returns nil when all 128 channels are in use.
func (r *taskChanPool) Acquire(taskID int64) *taskChan {
	if r == nil || taskID <= 0 {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if ch := r.byTask[taskID]; ch != nil {
		return ch
	}
	if len(r.free) == 0 {
		return nil
	}
	idx := r.free[0]
	r.free = r.free[1:]
	ch := &taskChan{
		Index:  idx,
		Group:  fmt.Sprintf("TASK-%03d", idx),
		Port:   r2TaskChanBasePort + idx,
		Banned: make(map[string]bool),
	}
	r.byTask[taskID] = ch
	return ch
}

// Release returns the task's channel to the free list.
func (r *taskChanPool) Release(taskID int64) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	ch := r.byTask[taskID]
	if ch == nil {
		return
	}
	delete(r.byTask, taskID)
	r.free = append(r.free, ch.Index)
}

// Get returns the task's channel without allocating.
func (r *taskChanPool) Get(taskID int64) *taskChan {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.byTask[taskID]
}

// MarkBanned remembers that node failed for the task's channel.
func (r *taskChanPool) MarkBanned(taskID int64, node string) {
	if r == nil || node == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	ch := r.byTask[taskID]
	if ch == nil {
		return
	}
	if ch.Banned == nil {
		ch.Banned = make(map[string]bool)
	}
	ch.Banned[node] = true
}

// initChannel initializes a channel's selector to node, retrying three times
// like the original implementation.
func (r *taskChanPool) initChannel(ch *taskChan, node string) error {
	if ch == nil {
		return fmt.Errorf("通道为空")
	}
	r.mu.Lock()
	already := ch.inited
	ch.inited = true
	r.mu.Unlock()
	if already {
		return nil
	}
	var lastErr error
	for i := 0; i < 3; i++ {
		if err := taskChanSwitchTo(node, ch.Index); err == nil {
			log.Printf("[taskchan] 通道 %s 初始化 → %s", ch.Group, node)
			return nil
		} else {
			lastErr = err
		}
	}
	log.Printf("[taskchan] 通道 %s 初始化到 %s 失败(已重试 3 次): %v", ch.Group, node, lastErr)
	return lastErr
}

// ResetBanned clears the banned-node set for the task's channel.
func (r *taskChanPool) ResetBanned(taskID int64) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if ch := r.byTask[taskID]; ch != nil {
		ch.Banned = make(map[string]bool)
	}
}

// PickNextNode chooses the least-used node that is neither banned nor the
// channel's current group. It increments the usage counter of the pick.
func (r *taskChanPool) PickNextNode(taskID int64, nodes []string) string {
	if r == nil || len(nodes) == 0 {
		return ""
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	ch := r.byTask[taskID]
	best := ""
	bestUse := -1
	for _, n := range nodes {
		if n == "" {
			continue
		}
		if ch != nil && (ch.Banned[n] || n == ch.Group) {
			continue
		}
		use := r.nodeUse[n]
		if best == "" || use < bestUse {
			best = n
			bestUse = use
		}
	}
	if best != "" {
		r.nodeUse[best]++
	}
	return best
}

// taskChanGroupsAndListeners builds the 128 selector groups and their local
// HTTP listeners for the generated mihomo config. Recovered from
// taskChanGroupsAndListeners @ 0x121df40: names are fmt.Sprintf("%s%03d",
// "TASK-", i) (TASK-000..TASK-127), each group exposes every exit and defaults
// to the first one, and each listener binds 127.0.0.1:25300+i.
func taskChanGroupsAndListeners(names []string) ([]any, []any) {
	groups := make([]any, 0, r2TaskChanCount)
	listeners := make([]any, 0, r2TaskChanCount)
	if len(names) == 0 {
		return groups, listeners
	}
	proxies := append([]string(nil), names...)
	for i := 0; i < r2TaskChanCount; i++ {
		taskName := fmt.Sprintf("TASK-%03d", i)
		groups = append(groups, map[string]any{
			"name":    taskName,
			"type":    "select",
			"proxies": append([]string(nil), proxies...),
			"default": proxies[0],
		})
		listeners = append(listeners, map[string]any{
			"name":   taskName,
			"type":   "http",
			"port":   r2TaskChanBasePort + i,
			"listen": "127.0.0.1",
			"proxy":  taskName,
		})
	}
	return groups, listeners
}
