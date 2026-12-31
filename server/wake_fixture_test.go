package server

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Autumn-27/artex/db"
	"github.com/Autumn-27/artex/guard"
)

// banDB answers the few statements the engine scheduling code runs, so that
// the worker wake tests need no PostgreSQL. Target bans (traffic/target_ban.go)
// were removed with the noise/throttle tier; the fixture keeps the fake database
// and engine so the wake tests stay deterministic.
type banDB struct {
	mu        sync.Mutex
	intents   []*db.Node
	later     map[int64]bool // scheduled intents
	failClaim map[int64]bool // intents whose ClaimIntentToken fails
	scope     []db.TaskScope
	scopeErr  error
	assets    map[int64]string // id -> url
	paused    bool
	pauseErr  error
	summaries []string // activity
	attempts  int      // ClaimNextReadyIntent calls
	waits     int      // NextIntentDue calls
	since     float64  // the longest look a NextIntentDue call allowed for, in seconds
	onAttempt func()   // runs inside the next ClaimNextReadyIntent call
}

func (d *banDB) Connect(context.Context) (driver.Conn, error) { return &banConn{d}, nil }
func (d *banDB) Driver() driver.Driver                        { return nil }

type banConn struct{ d *banDB }

func (*banConn) Prepare(string) (driver.Stmt, error) { return nil, errors.New("not supported") }
func (*banConn) Close() error                        { return nil }
func (*banConn) Begin() (driver.Tx, error)           { return nil, errors.New("not supported") }

func (c *banConn) ExecContext(_ context.Context, q string, args []driver.NamedValue) (driver.Result, error) {
	c.d.mu.Lock()
	defer c.d.mu.Unlock()
	if strings.Contains(q, "UPDATE exploration_nodes SET state='running'") {
		for _, in := range c.d.intents {
			if in.ID == args[1].Value.(int64) && in.State == "open" {
				if c.d.failClaim[in.ID] {
					return driver.RowsAffected(0), nil
				}
				in.State = "running"
				return driver.RowsAffected(1), nil
			}
		}
	}
	return driver.RowsAffected(0), nil
}

func (c *banConn) QueryContext(_ context.Context, q string, args []driver.NamedValue) (driver.Rows, error) {
	c.d.mu.Lock()
	defer c.d.mu.Unlock()
	var out [][]driver.Value
	switch {
	case strings.Contains(q, "SKIP LOCKED"): // ClaimNextReadyIntent
		c.d.attempts++
		if c.d.onAttempt != nil {
			c.d.onAttempt()
			c.d.onAttempt = nil
		}
		for _, in := range c.d.intents {
			if in.State == "open" && !c.d.later[in.ID] && !c.d.failClaim[in.ID] {
				in.State = "running"
				out = append(out, []driver.Value{in.ID, "intent", []byte(in.Payload), int64(in.Priority), in.State, "", args[1].Value, "", "", time.Time{}})
				break
			}
		}
	case strings.Contains(q, "SELECT COALESCE(min("): // NextIntentDue: nothing is scheduled
		c.d.waits++
		c.d.since = max(c.d.since, args[1].Value.(float64))
		out = [][]driver.Value{{args[2].Value}}
	case strings.Contains(q, "kind='intent' AND state='open'") && strings.Contains(q, "LIMIT $2"):
		limit := args[1].Value.(int64)
		for _, in := range c.d.intents {
			if in.State != "open" || strings.Contains(q, "not_before") && c.d.later[in.ID] || int64(len(out)) >= limit {
				continue
			}
			out = append(out, []driver.Value{in.ID, "intent", []byte(in.Payload), int64(in.Priority), in.State, "", "", "", "", time.Time{}})
		}
	case strings.Contains(q, "kind='intent' AND state='open'") && strings.Contains(q, "LIMIT $4"):
		afterPriority := int(args[1].Value.(int64))
		afterID := args[2].Value.(int64)
		limit := args[3].Value.(int64)
		for _, in := range c.d.intents {
			if in.State != "open" || strings.Contains(q, "not_before") && c.d.later[in.ID] || int64(len(out)) >= limit {
				continue
			}
			if in.Priority > afterPriority || (in.Priority == afterPriority && in.ID <= afterID) {
				continue
			}
			out = append(out, []driver.Value{in.ID, "intent", []byte(in.Payload), int64(in.Priority), in.State, "", "", "", "", time.Time{}})
		}
	case strings.Contains(q, "FROM task_scope ts"):
		if c.d.scopeErr != nil {
			return nil, c.d.scopeErr
		}
		for _, r := range c.d.scope {
			out = append(out, []driver.Value{int64(1), r.Kind, r.Domain, r.Net, r.Value, int64(r.Port), r.Source, r.Reason, r.Expanded, r.ApprovedByOperator})
		}
	case strings.Contains(q, "FROM assets WHERE id IN"):
		for _, a := range args {
			row := make([]driver.Value, 32)
			for i := range row {
				row[i] = ""
			}
			row[0], row[2], row[8], row[23], row[24] = a.Value, nil, nil, nil, nil
			for _, i := range []int{3, 10, 11, 13, 26, 27, 29} {
				row[i] = []byte("[]")
			}
			row[19], row[30] = c.d.assets[a.Value.(int64)], []byte("{}")
			out = append(out, row)
		}
	case strings.Contains(q, "SET paused=true"):
		if c.d.pauseErr != nil {
			return nil, c.d.pauseErr
		}
		c.d.paused = true
		out = [][]driver.Value{{""}}
	case strings.Contains(q, "paused=false") && strings.Contains(q, "RETURNING queued_at, queue_mode"):
		c.d.paused = false
		out = [][]driver.Value{{nil, "", nil, nil, nil}}
	case strings.Contains(q, "INSERT INTO activity("):
		c.d.summaries = append(c.d.summaries, fmt.Sprint(args[7].Value))
		out = [][]driver.Value{{int64(len(c.d.summaries))}}
	case strings.Contains(q, "FROM tasks WHERE exploration_id=$1") && strings.HasPrefix(q, "SELECT status,paused"):
		out = [][]driver.Value{{"running", c.d.paused, false, false, nil}}
	case strings.HasPrefix(q, "SELECT EXISTS(SELECT 1 FROM exploration_nodes") && strings.Contains(q, "kind='goal'"):
		out = [][]driver.Value{{true}}
	case strings.Contains(q, "count(*) FILTER(WHERE kind='goal'"): // PlanningSnapshot
		out = [][]driver.Value{{int64(1), int64(1), int64(0), int64(0), "f"}}
	}
	return &banRows{out}, nil
}

type banRows struct{ data [][]driver.Value }

func (r *banRows) Columns() []string {
	if len(r.data) == 0 {
		return []string{"none"}
	}
	return make([]string, len(r.data[0]))
}
func (*banRows) Close() error { return nil }
func (r *banRows) Next(dest []driver.Value) error {
	if len(r.data) == 0 {
		return io.EOF
	}
	copy(dest, r.data[0])
	r.data = r.data[1:]
	return nil
}

type banFixture struct {
	t    *testing.T
	d    *banDB
	e    *Engine
	task *Task
}

func newBanFixture(t *testing.T, goal string) *banFixture {
	t.Helper()
	d := &banDB{later: map[int64]bool{}, failClaim: map[int64]bool{}, assets: map[int64]string{}}
	raw := sql.OpenDB(d)
	pg := &db.DB{DB: raw}
	task := newTestTaskHandle("7", "running")
	task.Goal, task.Store, task.notify, task.TargetGuard = goal, pg.Exploration(1), make(chan struct{}, 1), guard.New()
	m := &Manager{pg: pg, assets: pg.Assets(), tasks: map[string]*Task{"7": task}, dir: t.TempDir()}
	e := NewEngine(m)
	e.localCleanup = func(string, ExecPrivilege) error { return nil }
	t.Cleanup(func() { raw.Close() })
	return &banFixture{t: t, d: d, e: e, task: task}
}

// intent adds an open intent. Lists are ordered as the database orders them.
func (f *banFixture) intent(id int64, priority int, summary string, assets ...int64) *db.Node {
	p, _ := json.Marshal(map[string]any{"summary": summary, "asset_ids": assets})
	in := &db.Node{ID: id, Kind: "intent", State: "open", Priority: priority, Payload: p}
	f.d.mu.Lock()
	defer f.d.mu.Unlock()
	f.d.intents = append(f.d.intents, in)
	slices.SortStableFunc(f.d.intents, func(a, b *db.Node) int {
		if a.Priority != b.Priority {
			return b.Priority - a.Priority
		}
		if a.ID < b.ID {
			return -1
		}
		if a.ID > b.ID {
			return 1
		}
		return 0
	})
	return in
}

const (
	banApp = "https://app.example.test"
	banAPI = "https://api.example.test"
)
