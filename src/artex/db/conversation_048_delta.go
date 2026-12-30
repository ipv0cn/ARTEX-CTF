package db

// 0.4.8 会话入口新增：在任务内绑定 webshell 的会话。
// 证据: db.(*DB).CreateWebShellConversationInTask (0xca3e40)、
// db.(*DB).FindWebShellTaskConversation (0xca3ec0)，SQL 常量 0x13bd5fc。

import (
	"database/sql"
	"errors"
)

// CreateWebShellConversationInTask 同时绑定 webshell 会话与任务。
func (d *DB) CreateWebShellConversationInTask(agentKey, title string, webshellSessionID, taskID int64) (*Conversation, error) {
	return d.createConversation(agentKey, title, nil, taskID, webshellSessionID, 0)
}

// FindWebShellTaskConversation 查找某 agent 在指定 task 下为某 webshell 会话
// 打开的最新一条对话；不存在时返回 (nil, nil)。ids 非正时直接返回 (nil, nil)。
func (d *DB) FindWebShellTaskConversation(agentKey string, webshellSessionID, taskID int64) (*Conversation, error) {
	if webshellSessionID <= 0 || taskID <= 0 {
		return nil, nil
	}
	c, err := scanConv(d.QueryRow(`
SELECT id, agent_key, title, task_id, webshell_session_id, c2_session_id, llm_profile_id, pinned_at, created_at, updated_at
FROM conversations
WHERE agent_key = $1 AND webshell_session_id = $2 AND task_id = $3
ORDER BY id DESC
LIMIT 1`, agentKey, webshellSessionID, taskID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &c, nil
}
