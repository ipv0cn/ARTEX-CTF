package db

import (
	"fmt"
	"time"
)

// CommandRecord is a paired tool_use + tool_result from the activity table
// (any tool, not just Bash). Command holds the raw tool input (JSON).
type CommandRecord struct {
	ID        int64     `json:"id"`
	ExpID     int64     `json:"exploration_id"`
	Worker    string    `json:"worker"`
	Tool      string    `json:"tool"`
	Command   string    `json:"command"`
	Output    string    `json:"output"`
	IsError   bool      `json:"is_error"`
	CreatedAt time.Time `json:"created_at"`
}

// ToolResultJoin pairs a tool_use row (u) with its own result (r), and
// toolUseJoin a tool_result row (r) with its own call (u). Tool call ids come
// from the model provider and can repeat (some restart at call_0 in every
// conversation), so the id alone is not enough: the pair is also next to each
// other among the rows with that id of one worker in one exploration.
//
// The call normally comes first. One replayed from activity_outbox can be
// stored after its result, so the row on the other side counts too, unless that
// row already has its partner in normal order.
var (
	ToolResultJoin = toolPairJoin("u", "r", "tool_result", "tool_use", "> %s ORDER BY id", "< %s ORDER BY id DESC")
	toolUseJoin    = toolPairJoin("r", "u", "tool_use", "tool_result", "< %s ORDER BY id DESC", "> %s ORDER BY id")
)

func toolPairJoin(from, to, toKind, fromKind, normal, replayed string) string {
	near := func(cols, side, id string) string {
		return `(SELECT ` + cols + ` FROM activity
   WHERE exploration_id = ` + from + `.exploration_id AND tool_use_id = ` + from + `.tool_use_id
     AND worker IS NOT DISTINCT FROM ` + from + `.worker AND kind IN ('tool_use','tool_result')
     AND id ` + fmt.Sprintf(side, id) + ` LIMIT 1)`
	}
	return `JOIN LATERAL (
 SELECT * FROM (
  ` + near("1 AS side, id, kind, detail, summary, is_error", normal, from+".id") + `
  UNION ALL
  ` + near("2 AS side, id, kind, detail, summary, is_error", replayed, from+".id") + `
 ) p
 WHERE p.kind = '` + toKind + `'
   AND (p.side = 1 OR ` + near("kind", replayed, "p.id") + ` IS DISTINCT FROM '` + fromKind + `')
 ORDER BY p.side LIMIT 1
) ` + to + ` ON true`
}

// commandFilter builds the WHERE clause shared by the tool-execution list and
// its per-tool tally, so the summary always describes exactly the rows the table
// pages through. Returns the clause, its args, and the next placeholder index.
func commandFilter(expID *int64, q string) (string, []any, int) {
	where := `WHERE u.kind = 'tool_use'`
	args := []any{}
	argN := 1

	if expID != nil {
		where += fmt.Sprintf(` AND u.exploration_id = $%d`, argN)
		args = append(args, *expID)
		argN++
	}
	if q != "" {
		where += fmt.Sprintf(` AND (u.tool ILIKE $%d OR u.detail ILIKE $%d)`, argN, argN)
		args = append(args, likeContains(q))
		argN++
	}
	return where, args, argN
}

// ToolStat is one tool's execution tally for the usage summary.
type ToolStat struct {
	Tool   string `json:"tool"`
	Total  int    `json:"total"`
	Errors int    `json:"errors"`
}

// ToolStats counts executions grouped by tool under the same filters
// ListCommands takes. Unpaginated on purpose: the tally describes the whole
// filtered set, not the page currently on screen.
func (d *DB) ToolStats(expID *int64, q string) ([]ToolStat, error) {
	where, args, _ := commandFilter(expID, q)

	rows, err := d.Query(`
SELECT COALESCE(NULLIF(u.tool,''),'-') AS tool, COUNT(*) AS total,
       COUNT(*) FILTER (WHERE COALESCE(r.is_error,false)) AS errors
FROM activity u
LEFT `+ToolResultJoin+`
`+where+`
GROUP BY 1
ORDER BY total DESC, tool ASC`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []ToolStat{}
	for rows.Next() {
		var s ToolStat
		if err := rows.Scan(&s.Tool, &s.Total, &s.Errors); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// ListCommands returns tool executions (tool_use + paired tool_result) across all
// explorations, with optional filtering and pagination. Covers every tool, not
// just Bash; q matches the tool name or its input.
func (d *DB) ListCommands(expID *int64, q string, page, size int) ([]CommandRecord, int, error) {
	if size <= 0 {
		size = 50
	}
	if page < 0 {
		page = 0
	}
	offset := page * size

	where, args, argN := commandFilter(expID, q)

	// count
	var total int
	countQ := `SELECT COUNT(*) FROM activity u ` + where
	if err := d.QueryRow(countQ, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	// data query: join tool_use with its tool_result
	dataQ := `
SELECT u.id, u.exploration_id, COALESCE(u.worker,''), COALESCE(u.tool,''), COALESCE(u.detail,''),
       COALESCE(r.detail,''), COALESCE(r.is_error, false), u.created_at
FROM activity u
LEFT ` + ToolResultJoin + `
` + where + `
ORDER BY u.id DESC
LIMIT $` + fmt.Sprintf("%d", argN) + ` OFFSET $` + fmt.Sprintf("%d", argN+1)

	args = append(args, size, offset)
	rows, err := d.Query(dataQ, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	out := []CommandRecord{}
	for rows.Next() {
		var c CommandRecord
		if err := rows.Scan(&c.ID, &c.ExpID, &c.Worker, &c.Tool, &c.Command, &c.Output, &c.IsError, &c.CreatedAt); err != nil {
			return nil, 0, err
		}
		out = append(out, c)
	}
	return out, total, rows.Err()
}

// ModelTokenStat is one model's aggregated token usage for a task, summed from the
// llm_usage metering ledger (see db/llm_usage.go). Calls is the number of LLM calls
// that hit this model.
type ModelTokenStat struct {
	Model            string `json:"model"`
	Calls            int    `json:"calls"`
	InputTokens      int    `json:"input_tokens"`
	OutputTokens     int    `json:"output_tokens"`
	CacheReadTokens  int    `json:"cache_read_tokens"`
	CacheWriteTokens int    `json:"cache_write_tokens"`
}

func nullIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}
