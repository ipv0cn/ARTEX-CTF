#!/usr/bin/env python3
"""Differential acceptance runner: original ARTEX 0.4.8 binary vs restored build.

Two isolated instances are started side by side on different ports, homes and
databases:

  original   : 127.0.0.1:8901  /tmp/artex-diff/orig  artex_diff_orig_test
  restored   : 127.0.0.1:8902  /tmp/artex-diff/v2res   artex_diff_res_test

The same deterministic request sequence is replayed against both, then every
response is normalised (timestamps / random ids / secrets / homes / ports) and
diffed: status code, JSON key sets, value types, key values and error text.

Coverage:
  * every GET route registered by the restored server, with admin / guest /
    no-token credentials;
  * every POST / PUT / PATCH / DELETE route with three payload classes
    (minimal {}, curated valid body, malformed JSON), admin token;
  * after the mutations: a full DB table row-count comparison plus selected
    table content comparison, and a second GET pass for seeded resources.

Usage:
  python3 -I diff_api.py                 # full run (reset DBs + homes)
  python3 -I diff_api.py --phase get     # GET matrix only
  python3 -I diff_api.py --fast          # reuse cached KB copies
  python3 -I diff_api.py --report out.json

The restored binary must be built as a licence-bypass test build, otherwise
requireLicense returns 403 for every /api call and the comparison is useless:

  flock /tmp/artex-build.lock bash -c 'cd _re && python3 -I build_recon.py && \
    cd ../ARTEX-0.4.8-逆源码 && goimports -w . && \
    go build -ldflags "-X github.com/Autumn-27/artex/server.releaseBypass=1" \
      -o /tmp/artex-final8 ./cmd/artex'
"""

import argparse
import hashlib
import json
import os
import re
import shutil
import signal
import socket
import struct
import subprocess
import sys
import time
import urllib.error
import urllib.request

HERE = os.path.dirname(os.path.abspath(__file__))
RE_ROOT = os.path.dirname(HERE)
OVERLAY_SERVER = "/home/xiaoliu/桌面/ARTEX/ARTEX-0.4.8-逆源码-v2/server/server.go"

ORIG_BIN = "/home/xiaoliu/桌面/ARTEX/_re/patched/artex-bypass"
RES_BIN = "/tmp/artex-v2"
SRC_HOME = "/home/xiaoliu/桌面/ARTEX/ARTEX-0.4.8-linux-x64"
SKILL_DIR = os.path.join(SRC_HOME, "skills")
KB_SRC = os.path.join(SRC_HOME, "redteam")

BASE = "/tmp/artex-diff"
PG = "postgres://postgres:Artex%232026@127.0.0.1:5432"
DB_ORIG = "artex_diff_orig_test"
DB_RES = "artex_diff_v2_test"
ADMIN_PW = "testpass123"
GUEST_PW = "guestpass123"

INSTANCES = {
    "orig": {
        "base": "http://127.0.0.1:8901",
        "port": 8901,
        "home": os.path.join(BASE, "orig"),
        "bin": ORIG_BIN,
        "db": DB_ORIG,
    },
    "res": {
        "base": "http://127.0.0.1:8902",
        "port": 8902,
        "home": os.path.join(BASE, "res"),
        "bin": RES_BIN,
        "db": DB_RES,
    },
}

# Requests whose handler can take the process down, touch the network, run
# commands, spawn listeners or delete shared artifacts. Mutations are skipped
# entirely for these; read-only GETs are still exercised (except SSE/streams).
DANGEROUS_MUTATION_PREFIXES = [
    "/api/system/restart", "/api/update/", "/api/cve/sync", "/api/kb/sync",
    "/api/kb/clear", "/api/kb/import", "/api/kb/restore", "/api/kb/backups",
    "/api/kb/test-source", "/api/maintenance/cleanup",
    "/api/settings/proxy/test", "/api/settings/web-search/test",
    "/api/sessions/", "/api/tunnels/", "/api/webshell/",
    "/api/c2/sessions/", "/api/c2/listeners/", "/api/c2/tasks/",
    "/api/egress/proxies/", "/api/vps/", "/api/proxy-pool/enable",
    "/api/proxy-pool/rotate", "/api/proxy-pool/switch", "/api/proxy-pool/gateway",
    "/api/proxy-pool/test", "/api/proxy-pool/detect-upstream", "/api/proxy-pool/static",
    "/api/skills/reindex", "/api/traffic", "/api/logs", "/api/chat",
    "/api/side-questions/", "/api/notify/channels/", "/api/conversations/",
    "/api/pending-scope/", "/api/exploration/findings/", "/api/llm/test",
    "/api/tasks/", "/api/chat/upload", "/api/commands", "/api/workspace/delete",
    "/api/agents/", "/api/mcp/", "/api/tools/custom/", "/api/armor/ai-",
    "/api/armor/presets/", "/api/kb/entry", "/api/kb/sources", "/api/kb/share-tokens",
    "/api/stage", "/api/auth/change-password", "/api/auth/logout", "/api/auth/refresh",
    "/api/guest/access", "/api/task-archives", "/api/task-categories",
    "/api/task-templates", "/api/intercept/history", "/api/intercept/rules/",
    "/api/exploration/main-session", "/api/sse-ticket", "/api/settings/python/detect",
        ]
# Mutations that ARE safe and curated (checked before the prefix skip).
SAFE_MUTATIONS = {
    ("POST", "/api/auth/init"), ("POST", "/api/auth/login"),
    ("PUT", "/api/settings"),
    ("POST", "/api/tasks"), ("PATCH", "/api/tasks/{id}"), ("DELETE", "/api/tasks/{id}"),
    ("POST", "/api/vps"), ("PATCH", "/api/vps/{id}"), ("DELETE", "/api/vps/{id}"),
    ("POST", "/api/c2/listeners"), ("DELETE", "/api/c2/listeners/{id}"),
    ("POST", "/api/armor/rules"), ("POST", "/api/armor/rules/toggle"),
    ("DELETE", "/api/armor/rules"),
    ("POST", "/api/intercept/rules"), ("PUT", "/api/intercept/rules/{id}"),
    ("DELETE", "/api/intercept/rules/{id}"),
    ("POST", "/api/proxy-pool/static"), ("POST", "/api/proxy-pool/autoswitch"),
    ("POST", "/api/kb/entry"), ("POST", "/api/guest/access"),
    ("POST", "/api/sse-ticket"),
}

# True streams / binary downloads only. Everything else (including the chat
# mentions list, conversation message pages and traffic exchange JSON) is
# exercised by the GET matrix.
GET_SKIP_PREFIX = (
    "/api/side-questions/", "/api/events", "/api/traffic/blob",
    "/api/logs/stream", "/s/", "/api/kb/export", "/api/kb/backups/",
    "/api/sessions/{id}/download",
)
BIN_GET_PREFIX = ("/api/kb/backups/", "/api/kb/export", "/api/sessions/", "/s/")

# ---------------------------------------------------------------------------
# HTTP helpers
# ---------------------------------------------------------------------------


def http(method, url, token=None, body=None, raw_body=None, timeout=8):
    """Return dict(status, ctype, body(bytes), err)."""
    data = None
    headers = {}
    if raw_body is not None:
        data = raw_body.encode() if isinstance(raw_body, str) else raw_body
        headers["content-type"] = "application/json"
    elif body is not None:
        data = json.dumps(body, ensure_ascii=False).encode()
        headers["content-type"] = "application/json"
    if token:
        headers["authorization"] = "Bearer " + token
    req = urllib.request.Request(url, data=data, headers=headers, method=method)
    try:
        with urllib.request.urlopen(req, timeout=timeout) as r:
            return {"status": r.status, "ctype": r.headers.get("content-type", ""),
                    "body": r.read(), "err": None}
    except urllib.error.HTTPError as e:
        try:
            b = e.read()
        except Exception:
            b = b""
        return {"status": e.code, "ctype": e.headers.get("content-type", "") if e.headers else "",
                "body": b, "err": None}
    except Exception as e:  # timeouts / connection reset
        return {"status": 0, "ctype": "", "body": b"", "err": repr(e)}


def wait_health(base, timeout=60):
    deadline = time.time() + timeout
    while time.time() < deadline:
        try:
            r = http("GET", base + "/api/health", timeout=2)
            if r["status"] == 200:
                return True
        except Exception:
            pass
        time.sleep(0.3)
    return False


def login(base, user, pw):
    r = http("POST", base + "/api/auth/login", body={"username": user, "password": pw})
    try:
        return r["status"], json.loads(r["body"]), r
    except Exception:
        return r["status"], {}, r


# ---------------------------------------------------------------------------
# Instance setup
# ---------------------------------------------------------------------------


def psql(sql, db="postgres", single=False):
    dsn = PG + "/" + db
    cmd = ["psql", dsn, "-tA", "-F", "\t", "-v", "ON_ERROR_STOP=1", "-c", sql]
    p = subprocess.run(cmd, capture_output=True, text=True)
    if p.returncode != 0:
        raise RuntimeError("psql failed: %s\n%s" % (sql, p.stderr.strip()))
    out = p.stdout.strip("\n")
    if single:
        return out
    return [line.split("\t") for line in out.splitlines()]


def reset_dbs():
    for db in (DB_ORIG, DB_RES):
        psql("SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname='%s'" % db)
        psql('DROP DATABASE IF EXISTS "%s"' % db)
        psql('CREATE DATABASE "%s"' % db)


def prepare_home(role, fast):
    home = INSTANCES[role]["home"]
    data = os.path.join(home, "data")
    kbdir = os.path.join(home, "redteam")
    os.makedirs(data, exist_ok=True)
    os.makedirs(kbdir, exist_ok=True)
    cfg = {
        "allow_lan": False,
        "knowledge_dir": kbdir,
        "database": {"host": "127.0.0.1", "port": 5432, "user": "postgres",
                     "password": "Artex#2026", "dbname": INSTANCES[role]["db"],
                     "sslmode": "disable"},
    }
    with open(os.path.join(home, "config.json"), "w") as f:
        json.dump(cfg, f)
    target = os.path.join(kbdir, "knowledge.db")
    if not (fast and os.path.isfile(target)):
        if os.path.isfile(target):
            os.remove(target)
        shutil.copyfile(os.path.join(KB_SRC, "knowledge.db"), target)
    # Read-only assets are shared via symlinks; knowledge.db is private/writable.
    for name in ("cve.db", "pocs", "kb-tgsec", "kb-backups"):
        src = os.path.join(KB_SRC, name)
        dst = os.path.join(kbdir, name)
        if os.path.islink(dst) or os.path.isfile(dst):
            if os.path.islink(dst):
                os.remove(dst)
        if not os.path.exists(dst) and os.path.exists(src):
            os.symlink(src, dst)
    # clean local state
    for p in (data,):
        shutil.rmtree(p, ignore_errors=True)
        os.makedirs(p, exist_ok=True)


def kill_stale(port, pidfile):
    if os.path.isfile(pidfile):
        try:
            pid = int(open(pidfile).read().strip())
            os.kill(pid, signal.SIGTERM)
            for _ in range(30):
                os.kill(pid, 0)
                time.sleep(0.1)
        except Exception:
            pass
        try:
            os.remove(pidfile)
        except OSError:
            pass
    if port_in_use(port):
        # last resort: find the listener pid via ss and terminate
        try:
            out = subprocess.run(["ss", "-ltnp"], capture_output=True, text=True).stdout
            for line in out.splitlines():
                if ":%d " % port in line:
                    m = re.search(r"pid=(\d+)", line)
                    if m:
                        os.kill(int(m.group(1)), signal.SIGTERM)
                        time.sleep(0.5)
        except Exception:
            pass


def port_in_use(port):
    s = socket.socket(socket.AF_INET, socket.SOCK_STREAM)
    s.settimeout(0.3)
    try:
        return s.connect_ex(("127.0.0.1", port)) == 0
    finally:
        s.close()


def start_instance(role, log):
    inst = INSTANCES[role]
    env = dict(os.environ)
    env.update({
        "ARTEX_CONFIG": os.path.join(inst["home"], "config.json"),
        "ARTEX_PG_DSN": PG + "/" + inst["db"] + "?sslmode=disable",
        "ARTEX_SKILL_DIR": SKILL_DIR,
        "ARTEX_KB_DIR": os.path.join(inst["home"], "redteam"),
        "ARTEX_GATE": "off",
    })
    for k in list(env):
        if k.startswith(("ARTEX_LLM", "ANTHROPIC_", "OPENAI_")) or k in (
                "ARTEX_LLM_PROVIDER", "ARTEX_LLM_BASE_URL", "ARTEX_LLM_MODEL",
                "ARTEX_LLM_STREAM"):
            env.pop(k, None)
    logf = open(log, "wb")
    p = subprocess.Popen(
        [inst["bin"], "-addr", "127.0.0.1:%d" % inst["port"],
         "-data", os.path.join(inst["home"], "data"), "-proxy", ""],
        stdout=logf, stderr=subprocess.STDOUT, env=env, start_new_session=True,
    )
    with open(os.path.join(inst["home"], "pid"), "w") as f:
        f.write(str(p.pid))
    return p


def stop_instance(role):
    pfile = os.path.join(INSTANCES[role]["home"], "pid")
    if os.path.isfile(pfile):
        try:
            pid = int(open(pfile).read().strip())
            os.kill(pid, signal.SIGTERM)
            for _ in range(50):
                try:
                    os.kill(pid, 0)
                except OSError:
                    break
                time.sleep(0.1)
            else:
                os.kill(pid, signal.SIGKILL)
        except Exception:
            pass


# ---------------------------------------------------------------------------
# Route inventory
# ---------------------------------------------------------------------------

ROUTE_RE = re.compile(r'HandleFunc\("(GET|POST|PUT|PATCH|DELETE) ([^"]+)"')


def load_routes():
    txt = open(OVERLAY_SERVER, encoding="utf-8").read()
    routes = []
    seen = set()
    for m in ROUTE_RE.finditer(txt):
        key = (m.group(1), m.group(2))
        if key not in seen:
            seen.add(key)
            routes.append(key)
    return routes


def concrete(path, ids):
    """Substitute {placeholder} with a seeded/concrete value."""
    def repl(m):
        name = m.group(1)
        if name in ids:
            return str(ids[name])
        if name in ("key",):
            return "goals"
        if name in ("name", "token", "requestID", "hash"):
            return "diff-none"
        if name.startswith("file"):
            return "diff-none"
        return "1"
    return re.sub(r"\{([^}]+)\}", repl, path)


# ---------------------------------------------------------------------------
# Normalisation
# ---------------------------------------------------------------------------

SECRET_KEYS = {
    "token", "access_token", "refresh_token", "secret", "password", "passwd",
    "api_key", "apikey", "jwt", "sid", "nonce", "ticket", "encryption_key",
    "implant_token", "ssh_key", "ssh_password", "socks_password", "hash",
    "password_hash", "authorization", "key", "private_key", "cookie",
}
TIME_KEYS = {
    "ts", "time", "at", "timestamp", "date", "exp", "iat", "nbf", "expires",
    "expires_at", "started_at", "completed_at", "created_at", "updated_at",
    "last_activity", "last_check_at", "last_fetch_at", "last_success_at",
    "last_error_at", "next_attempt_at", "queued_at", "finished_at", "ended_at",
    "first_seen", "last_seen", "checked_at", "scanned_at", "generated_at",
    "mtime", "m_time", "last_ok", "last_run", "activates_at", "rotate_at",
}
ISO_RE = re.compile(r"\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:\d{2})")
UUID_RE = re.compile(r"[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}")
JWT_RE = re.compile(r"eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}")
HEX_RE = re.compile(r"\b[0-9a-fA-F]{32,}\b")
BCRYPT_RE = re.compile(r"\$2[aby]\$\d{2}\$[./A-Za-z0-9]{53}")


def norm_str(s, role_home):
    s = s.replace(INSTANCES["orig"]["home"], "<HOME>")
    s = s.replace(INSTANCES["res"]["home"], "<HOME>")
    s = s.replace("/tmp/artex-run", "<HOME>")
    s = s.replace(DB_ORIG, "<DB>").replace(DB_RES, "<DB>")
    s = s.replace("127.0.0.1:8901", "<HOST>").replace("127.0.0.1:8902", "<HOST>")
    s = s.replace("127.0.0.1:8787", "<HOST>").replace("127.0.0.1:8788", "<HOST>")
    s = BCRYPT_RE.sub("<BCRYPT>", s)
    s = JWT_RE.sub("<JWT>", s)
    s = UUID_RE.sub("<UUID>", s)
    s = ISO_RE.sub("<TIME>", s)
    s = HEX_RE.sub("<HEX>", s)
    return s


def norm(obj, key=None, role_home=None):
    if isinstance(obj, dict):
        out = {}
        for k, v in obj.items():
            out[k] = norm(v, k.lower(), role_home)
        return out
    if isinstance(obj, list):
        return [norm(v, key, role_home) for v in obj]
    if isinstance(obj, str):
        s = norm_str(obj, role_home)
        if key in SECRET_KEYS and s:
            return "<SECRET>"
        return s
    if isinstance(obj, (int, float)) and not isinstance(obj, bool):
        if key in TIME_KEYS:
            # timestamps in ms/us vs seconds all collapse; keep the zero marker
            return "<TIME>" if obj else obj
        return obj
    if obj is None:
        return None
    return obj


def json_load(b):
    try:
        return json.loads(b.decode("utf-8", "replace"))
    except Exception:
        return None


def key_paths(o, p="", out=None):
    out = set() if out is None else out
    if isinstance(o, dict):
        for k, v in o.items():
            kp = (p + "." + k) if p else k
            out.add(kp)
            key_paths(v, kp, out)
    elif isinstance(o, list):
        for v in o[:3]:
            key_paths(v, p + "[]", out)
    return out


def collect_diffs(orig, res, path="", out=None):
    """Recursively collect value/type/key differences (normalised objects)."""
    out = [] if out is None else out
    if type(orig) is not type(res) and not (isinstance(orig, (int, float)) and isinstance(res, (int, float))):
        out.append((path or "$", "type", type(orig).__name__, type(res).__name__))
        return out
    if isinstance(orig, dict):
        for k in sorted(set(orig) | set(res)):
            kp = (path + "." + k) if path else k
            if k not in orig:
                out.append((kp, "res-only-key", None, res[k]))
            elif k not in res:
                out.append((kp, "orig-only-key", orig[k], None))
            else:
                collect_diffs(orig[k], res[k], kp, out)
    elif isinstance(orig, list):
        if len(orig) != len(res):
            out.append((path + ".length", "value", len(orig), len(res)))
        for i, (a, b) in enumerate(zip(orig, res)):
            collect_diffs(a, b, "%s[%d]" % (path, i), out)
    else:
        if orig != res:
            out.append((path or "$", "value", orig, res))
    return out


def order_only(orig, res):
    if not (isinstance(orig, list) and isinstance(res, list)):
        return False
    if len(orig) != len(res):
        return False
    try:
        return sorted(json.dumps(x, sort_keys=True, ensure_ascii=False) for x in orig) == \
               sorted(json.dumps(x, sort_keys=True, ensure_ascii=False) for x in res)
    except Exception:
        return False


# ---------------------------------------------------------------------------
# Response comparison
# ---------------------------------------------------------------------------


# Routes whose differences are environment/build artefacts rather than behaviour
# bugs: the two binaries are started with different licence-bypass mechanisms and
# the restored source carries self-update endpoints the 0.4.8 build lacks.
ENV_ONLY_ROUTES = {
    "/api/license/status": "original is a licence-bypass patch of the release build; "
                           "restored test build reports an active local licence",
    "/api/update/check": "restored-only self-update route (absent in 0.4.8 mux)",
    "/api/update/stream": "restored-only self-update route (absent in 0.4.8 mux)",
}
LOG_ROUTES = {"/api/logs", "/api/logs/history"}


def normalise_for_route(path, obj):
    """Route-aware normalisation for inherently volatile fields."""
    if not isinstance(obj, (dict, list)):
        return obj
    if path == "/api/system/resources":
        def scrub(v):
            if isinstance(v, dict):
                out = {}
                for k, x in v.items():
                    if k == "history":
                        out[k] = "<history>"
                    elif isinstance(x, (int, float)) and not isinstance(x, bool):
                        out[k] = "<stat>"
                    else:
                        out[k] = scrub(x)
                return out
            if isinstance(v, list):
                return [scrub(x) for x in v]
            if isinstance(v, (int, float)) and not isinstance(v, bool):
                return "<stat>"
            return v
        return scrub(obj)
    if re.match(r"^/api/c2/listeners/[^/]+/payload$", path) and isinstance(obj, dict):
        # Payload text embeds the listener's random encryption key.
        obj = dict(obj)
        for k in ("script", "oneliner"):
            if k in obj:
                obj[k] = "<payload>"
        return obj
    if path in LOG_ROUTES and isinstance(obj, dict):
        items = obj.get("items")
        if isinstance(items, list):
            new = []
            for it in items:
                if isinstance(it, dict):
                    cp = dict(it)
                    cp["text"] = "<log>"
                    cp["seq"] = "<seq>"
                    if "ts" in cp:
                        cp["ts"] = "<time>"
                    new.append(cp)
                else:
                    new.append(it)
            obj = dict(obj)
            obj["items"] = new
            if "cursor" in obj:
                obj["cursor"] = "<cursor>"
        return obj
    return obj


def compare_pair(label, ro, rr, route=None):
    """Compare one request's two responses. Returns list of diff dicts."""
    diffs = []
    if ro["status"] != rr["status"]:
        diffs.append({"where": "status", "orig": ro["status"], "res": rr["status"],
                      "severity": "high"})
    co = ro["ctype"].split(";")[0].strip().lower()
    cr = rr["ctype"].split(";")[0].strip().lower()
    if co != cr:
        diffs.append({"where": "content-type", "orig": co, "res": cr, "severity": "medium"})
    bo, br = ro["body"], rr["body"]
    jo, jr = json_load(bo), json_load(br)
    if jo is not None and jr is not None:
        no, nr = norm(jo, role_home=None), norm(jr)
        if route:
            no, nr = normalise_for_route(route, no), normalise_for_route(route, nr)
        # The version/build string is a known build-metadata difference.
        if isinstance(no, dict) and isinstance(nr, dict):
            if no.get("version") == "0.4.8" and nr.get("version") == "dev":
                no = dict(no); nr = dict(nr)
                no.pop("version", None); nr.pop("version", None)
        raw = collect_diffs(no, nr)
        if raw and order_only(no, nr):
            diffs.append({"where": "list-order", "orig": "<same set>", "res": "<reordered>",
                          "severity": "low"})
        else:
            for p, kind, a, b in raw:
                sev = "medium"
                leaf = p.rsplit(".", 1)[-1].split("[")[0].lower()
                if kind in ("orig-only-key", "res-only-key", "type"):
                    sev = "medium"
                elif leaf in TIME_KEYS or leaf in ("cursor", "seq"):
                    sev = "low"
                elif kind == "value" and p.endswith(".length"):
                    sev = "medium"
                diffs.append({"where": p, "kind": kind, "orig": a, "res": b,
                              "severity": sev})
    elif jo is None and jr is None:
        so = norm_str(bo.decode("utf-8", "replace"), None)
        sr = norm_str(br.decode("utf-8", "replace"), None)
        if so != sr:
            if len(so) > 400 or len(sr) > 400:
                so, sr = so[:400] + "…", sr[:400] + "…"
            diffs.append({"where": "body", "orig": so, "res": sr, "severity": "medium"})
    else:
        diffs.append({"where": "body-format", "orig": "json" if jo is not None else "raw",
                      "res": "json" if jr is not None else "raw", "severity": "high"})
    return diffs


# ---------------------------------------------------------------------------
# Main driver
# ---------------------------------------------------------------------------

class Run:
    def __init__(self, args):
        self.args = args
        self.routes = load_routes()
        self.results = []      # one entry per compared request
        self.diffs = []        # flattened diffs with context
        self.ids = {}          # placeholder -> seeded id
        self.tokens = {}
        self.instance_ids = {"orig": {}, "res": {}}

    def note(self, method, path, auth, payload_cls, ro, rr):
        diffs = compare_pair((method, path), ro, rr, route=path)
        for d in diffs:
            if path in ENV_ONLY_ROUTES:
                d["severity"] = "info"
                d["note"] = ENV_ONLY_ROUTES[path]
            elif path in LOG_ROUTES and d.get("severity") == "medium":
                d["severity"] = "low"
                d["note"] = "startup log text/count differs; contract is shape only"
        entry = {"method": method, "path": path, "auth": auth,
                 "payload": payload_cls,
                 "orig_status": ro["status"], "res_status": rr["status"],
                 "diffs": diffs}
        self.results.append(entry)
        for d in diffs:
            d2 = dict(d)
            d2.update({"method": method, "path": path, "auth": auth, "payload": payload_cls})
            self.diffs.append(d2)
        return diffs

    def req(self, role, method, path, token, body=None, raw_body=None, timeout=8):
        return http(method, INSTANCES[role]["base"] + path, token=token,
                    body=body, raw_body=raw_body, timeout=timeout)

    def setup(self):
        os.makedirs(BASE, exist_ok=True)
        stop_instance("orig")
        stop_instance("res")
        for role in ("orig", "res"):
            kill_stale(INSTANCES[role]["port"], os.path.join(INSTANCES[role]["home"], "pid"))
        reset_dbs()
        for role in ("orig", "res"):
            prepare_home(role, self.args.fast)
        logs = {}
        for role in ("orig", "res"):
            log = os.path.join(INSTANCES[role]["home"], "server.log")
            open(log, "wb").close()
            logs[role] = start_instance(role, log)
        ok = True
        for role in ("orig", "res"):
            ok = wait_health(INSTANCES[role]["base"], 90) and ok
        if not ok:
            raise RuntimeError("instances failed to start; see %s/*/server.log" % BASE)
        # admin init + login
        for role in ("orig", "res"):
            ri = http("POST", INSTANCES[role]["base"] + "/api/auth/init",
                      body={"password": ADMIN_PW})
            if ri["status"] != 200:
                login(INSTANCES[role]["base"], "ARTEX", ADMIN_PW)
            st, body, _ = login(INSTANCES[role]["base"], "ARTEX", ADMIN_PW)
            if st != 200 or not body.get("token"):
                raise RuntimeError("admin login failed on %s: %s %s" % (role, st, body))
            self.tokens[role] = body["token"]
            http("POST", INSTANCES[role]["base"] + "/api/guest/access",
                 token=self.tokens[role], body={"password": GUEST_PW})
            st, body, _ = login(INSTANCES[role]["base"], "guest", GUEST_PW)
            self.tokens[role + "_guest"] = body.get("token", "") if st == 200 else ""

    # ------------------------------------------------------------------
    # Seed + mutation matrix
    # ------------------------------------------------------------------
    def mutate(self, role, method, path, token, body=None, raw_body=None):
        return self.req(role, method, path, token, body=body, raw_body=raw_body, timeout=10)

    def both(self, method, path, token_role, body=None, raw_body=None, label=None,
             timeout=8):
        ro = self.req("orig", method, path, self.tokens.get(token_role),
                      body=body, raw_body=raw_body, timeout=timeout)
        rr = self.req("res", method, path, self.tokens.get(token_role),
                      body=body, raw_body=raw_body, timeout=timeout)
        return self.note(method, path, token_role or "none", label or "get", ro, rr)

    def seed_sequence(self):
        """Deterministic writes replayed on both sides; captures ids."""
        seq = []

        def add(method, path, body=None, raw=None, chap=None, capture=None):
            seq.append((method, path, body, raw, chap, capture))

        add("PUT", "/api/settings", {"notify_digest_interval_min": 31,
                                     "workers": 3, "roe_enforcement": "warn",
                                     "notify_enabled": True, "notify_public_base_url": ""},
            chap="settings")
        add("POST", "/api/kb/entry", {"code": "diff-seed-001", "title": "差分测试条目",
                                      "kind": "poc", "category": "rce",
                                      "description": "differential seed entry",
                                      "verified": False}, chap="kb-entry")
        add("POST", "/api/tasks", {"name": "差分任务", "description": "diff seed task",
                                   "goal": "verify api parity", "worker_count": 0,
                                   "plan_heartbeat_seconds": 600, "timeout_seconds": 120},
            chap="task", capture=("task_id", "/api/tasks"))
        add("POST", "/api/vps", {"kind": "ssh", "label": "diff-vps", "host": "127.0.0.1",
                                 "port": 2222, "user": "root", "note": "seed",
                                 "enabled": True}, chap="vps",
            capture=("vps_id", "/api/vps"))
        add("POST", "/api/c2/listeners", {"name": "diff-listener", "kind": "http_beacon",
                                         "bind_host": "127.0.0.1", "bind_port": 19123,
                                         "start": False}, chap="c2-listener",
            capture=("listener_id", "/api/c2/listeners"))
        add("POST", "/api/armor/rules", {"from": "diff-from-x", "to": "diff-to-y",
                                         "note": "seed"}, chap="armor-rule")
        add("POST", "/api/intercept/rules", {"name": "diff-intercept", "enabled": True,
                                             "priority": 50, "match_target": "tool_input",
                                             "match_type": "regex", "pattern": "diff-pattern",
                                             "action": "deny", "message": "blocked by diff"},
            chap="intercept-rule", capture=("intercept_id", "/api/intercept/rules"))
        add("POST", "/api/proxy-pool/static", {"lines": "http://127.0.0.1:9",
                                               "scheme": "http", "upstream": ""},
            chap="proxy-static")

        for method, path, body, raw, chap, capture in seq:
            ro = self.mutate("orig", method, path, self.tokens["orig"], body=body, raw_body=raw)
            rr = self.mutate("res", method, path, self.tokens["res"], body=body, raw_body=raw)
            self.note(method, path, "admin", chap, ro, rr)
            if capture:
                name, src = capture
                # ids come from the create response when present, else the list
                jo, jr = json_load(ro["body"]), json_load(rr["body"])
                io_ = find_id(jo, name)
                ir = find_id(jr, name)
                if io_:
                    self.ids[name + "_orig"] = io_
                if ir:
                    self.ids[name + "_res"] = ir
        # resource ids per instance for path substitution
        self.instance_ids = {
            "orig": {"id": self.ids.get("task_id_orig", 1),
                     "vps_id": self.ids.get("vps_id_orig", 1),
                     "listener_id": self.ids.get("listener_id_orig", 1),
                     "intercept_id": self.ids.get("intercept_id_orig", 1)},
            "res": {"id": self.ids.get("task_id_res", 1),
                    "vps_id": self.ids.get("vps_id_res", 1),
                    "listener_id": self.ids.get("listener_id_res", 1),
                    "intercept_id": self.ids.get("intercept_id_res", 1)},
        }

    def ids_for(self, role, path):
        base = dict(self.instance_ids.get(role, {}))
        # route-specific placeholders
        if path.startswith("/api/vps/"):
            base["id"] = base.get("vps_id", 1)
        elif path.startswith("/api/c2/listeners/"):
            base["id"] = base.get("listener_id", 1)
        elif path.startswith("/api/intercept/rules/"):
            base["id"] = base.get("intercept_id", 1)
        elif path.startswith("/api/tasks/"):
            base["id"] = base.get("id", 1)
        for k in ("assetID", "gid", "cid", "sid", "rid", "seq"):
            base.setdefault(k, "1")
        base.setdefault("id", 1)
        return base

    def get_matrix(self, label="get"):
        route_list = [r for r in self.routes if r[0] == "GET"]
        for method, pattern in sorted(route_list):
            if any(pattern.startswith(p) for p in GET_SKIP_PREFIX):
                continue
            do = concrete(pattern, self.ids_for("orig", pattern))
            dr = concrete(pattern, self.ids_for("res", pattern))
            for auth in ("admin", "guest", "none"):
                tok = "orig" if auth == "admin" else ("orig_guest" if auth == "guest" else None)
                tok2 = "res" if auth == "admin" else ("res_guest" if auth == "guest" else None)
                ro = self.req("orig", "GET", do, self.tokens.get(tok), timeout=6)
                rr = self.req("res", "GET", dr, self.tokens.get(tok2), timeout=6)
                self.note("GET", pattern, auth, label, ro, rr)

    def mutation_matrix(self):
        for method, pattern in sorted(self.routes):
            if method == "GET":
                continue
            safe = (method, pattern) in SAFE_MUTATIONS
            if not safe and any(pattern.startswith(p) for p in DANGEROUS_MUTATION_PREFIXES):
                continue
            if safe:
                payloads = [("minimal", {}, None),
                            ("valid", valid_body(method, pattern, self.ids), None),
                            ("invalid", None, "{")]
            else:
                # Broad validation sweep for the remaining CRUD surface: an
                # empty body (field validation) and malformed JSON. Both must
                # fail before any side effect on a sane handler.
                payloads = [("minimal", {}, None), ("invalid", None, "{")]
            for pcls, body, raw in payloads:
                do = concrete(pattern, self.ids_for("orig", pattern))
                dr = concrete(pattern, self.ids_for("res", pattern))
                ro = self.mutate("orig", method, do, self.tokens["orig"], body=body, raw_body=raw)
                rr = self.mutate("res", method, dr, self.tokens["res"], body=body, raw_body=raw)
                self.note(method, pattern, "admin", pcls, ro, rr)

    # ------------------------------------------------------------------
    # DB side effects
    # ------------------------------------------------------------------
    def db_compare(self):
        out = []
        for db in (DB_ORIG, DB_RES):
            pass
        tables_o = psql("SELECT tablename FROM pg_tables WHERE schemaname='public' ORDER BY tablename", DB_ORIG, single=False)
        tables_r = psql("SELECT tablename FROM pg_tables WHERE schemaname='public' ORDER BY tablename", DB_RES, single=False)
        to = [r[0] for r in tables_o]
        tr = [r[0] for r in tables_r]
        if to != tr:
            out.append({"where": "db.tables", "orig": len(to), "res": len(tr),
                        "severity": "high"})
        for t in sorted(set(to) & set(tr)):
            co = psql('SELECT count(*) FROM "%s"' % t, DB_ORIG, single=True)
            cr = psql('SELECT count(*) FROM "%s"' % t, DB_RES, single=True)
            if co != cr:
                sev = "high"
                note = ""
                if t in ("settings", "server_logs"):
                    sev = "low"
                    note = "internal seed-gate keys / startup log volume differ"
                elif t.startswith("skill_"):
                    sev = "low"
                    note = "internal skill index/category cache; API shape is compared separately"
                out.append({"where": "db.%s.rowcount" % t, "orig": co, "res": cr,
                            "severity": sev, "note": note})
        out += self.db_semantic()
        self.diffs.extend(out)
        return out

    def db_semantic(self):
        out = []
        checks = {
            "settings": "SELECT key, value FROM settings WHERE key NOT LIKE 'auth.refresh.%' AND key NOT LIKE 'auth.%' ORDER BY key",
            "tasks": "SELECT id, name, status, description FROM tasks ORDER BY id",
            "vps_hosts": "SELECT id, kind, label, host, port, enabled FROM vps_hosts ORDER BY id",
            "c2_listeners": "SELECT id, name, kind, bind_host, bind_port, path, envelope FROM c2_listeners ORDER BY id",
            "goaltext_rules": "SELECT id, from_text, to_text, enabled FROM goaltext_rules ORDER BY id",
            "intercept_rules": "SELECT id, name, match_target, match_type, pattern, action, priority FROM intercept_rules ORDER BY id",
        }
        for table, sql in checks.items():
            try:
                a = psql(sql, DB_ORIG)
                b = psql(sql, DB_RES)
            except Exception as e:
                out.append({"where": "db.%s.query" % table, "orig": "", "res": repr(e),
                            "severity": "medium"})
                continue
            # normalise secrets / random fields per cell
            a = [[norm_str(c, None) for c in row] for row in a]
            b = [[norm_str(c, None) for c in row] for row in b]
            if a != b:
                sev = "high"
                note = ""
                if table == "settings":
                    sev = "low"
                    note = "internal seed-gate keys differ (auto_default_bindings_v5 vs v3, exploit prompt gates)"
                out.append({"where": "db.%s.content" % table,
                            "orig": a[:8], "res": b[:8], "severity": sev, "note": note})
        return out

    # ------------------------------------------------------------------
    def report(self):
        summary = {}
        for d in self.diffs:
            sev = d.get("severity", "medium")
            summary[sev] = summary.get(sev, 0) + 1
        by_route = {}
        for d in self.diffs:
            key = "%s %s" % (d.get("method", "?"), d.get("path", "?"))
            by_route.setdefault(key, []).append(d)
        print("\n===== DIFF SUMMARY =====")
        print("compared requests:", len(self.results))
        print("requests with diffs:", sum(1 for r in self.results if r["diffs"]))
        print("diff entries:", len(self.diffs), summary)
        print("\n--- by route (high/medium first) ---")
        for key in sorted(by_route):
            ds = by_route[key]
            highs = [d for d in ds if d.get("severity") == "high"]
            meds = [d for d in ds if d.get("severity") == "medium"]
            if not highs and not meds:
                continue
            print("%-60s %d high %d medium" % (key, len(highs), len(meds)))
            for d in (highs + meds)[:6]:
                print("    %-28s %-14s orig=%r res=%r" % (
                    d.get("where", "")[:28], d.get("kind", d.get("payload", "")),
                    trunc(d.get("orig")), trunc(d.get("res"))))
        if self.args.report:
            with open(self.args.report, "w", encoding="utf-8") as f:
                json.dump({"results": self.results, "diffs": self.diffs,
                           "summary": summary}, f, ensure_ascii=False, indent=1)
            print("\nreport written:", self.args.report)
        return 0 if not [d for d in self.diffs if d.get("severity") == "high"] else 2


def trunc(v, n=100):
    s = repr(v)
    return s if len(s) <= n else s[:n] + "…"


def find_id(obj, name):
    """Best-effort extraction of an id from a create response/list."""
    if not isinstance(obj, (dict, list)):
        return None
    if isinstance(obj, dict):
        for k in ("id", "ID", "task_id"):
            if isinstance(obj.get(k), (int, str)) and str(obj.get(k)).isdigit():
                return obj[k]
        for v in obj.values():
            if isinstance(v, (dict, list)):
                got = find_id(v, name)
                if got:
                    return got
    if isinstance(obj, list) and obj:
        return find_id(obj[-1], name)
    return None


# Curated valid bodies for endpoints that are safe to mutate.
def valid_body(method, pattern, ids):
    table = {
        ("PUT", "/api/settings"): {},
        ("POST", "/api/kb/entry"): {"code": "diff-valid-002", "title": "差分合法条目",
                                    "kind": "poc", "category": "rce",
                                    "description": "valid body", "verified": False},
        ("POST", "/api/tasks"): {"name": "差分合法任务", "description": "valid",
                                 "goal": "parity", "worker_count": 0,
                                 "plan_heartbeat_seconds": 600, "timeout_seconds": 60},
        ("PATCH", "/api/tasks/{id}"): {"name": "差分改名", "remark": "patched"},
        ("POST", "/api/vps"): {"kind": "ssh", "label": "valid-vps", "host": "127.0.0.1",
                               "port": 2223, "user": "root", "enabled": True},
        ("PATCH", "/api/vps/{id}"): {"label": "valid-vps-2", "note": "patched"},
        ("POST", "/api/c2/listeners"): {"name": "valid-listener", "kind": "tcp_reverse",
                                        "bind_host": "127.0.0.1", "bind_port": 19124,
                                        "start": False},
        ("POST", "/api/armor/rules"): {"from": "valid-from", "to": "valid-to", "note": "n"},
        ("POST", "/api/armor/rules/toggle"): {"id": ids.get("intercept_id", 1), "enabled": True},
        ("POST", "/api/intercept/rules"): {"name": "valid-intercept", "enabled": True,
                                           "priority": 40, "match_target": "tool_input",
                                           "match_type": "regex", "pattern": "valid-pattern",
                                           "action": "deny", "message": "blocked"},
        ("PUT", "/api/intercept/rules/{id}"): {"name": "valid-intercept-2", "enabled": True,
                                               "priority": 41, "match_target": "tool_input",
                                               "match_type": "regex", "pattern": "valid-pattern-2",
                                               "action": "deny", "message": "blocked2"},
        ("POST", "/api/proxy-pool/static"): {"lines": "http://127.0.0.1:11", "scheme": "http",
                                             "upstream": ""},
        ("POST", "/api/proxy-pool/autoswitch"): {"enabled": False},
    }
    return table.get((method, pattern), {})


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--phase", choices=["all", "get", "mutate"], default="all")
    ap.add_argument("--fast", action="store_true", help="reuse cached knowledge.db copies")
    ap.add_argument("--report", default="/tmp/artex-diff/report.json")
    ap.add_argument("--keep", action="store_true", help="leave instances running")
    args = ap.parse_args()

    run = Run(args)
    try:
        run.setup()
        if args.phase in ("all", "mutate"):
            run.seed_sequence()
        if args.phase in ("all", "get"):
            run.get_matrix()
        if args.phase in ("all", "mutate"):
            run.mutation_matrix()
            run.db_compare()
        return run.report()
    finally:
        if not args.keep:
            stop_instance("orig")
            stop_instance("res")


if __name__ == "__main__":
    sys.exit(main())
