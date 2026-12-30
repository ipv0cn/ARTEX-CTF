#!/usr/bin/env python3
"""End-to-end acceptance runner for the reconstructed ARTEX agent loop (H5).

Starts a deterministic mock LLM (mock_llm.py) and an isolated ARTEX instance
(fresh PG database, fresh data dir, -addr 127.0.0.1:8898, license bypass build),
then drives: login -> create task -> goal decomposition -> planner -> worker ->
Bash tool -> record_fact -> prove_goal -> task done, and verifies both API and
DB side effects (tasks/exploration_nodes/exploration_edges/activity/tool_usage).

Variants:
  --format anthropic|openai        wire protocol the mock serves
  --stream / --no-stream           response mode for the LLM profile
  --activation env|profile         configure the provider from env vars or via
                                   the /api/llm/profiles UI API

Usage examples:
  python3 -I run_e2e.py
  python3 -I run_e2e.py --no-stream
  python3 -I run_e2e.py --format openai --stream
  python3 -I run_e2e.py --activation profile --no-stream

Exit 0 = every check passed. Nonzero = a check failed; the report says which.
"""

import argparse
import json
import os
import shutil
import signal
import socket
import subprocess
import sys
import time
import urllib.error
import urllib.request

HERE = os.path.dirname(os.path.abspath(__file__))

DEFAULT_HOME = "/tmp/artex-h5"
DEFAULT_BIN = os.path.join(DEFAULT_HOME, "artex")
DEFAULT_ADDR = "127.0.0.1:8898"
DEFAULT_MOCK = "127.0.0.1:8899"
DEFAULT_PG = "postgres://postgres:Artex%232026@127.0.0.1:5432"
DEFAULT_DB = "artex_h5_test"
SKILL_DIR = "/home/xiaoliu/桌面/ARTEX/ARTEX-0.4.8-linux-x64/skills"
KB_DIR = "/home/xiaoliu/桌面/ARTEX/ARTEX-0.4.8-linux-x64/redteam"


class Check:
    def __init__(self):
        self.items = []

    def add(self, name, ok, detail=""):
        self.items.append({"check": name, "ok": bool(ok), "detail": detail})
        print(("PASS " if ok else "FAIL ") + name + ((" — " + detail) if detail else ""))
        return ok

    def ok(self):
        return all(i["ok"] for i in self.items)


def http(method, url, token=None, body=None, timeout=15):
    data = None
    headers = {}
    if body is not None:
        data = json.dumps(body).encode()
        headers["content-type"] = "application/json"
    if token:
        headers["authorization"] = "Bearer " + token
    req = urllib.request.Request(url, data=data, headers=headers, method=method)
    try:
        with urllib.request.urlopen(req, timeout=timeout) as r:
            raw = r.read()
            try:
                return r.status, json.loads(raw or b"{}")
            except json.JSONDecodeError:
                return r.status, raw.decode(errors="replace")
    except urllib.error.HTTPError as e:
        raw = e.read()
        try:
            return e.code, json.loads(raw or b"{}")
        except json.JSONDecodeError:
            return e.code, raw.decode(errors="replace")


def psql(dsn, sql, single=True):
    cmd = ["psql", dsn, "-tA", "-F", "\t", "-c", sql]
    p = subprocess.run(cmd, capture_output=True, text=True)
    if p.returncode != 0:
        raise RuntimeError("psql failed: %s\n%s" % (sql, p.stderr.strip()))
    out = p.stdout.strip("\n")
    return out if single else [line.split("\t") for line in out.splitlines()]


def psql_admin(pg, db, sql):
    cmd = ["psql", pg + "/postgres", "-v", "ON_ERROR_STOP=1", "-c", sql]
    p = subprocess.run(cmd, capture_output=True, text=True)
    if p.returncode != 0:
        raise RuntimeError(p.stderr.strip())


def reset_db(pg, db):
    psql_admin(pg, db, "SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname='%s'" % db)
    psql_admin(pg, db, 'DROP DATABASE IF EXISTS "%s"' % db)
    psql_admin(pg, db, 'CREATE DATABASE "%s"' % db)


def wait_health(addr, proc, timeout=30, path="/api/health"):
    url = "http://%s%s" % (addr, path)
    deadline = time.time() + timeout
    while time.time() < deadline:
        if proc.poll() is not None:
            return False
        try:
            st, _ = http("GET", url, timeout=2)
            if st == 200:
                return True
        except Exception:
            pass
        time.sleep(0.25)
    return False


def start_proc(cmd, log_path, env=None):
    log = open(log_path, "ab")
    return subprocess.Popen(cmd, stdout=log, stderr=subprocess.STDOUT, env=env), log


def stop_proc(proc):
    if proc is None or proc.poll() is not None:
        return
    proc.send_signal(signal.SIGTERM)
    try:
        proc.wait(timeout=8)
    except subprocess.TimeoutExpired:
        proc.kill()
        proc.wait(timeout=5)


def read_text(path):
    try:
        with open(path, "r", encoding="utf-8", errors="replace") as f:
            return f.read()
    except OSError:
        return ""


def port_in_use(addr):
    host, port = addr.rsplit(":", 1)
    s = socket.socket(socket.AF_INET, socket.SOCK_STREAM)
    s.settimeout(0.4)
    try:
        return s.connect_ex((host, int(port))) == 0
    finally:
        s.close()


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--home", default=DEFAULT_HOME)
    ap.add_argument("--binary", default=DEFAULT_BIN)
    ap.add_argument("--addr", default=DEFAULT_ADDR)
    ap.add_argument("--mock", default=DEFAULT_MOCK)
    ap.add_argument("--pg", default=DEFAULT_PG)
    ap.add_argument("--db", default=DEFAULT_DB)
    ap.add_argument("--format", choices=["anthropic", "openai"], default="anthropic")
    ap.add_argument("--stream", dest="stream", action="store_true", default=True)
    ap.add_argument("--no-stream", dest="stream", action="store_false")
    ap.add_argument("--activation", choices=["env", "profile"], default="env")
    ap.add_argument("--no-reset", action="store_true", help="reuse the existing database")
    ap.add_argument("--keep", action="store_true", help="leave mock/artex running on success")
    ap.add_argument("--timeout", type=int, default=60, help="seconds to wait for task done")
    ap.add_argument("--report", default="", help="optional JSON report path")
    args = ap.parse_args()

    home = os.path.abspath(args.home)
    data_dir = os.path.join(home, "data")
    mock_log = os.path.join(home, "mock.log")
    server_log = os.path.join(home, "server.log")
    checks = Check()
    mock_proc = app_proc = None
    report = {"args": vars(args), "checks": checks.items}

    port = args.addr.rsplit(":", 1)[1]
    mport = args.mock.rsplit(":", 1)[1]
    base_url = "http://" + args.mock
    tok = ""

    try:
        os.makedirs(home, exist_ok=True)
        if port_in_use(args.mock) or port_in_use(args.addr):
            raise RuntimeError("port already in use: %s or %s (stop the stale instance first)"
                               % (args.mock, args.addr))
        if not args.no_reset:
            reset_db(args.pg, args.db)
        # Always start from a clean local store: a stale transcript would make the
        # worker resume its previous conversation and skip the tool calls we assert.
        if os.path.isdir(data_dir):
            shutil.rmtree(data_dir, ignore_errors=True)
        os.makedirs(data_dir, exist_ok=True)
        open(mock_log, "w").close()
        open(server_log, "w").close()

        # --- mock LLM ---
        mock_proc, _ = start_proc(
            [sys.executable, "-I", os.path.join(HERE, "mock_llm.py"),
             "--port", mport, "--log", mock_log],
            os.path.join(home, "mock.stdout"),
        )
        checks.add("mock LLM starts", wait_health(args.mock, mock_proc, 10, path="/health"))

        # --- isolated ARTEX instance ---
        env = dict(os.environ)
        env.update({
            "ARTEX_CONFIG": os.path.join(home, "config.json"),
            "ARTEX_PG_DSN": args.pg + "/" + args.db + "?sslmode=disable",
            "ARTEX_SKILL_DIR": SKILL_DIR,
            "ARTEX_KB_DIR": KB_DIR,
            "ARTEX_GATE": "off",
        })
        for k in ("ARTEX_LLM_PROVIDER", "ARTEX_LLM_BASE_URL", "ARTEX_LLM_MODEL",
                  "ARTEX_LLM_STREAM", "ANTHROPIC_API_KEY", "OPENAI_API_KEY"):
            env.pop(k, None)
        if args.activation == "env":
            if args.format == "anthropic":
                env["ARTEX_LLM_PROVIDER"] = "anthropic"
                env["ANTHROPIC_API_KEY"] = "mock-key"
            else:
                env["ARTEX_LLM_PROVIDER"] = "openai"
                env["OPENAI_API_KEY"] = "mock-key"
            env["ARTEX_LLM_BASE_URL"] = base_url
            env["ARTEX_LLM_MODEL"] = "mock-model"
            env["ARTEX_LLM_STREAM"] = "true" if args.stream else "false"

        app_proc, _ = start_proc(
            [args.binary, "-addr", args.addr, "-data", data_dir, "-proxy", ""],
            server_log, env=env,
        )
        checks.add("ARTEX starts (license bypass, empty DB -> schema)",
                   wait_health(args.addr, app_proc, 40),
                   "log: " + server_log)

        # --- auth ---
        st, body = http("GET", "http://%s/api/auth/status" % args.addr)
        checks.add("GET /api/auth/status 200", st == 200, str(body)[:160])
        st, body = http("POST", "http://%s/api/auth/init" % args.addr, body={"password": "testpass123"})
        checks.add("POST /api/auth/init", st == 200, str(body)[:160])
        st, body = http("POST", "http://%s/api/auth/login" % args.addr,
                        body={"username": "ARTEX", "password": "testpass123"})
        tok = body.get("token", "") if isinstance(body, dict) else ""
        checks.add("POST /api/auth/login", st == 200 and bool(tok), "token_len=%d" % len(tok))
        if not tok:
            raise RuntimeError("login failed: %s" % body)

        # --- provider via UI profile API (exercise ConfigFrom + provider cache) ---
        if args.activation == "profile":
            prof = {
                "name": "e2e-mock", "format": args.format, "model": "mock-model",
                "base_url": base_url, "api_key": "mock-key",
                "streaming": args.stream, "context_window_k": 64,
            }
            st, body = http("POST", "http://%s/api/llm/profiles" % args.addr, token=tok, body=prof)
            pid = body.get("id") if isinstance(body, dict) else None
            checks.add("POST /api/llm/profiles", st == 200 and pid, str(body)[:160])
            st, body = http("POST", "http://%s/api/llm/profiles/active" % args.addr, token=tok,
                            body={"id": pid})
            checks.add("POST /api/llm/profiles/active", st == 200, str(body)[:160])
            st, body = http("GET", "http://%s/api/llm" % args.addr, token=tok)
            checks.add("engine reports provider configured",
                       st == 200 and body.get("configured"), str(body)[:200])

        # --- create task ---
        task = {
            "name": "H5 E2E 链路",
            "description": "受控本地实例：验证 planner/worker/tool/fact 全链路",
            "goal": "确认受控实例可执行 echo 与工作目录读写，并把观察结论写入探索图",
            "worker_count": 1,
            "plan_heartbeat_seconds": 600,
            "timeout_seconds": 300,
        }
        st, body = http("POST", "http://%s/api/tasks" % args.addr, token=tok, body=task)
        task_id = str(body.get("id")) if isinstance(body, dict) else ""
        checks.add("POST /api/tasks -> 201", st == 201 and task_id, str(body)[:200])
        if not task_id:
            raise RuntimeError("task create failed: %s" % body)
        report["task_id"] = task_id

        # --- wait for the chain to settle ---
        status = ""
        deadline = time.time() + args.timeout
        while time.time() < deadline:
            st, body = http("GET", "http://%s/api/tasks" % args.addr, token=tok)
            status = body["tasks"][0]["status"] if isinstance(body, dict) and body.get("tasks") else ""
            if status == "done":
                break
            time.sleep(0.5)
        checks.add("task reaches status=done", status == "done", "final status=%r" % status)

        # --- mock traffic: every expected phase was exercised ---
        mock_text = read_text(mock_log)
        for phase, label in [
            ("-> set_goals", "goal decomposition (set_goals)"),
            ("-> add_intent", "planner emitted an intent (add_intent)"),
            ("-> Bash", "worker ran the Bash tool"),
            ("-> record_fact", "worker wrote a fact (record_fact)"),
            ("-> prove_goal", "planner proved the goal (prove_goal)"),
        ]:
            checks.add("LLM chain used " + label, phase in mock_text, "")

        # --- DB side effects ---
        dsn = args.pg + "/" + args.db + "?sslmode=disable"
        db_status = psql(dsn, "select status from tasks where id=%s" % task_id)
        checks.add("DB tasks.status=done", db_status == "done", db_status)
        completed = psql(dsn, "select coalesce(completed_at::text,'') from tasks where id=%s" % task_id)
        checks.add("DB tasks.completed_at set", bool(completed), completed)

        kinds = psql(dsn, "select kind||'='||state from exploration_nodes where exploration_id="
                          "(select exploration_id from tasks where id=%s) order by id" % task_id, single=False)
        flat = [r[0] for r in kinds if r]
        checks.add("DB has goal met node", "goal=met" in flat, ",".join(flat))
        checks.add("DB has done intent", "intent=done" in flat, ",".join(flat))
        checks.add("DB has confirmed fact", "fact=confirmed" in flat, ",".join(flat))

        edges = psql(dsn, "select rel from exploration_edges where exploration_id="
                         "(select exploration_id from tasks where id=%s)" % task_id, single=False)
        rels = [r[0] for r in edges if r]
        checks.add("DB intent -> fact yields edge", "yields" in rels, ",".join(rels))
        checks.add("DB fact proves goal edge", "proves" in rels, ",".join(rels))

        usage = psql(dsn, "select tool_key from tool_usage where task_id=%s order by id" % task_id,
                     single=False)
        tools_used = [r[0] for r in usage if r]
        checks.add("DB tool_usage records the tool calls",
                   all(t in tools_used for t in ("add_intent", "record_fact", "prove_goal")),
                   ",".join(tools_used))

        acts = psql(dsn, "select worker||':'||kind from activity where exploration_id="
                        "(select exploration_id from tasks where id=%s) order by id" % task_id, single=False)
        act = [r[0] for r in acts if r]
        checks.add("DB activity shows planner->worker->planner",
                   any(a.startswith("work#") and ":tool_use" in a for a in act)
                   and any(a.startswith("planner") for a in act),
                   "rows=%d" % len(act))

        # --- workspace file written by the worker's Bash command ---
        iid = psql(dsn, "select id from exploration_nodes where exploration_id="
                        "(select exploration_id from tasks where id=%s) and kind='intent' order by id limit 1"
                        % task_id)
        workspace = ""
        if iid:
            workspace = os.path.join(data_dir, "tasks", task_id, "i" + iid, "e2e_ws.txt")
        checks.add("worker workspace file written and readable",
                   bool(workspace) and "workspace-write-ok" in read_text(workspace),
                   workspace)

        # --- planner transcript / llm records persisted ---
        transcripts = os.path.join(data_dir, "transcripts")
        files = os.listdir(transcripts) if os.path.isdir(transcripts) else []
        checks.add("planner+worker transcripts persisted",
                   any("planner" in f for f in files) and any("worker" in f for f in files),
                   ",".join(sorted(files)))

        report["db"] = {
            "kinds": flat, "edges": rels, "tool_usage": tools_used,
            "activity_rows": len(act), "transcripts": files,
        }
        report["mock_log"] = mock_text.splitlines()
        report["ok"] = checks.ok()
    except Exception as e:  # noqa: BLE001
        checks.add("runner completed without exception", False, repr(e))
        report["ok"] = False
        report["error"] = repr(e)
    finally:
        if not args.keep:
            stop_proc(app_proc)
            stop_proc(mock_proc)
        if args.report:
            with open(args.report, "w", encoding="utf-8") as f:
                json.dump(report, f, ensure_ascii=False, indent=2)

    passed = sum(1 for i in checks.items if i["ok"])
    print("\n== %d/%d checks passed ==" % (passed, len(checks.items)))
    return 0 if checks.ok() else 1


if __name__ == "__main__":
    sys.exit(main())
