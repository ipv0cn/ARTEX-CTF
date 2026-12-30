package db

// 0.4.8 exploration 新增：目标达成标记/通知、主会话分段删除、活跃意图计数，
// 以及目标标题渲染。
// 证据:
//   db.(*ExplorationStore).MarkGoalMet     (0xcb3de0)
//   db.(*ExplorationStore).pushGoalAchieved(0xcb3f00)
//   db.(*ExplorationStore).DeleteMainSession(0xcc2260)
//   db.(*ExplorationStore).CountActiveIntents(0xcc5320)
//   db.goalNodeTitle                       (0xcc5520)

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/Autumn-27/artex/notify"
)

// MarkGoalMet 把目标节点置为 met；首次进入 met 时触发 goal_achieved 通知。
// 非 goal 节点（或已不存在）仍会执行一次 SetNodeState，与 0.4.8 一致。
func (s *ExplorationStore) MarkGoalMet(goalID int64) error {
	n, err := s.GetNode(goalID)
	if err != nil {
		return err
	}
	if n != nil && n.Kind == "goal" {
		prev := n.State
		if err := s.SetNodeState(goalID, "met"); err != nil {
			return err
		}
		if prev != "met" {
			s.pushGoalAchieved(n)
		}
		return nil
	}
	return s.SetNodeState(goalID, "met")
}

// pushGoalAchieved 记录目标达成事件。它是尽力而为的副作用：查询/写入失败只
// 记日志，不阻断调用方（0.4.8 中该函数无返回值）。
func (s *ExplorationStore) pushGoalAchieved(goal *Node) {
	if s == nil || s.db == nil || goal == nil {
		return
	}
	var taskID int64
	var taskName string
	// 0.4.8 SQL (0x13a2fbd, len 0x67)
	_ = s.db.QueryRow(`SELECT id, COALESCE(NULLIF(TRIM(name),''), COALESCE(description,'')) FROM tasks WHERE exploration_id=$1`, s.expID).
		Scan(&taskID, &taskName)
	if taskID == 0 {
		return
	}
	var goalsTotal, goalsMet int
	// 0.4.8 SQL (0x13a6155, len 0x71)
	_ = s.db.QueryRow(`SELECT count(*), count(*) FILTER (WHERE state='met')
		FROM exploration_nodes WHERE exploration_id=$1 AND kind=$2`, s.expID, "goal").
		Scan(&goalsTotal, &goalsMet)

	name := strings.TrimSpace(taskName)
	if r := []rune(name); len(r) > 40 {
		name = string(r[:40]) + "…"
	}
	if name == "" {
		name = fmt.Sprintf("任务 #%d", taskID)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()

	// 快照字段与 0.4.8 的静态模板一致：Kind/TaskID/TaskName/GoalName/
	// GoalIndex/GoalTotal 有值，其余为零值。
	snap := notify.Snapshot{
		Kind:      "goal_achieved",
		TaskID:    taskID,
		TaskName:  name,
		GoalName:  goalNodeTitle(goal),
		GoalIndex: goalsMet,
		GoalTotal: goalsTotal,
	}
	if _, err := s.db.AddNotificationEvent(ctx, "goal_achieved", 0, snap); err != nil {
		log.Printf("[notify] 目标达成事件写入失败 task=%d goal=%d: %v", taskID, goal.ID, err)
	}
}

// DeleteMainSession 删除新建的 main-agent 会话分段（seq>0）及其活动记录；
// seq 0 是原始会话，不可删除。
func (s *ExplorationStore) DeleteMainSession(seq int) error {
	if seq <= 0 {
		return errors.New("只能删除新建的会话分段（seq>0）")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`
DELETE FROM activity
WHERE exploration_id=$1 AND worker='mainagent' AND COALESCE(main_seg,0)=$2`, s.expID, seq); err != nil {
		return fmt.Errorf("删除会话记录: %w", err)
	}
	if _, err := tx.Exec(`DELETE FROM main_sessions WHERE exploration_id=$1 AND seq=$2`, s.expID, seq); err != nil {
		return fmt.Errorf("删除会话分段: %w", err)
	}
	return tx.Commit()
}

// CountActiveIntents 返回 open/running/blocked/paused 意图数及其中 blocked 数。
func (s *ExplorationStore) CountActiveIntents() (active, blocked int, err error) {
	err = s.db.QueryRow(`
SELECT COUNT(*),
       COUNT(*) FILTER (WHERE state='blocked')
FROM exploration_nodes
WHERE exploration_id=$1 AND kind='intent'
  AND state IN ('open','running','blocked','paused')`, s.expID).Scan(&active, &blocked)
	return
}

// goalNodeTitle 从目标节点 JSON payload 的 text/summary/title 中取首个非空值，
// 超过 60 个字符截断并追加省略号；都没有时退回 “目标 #<id>”。
func goalNodeTitle(n *Node) string {
	if n == nil {
		return ""
	}
	var payload struct {
		Text    string `json:"text"`
		Summary string `json:"summary"`
		Title   string `json:"title"`
	}
	if len(n.Payload) > 0 {
		_ = json.Unmarshal(n.Payload, &payload)
	}
	for _, raw := range []string{payload.Text, payload.Summary, payload.Title} {
		s := strings.TrimSpace(raw)
		if s == "" {
			continue
		}
		if r := []rune(s); len(r) > 60 {
			return string(r[:60]) + "…"
		}
		return s
	}
	return fmt.Sprintf("目标 #%d", n.ID)
}
