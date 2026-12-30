package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/Autumn-27/artex/agent"
	"github.com/Autumn-27/artex/db"
	"github.com/Autumn-27/artex/guard"
	"github.com/Autumn-27/artex/intercept"
)

// openFreshCTFTestDB creates a brand-new PostgreSQL database (schema + builtin
// seeds via db.Open) so startup-order tests are not affected by the shared test
// DB's existing rows/settings.
func openFreshCTFTestDB(t *testing.T) *db.DB {
	t.Helper()
	dsn, _, err := db.DSN()
	if err != nil {
		t.Skipf("no database config (%v) — skipping", err)
	}
	u, err := url.Parse(dsn)
	if err != nil {
		t.Skipf("bad DSN (%v) — skipping", err)
	}
	name := fmt.Sprintf("artex_ctf_fresh_test_%d", time.Now().UnixNano())
	u.Path = "/" + name
	pg, err := db.Open(u.String())
	if err != nil {
		t.Skipf("cannot create fresh test db (%v) — skipping", err)
	}
	t.Cleanup(func() {
		pg.Close()
		dropFreshCTFTestDB(dsn, name)
	})
	return pg
}

func dropFreshCTFTestDB(baseDSN, name string) {
	u, err := url.Parse(baseDSN)
	if err != nil {
		return
	}
	u.Path = "/postgres"
	admin, err := sql.Open("pgx", u.String())
	if err != nil {
		return
	}
	defer admin.Close()
	_, _ = admin.Exec(`SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname=$1 AND pid <> pg_backend_pid()`, name)
	_, _ = admin.Exec(`DROP DATABASE IF EXISTS "` + strings.TrimSpace(name) + `"`)
}

// TestCTFFreshDBStartupOrderUnbindsPentestTools mirrors the server startup seed
// order on a brand-new DB: every seed/binding step runs first, then the guarded
// cutover runs last. CTF agents (worker/planner/mainagent) must end up with NONE
// of the pentest-only default bindings, while submit_flag/list_challenge_files
// stay bound.
func TestCTFFreshDBStartupOrderUnbindsPentestTools(t *testing.T) {
	pg := openFreshCTFTestDB(t)
	dir := t.TempDir()
	m := &Manager{
		pg: pg, dir: dir, assets: pg.Assets(), tasks: map[string]*Task{},
		interceptor: intercept.New(pg), egress: guard.NewEgressGuard(),
	}
	s := &Server{m: m, engine: NewEngine(m), dataDir: dir}

	oldAug := agent.ToolAugment
	oldResolve := agent.ToolResolve
	t.Cleanup(func() {
		agent.ToolAugment = oldAug
		agent.ToolResolve = oldResolve
	})

	// Session subsystem must be live so seedSessionTools actually seeds the real
	// session_*/generate_webshell rows (the legacy bug re-added mainagent there).
	s.ctx = context.Background()
	s.jwtKey = []byte("0123456789abcdef0123456789abcdef")
	s.initSessions()

	pentestKeys := []string{
		"list_sessions", "register_session", "session_exec", "session_eval",
		"session_read", "session_write", "session_recon", "generate_webshell",
		"tunnel_probe", "tunnel_deploy", "tunnel_list", "tunnel_teardown",
		"c2_exec", "c2_list_sessions", "c2_task_result",
		"add_credential", "list_credentials", "credential_reuse_plan",
		"reverse_listen", "stage_share",
		"traffic_search", "traffic_get", "traffic_blob", "vps_exec",
	}
	legacyAgents := json.RawMessage(`["worker","mainagent","planner"]`)

	// One full startup: every seed/binding step first, cutover last.
	startup := func() {
		wireTools(pg, nil)
		s.seedOrchestrationTools()
		s.seedStageShareTool()
		s.seedSessionTools()
		s.seedCredentialTools()
		for _, key := range []string{
			"tunnel_probe", "tunnel_deploy", "tunnel_list", "tunnel_teardown",
			"reverse_listen", "c2_exec", "c2_list_sessions", "c2_task_result",
		} {
			if err := pg.SeedTool(key, key, json.RawMessage(`{}`), legacyAgents); err != nil {
				t.Fatalf("seed %s: %v", key, err)
			}
		}
		s.seedOperationalToolBindings() // re-adds session tools to worker/mainagent/...
		s.cutoverCTFDefaultTools()      // v3 force + every-startup enforcement
	}
	assertNoCTFBindings := func(label string) {
		checked := 0
		for _, key := range pentestKeys {
			row, err := pg.GetTool(key)
			if err != nil {
				t.Fatalf("[%s] get tool %s: %v", label, key, err)
			}
			if row == nil {
				continue
			}
			checked++
			for _, ak := range []string{"worker", "planner", "mainagent"} {
				if contains(row.Agents, ak) {
					t.Fatalf("[%s] %s still default-bound to %s (agents=%v)", label, key, ak, row.Agents)
				}
			}
		}
		if checked == 0 {
			t.Fatalf("[%s] no pentest tools found to check", label)
		}
		// Explicit coverage for the bindings reported after restart.
		for _, key := range []string{"session_exec", "session_read", "session_write", "generate_webshell"} {
			row, err := pg.GetTool(key)
			if err != nil || row == nil {
				t.Fatalf("[%s] %s row missing: %v %v", label, key, row, err)
			}
			for _, ak := range []string{"worker", "planner", "mainagent"} {
				if contains(row.Agents, ak) {
					t.Fatalf("[%s] %s=%v still contains %s", label, key, row.Agents, ak)
				}
			}
		}
	}

	logAgents := func(label string) {
		for _, key := range []string{"session_exec", "session_read", "session_write", "generate_webshell"} {
			if row, err := pg.GetTool(key); err == nil && row != nil {
				t.Logf("[%s] %s agents=%v", label, key, row.Agents)
			}
		}
	}
	startup()
	if v, _, _ := pg.GetSetting("ctf_tool_default_cutover_v3"); v != "true" {
		t.Fatalf("cutover guard v3 not set: %q", v)
	}
	assertNoCTFBindings("startup#1")
	logAgents("startup#1")

	// Second consecutive startup: the legacy unconditional mainagent re-bind must
	// NOT resurrect after the v3 guard is already set.
	startup()
	assertNoCTFBindings("startup#2")
	logAgents("startup#2")

	// Manual opt-in recorded from the tool page survives the next startup.
	if err := recordCTFToolOptIn(pg, "session_exec", []string{"worker"}); err != nil {
		t.Fatal(err)
	}
	if err := pg.AddAgentToToolBinding("worker", []string{"session_exec"}); err != nil {
		t.Fatal(err)
	}
	startup()
	row, err := pg.GetTool("session_exec")
	if err != nil || row == nil {
		t.Fatalf("session_exec row missing: %v %v", row, err)
	}
	if !contains(row.Agents, "worker") {
		t.Fatalf("manual opt-in lost after restart: agents=%v", row.Agents)
	}
	if contains(row.Agents, "mainagent") || contains(row.Agents, "planner") {
		t.Fatalf("non-opted agents rebounded: agents=%v", row.Agents)
	}

	// CTF tools keep their intended bindings.
	sub, err := pg.GetTool("submit_flag")
	if err != nil || sub == nil {
		t.Fatalf("submit_flag row missing: %v %v", sub, err)
	}
	for _, ak := range []string{"worker", "planner", "mainagent"} {
		if !contains(sub.Agents, ak) {
			t.Fatalf("submit_flag agents=%v, want %s", sub.Agents, ak)
		}
	}
	list, err := pg.GetTool("list_challenge_files")
	if err != nil || list == nil {
		t.Fatalf("list_challenge_files row missing: %v %v", list, err)
	}
	if !contains(list.Agents, "worker") || !contains(list.Agents, "planner") {
		t.Fatalf("list_challenge_files agents=%v, want worker+planner", list.Agents)
	}
}
