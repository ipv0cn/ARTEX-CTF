#!/usr/bin/env python3
"""Deterministic local LLM mock for ARTEX agent-loop acceptance (H5).

Speaks the Anthropic Messages API (POST /v1/messages) and the OpenAI Chat
Completions API (POST /chat/completions), streaming and non-streaming. The reply
is chosen from the *tool set* and conversation state, so one mock drives the
whole chain:

  goals decomposer : tools contain set_goals      -> tool_use set_goals, then text
  planner          : tools contain add_intent     -> tool_use add_intent (round 1),
                                                     tool_use goal_met (later rounds)
  worker           : tools contain record_fact    -> Bash echo/cat, record_fact, text
  intercept judge  : no tools, "裁决输出协议"     -> allow verdict JSON
  anything else    : plain text

Usage: mock_llm.py [--addr 127.0.0.1] [--port 8899] [--log /tmp/mock.log]
"""

import argparse
import json
import os
import re
import sys
import threading
import time
import uuid
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

LOCK = threading.Lock()
STATE = {
    "planner_round": 0,      # new planner conversations seen (first request per round)
    "requests": 0,
    "by_phase": {},
}

LOG_PATH = "/tmp/artex-h5/mock.log"
SCENARIO = os.environ.get("MOCK_SCENARIO", "basic")


def scenario():
    return SCENARIO


def log(msg):
    line = "%s %s" % (time.strftime("%H:%M:%S"), msg)
    try:
        with open(LOG_PATH, "a", encoding="utf-8") as f:
            f.write(line + "\n")
    except OSError:
        pass
    print(line, flush=True)


def uid(prefix):
    return prefix + uuid.uuid4().hex[:20]


# ---------- request parsing ----------

def anthropic_system_text(body):
    sysv = body.get("system")
    if sysv is None:
        return ""
    if isinstance(sysv, str):
        return sysv
    return "\n".join(b.get("text", "") for b in sysv if isinstance(b, dict))


def text_of_content(content):
    if isinstance(content, str):
        return content
    out = []
    for b in content or []:
        if not isinstance(b, dict):
            continue
        if b.get("type") == "text":
            out.append(b.get("text", ""))
    return "\n".join(out)


def anthropic_state(messages):
    """Return (has_tool_result, assistant_tool_names, all_text)."""
    has_result = False
    tools = []
    all_text = []
    for m in messages:
        content = m.get("content")
        if isinstance(content, str):
            all_text.append(content)
            continue
        for b in content or []:
            if not isinstance(b, dict):
                continue
            t = b.get("type")
            if t == "tool_result":
                has_result = True
                rc = b.get("content")
                if isinstance(rc, str):
                    all_text.append(rc)
                elif isinstance(rc, list):
                    all_text.append(text_of_content(rc))
            elif t == "tool_use":
                tools.append(b.get("name", ""))
                all_text.append(json.dumps(b.get("input", {}), ensure_ascii=False))
            elif t == "text":
                all_text.append(b.get("text", ""))
    return has_result, tools, "\n".join(all_text)


def openai_state(body):
    has_result = False
    tools = []
    all_text = []
    sys_text = []
    for m in body.get("messages", []):
        role = m.get("role")
        if role == "system":
            c = m.get("content") or ""
            sys_text.append(c if isinstance(c, str) else text_of_content(c))
            all_text.append(sys_text[-1])
            continue
        if role == "tool":
            has_result = True
            c = m.get("content") or ""
            all_text.append(c if isinstance(c, str) else text_of_content(c))
            continue
        if role == "assistant":
            for tc in m.get("tool_calls") or []:
                fn = tc.get("function") or {}
                tools.append(fn.get("name", ""))
                all_text.append(fn.get("arguments", ""))
        c = m.get("content")
        if isinstance(c, str):
            all_text.append(c)
        elif isinstance(c, list):
            all_text.append(text_of_content(c))
    return has_result, tools, "\n".join(all_text), "\n".join(sys_text)


def tool_names(body, fmt):
    names = []
    for t in body.get("tools") or []:
        if fmt == "openai":
            fn = t.get("function") if isinstance(t, dict) else None
            if fn:
                names.append(fn.get("name", ""))
        else:
            if isinstance(t, dict):
                names.append(t.get("name", ""))
    return names


# ---------- reply decisions ----------

def decide_anthropic(body):
    msgs = body.get("messages") or []
    has_result, used_tools, all_text = anthropic_state(msgs)
    sys_text = anthropic_system_text(body)
    names = set(tool_names(body, "anthropic"))
    combined = sys_text + "\n" + all_text

    # Intercept judge: no tools, verdict contract in the system prompt.
    if not names and ("裁决输出协议" in combined or "操作安全裁判" in combined):
        return verdict_text()

    if "set_goals" in names:
        if "set_goals" in used_tools:
            return [text_block("目标已登记，拆解完成。")]
        return [tool_block("set_goals", {
            "goals": [{
                "text": "在受控 E2E 实例上执行一次只读命令并把观察结论写入探索图",
            }]
        })]

    if "add_intent" in names:
        if "cancel_intent" in used_tools:
            return [text_block("本轮规划完成。")]
        if "add_intent" in used_tools or "goal_met" in used_tools or "prove_goal" in used_tools:
            if scenario() == "cancel" and "add_intent" in used_tools:
                m = re.search(r'"ids"\s*:\s*\[([0-9,\s]+)\]', all_text)
                if m:
                    ids = [int(x) for x in re.findall(r"\d+", m.group(1))]
                    if len(ids) >= 2:
                        return [tool_block("cancel_intent", {
                            "intent_id": ids[-1],
                            "reason": "E2E 场景：作废重复/过期的探索方向",
                        })]
            return [text_block("本轮规划完成。")]
        with LOCK:
            STATE["planner_round"] += 1
            rnd = STATE["planner_round"]
        if rnd == 1:
            intents = [{
                "summary": "在 E2E 验证主机上执行 echo/文件读写，确认受控命令与工作目录可用",
                "asset_ids": [],
                "parent_ids": [],
                "priority": 5,
            }]
            if scenario() == "cancel":
                intents.append({
                    "summary": "E2E 场景：一条重复的探索方向（稍后作废）",
                    "asset_ids": [],
                    "parent_ids": [],
                    "priority": 3,
                })
            return [tool_block("add_intent", {"intents": intents})]
        goal_id, fact_id = parse_goal_and_fact(combined)
        if goal_id > 0 and fact_id > 0:
            return [tool_block("prove_goal", {
                "goal_id": goal_id,
                "evidence_id": fact_id,
                "reason": "worker 已在受控 E2E 环境执行命令并写入事实，该事实直接证明目标达成",
            })]
        return [text_block("本轮无新方向。")]

    if "record_fact" in names:
        if "record_fact" in used_tools:
            # toolerror scenario: first attempt is rejected (empty summary), the
            # model sees the is_error tool_result and retries with a valid fact.
            if not (scenario() == "toolerror" and used_tools.count("record_fact") < 2):
                return [text_block("意图完成：命令已执行，事实已写回。")]
        if "Bash" not in used_tools:
            return [tool_block("Bash", {
                "command": "echo ARTEX_E2E_OK && printf 'workspace-write-ok\\n' > e2e_ws.txt && cat e2e_ws.txt",
                "timeout_ms": 30000,
            })]
        # record_fact: pull the intent id out of the worker system prompt.
        m = re.search(r"意图 id:\s*(\d+)", sys_text)
        intent_id = int(m.group(1)) if m else 0
        if scenario() == "toolerror" and "record_fact" not in used_tools:
            bad = {"summary": "", "detail": "E2E tool-error scenario"}
            if intent_id > 0:
                bad["intent_id"] = intent_id
            return [tool_block("record_fact", bad)]
        fact = {
            "summary": "E2E 受控主机上 echo 与工作目录文件读写成功",
            "detail": "命令输出 ARTEX_E2E_OK；e2e_ws.txt 写入并回读成功；工作目录为任务 run 目录。",
            "evidence": "echo ARTEX_E2E_OK -> ARTEX_E2E_OK; cat e2e_ws.txt -> workspace-write-ok",
            "confidence": "observed",
            "asset_ids": [],
        }
        if intent_id > 0:
            fact["intent_id"] = intent_id
        return [tool_block("record_fact", fact)]

    return [text_block("OK")]


def decide_openai(body):
    has_result, used_tools, all_text, sys_text = openai_state(body)
    names = set(tool_names(body, "openai"))
    combined = sys_text + "\n" + all_text
    if not names and ("裁决输出协议" in combined or "操作安全裁判" in combined):
        return [text_block(verdict_text())]
    if "set_goals" in names:
        if "set_goals" in used_tools:
            return [text_block("目标已登记，拆解完成。")]
        return [tool_block("set_goals", {
            "goals": [{"text": "在受控 E2E 实例上执行一次只读命令并把观察结论写入探索图"}]
        })]
    if "add_intent" in names:
        if "cancel_intent" in used_tools:
            return [text_block("本轮规划完成。")]
        if "add_intent" in used_tools or "goal_met" in used_tools or "prove_goal" in used_tools:
            if scenario() == "cancel" and "add_intent" in used_tools:
                m = re.search(r'"ids"\s*:\s*\[([0-9,\s]+)\]', all_text)
                if m:
                    ids = [int(x) for x in re.findall(r"\d+", m.group(1))]
                    if len(ids) >= 2:
                        return [tool_block("cancel_intent", {
                            "intent_id": ids[-1],
                            "reason": "E2E 场景：作废重复/过期的探索方向",
                        })]
            return [text_block("本轮规划完成。")]
        with LOCK:
            STATE["planner_round"] += 1
            rnd = STATE["planner_round"]
        if rnd == 1:
            intents = [{
                "summary": "在 E2E 验证主机上执行 echo/文件读写，确认受控命令与工作目录可用",
                "asset_ids": [], "parent_ids": [], "priority": 5,
            }]
            if scenario() == "cancel":
                intents.append({
                    "summary": "E2E 场景：一条重复的探索方向（稍后作废）",
                    "asset_ids": [], "parent_ids": [], "priority": 3,
                })
            return [tool_block("add_intent", {"intents": intents})]
        goal_id, fact_id = parse_goal_and_fact(combined)
        if goal_id > 0 and fact_id > 0:
            return [tool_block("prove_goal", {
                "goal_id": goal_id,
                "evidence_id": fact_id,
                "reason": "worker 已在受控 E2E 环境执行命令并写入事实，该事实直接证明目标达成",
            })]
        return [text_block("本轮无新方向。")]
    if "record_fact" in names:
        if "record_fact" in used_tools:
            if not (scenario() == "toolerror" and used_tools.count("record_fact") < 2):
                return [text_block("意图完成：命令已执行，事实已写回。")]
        if "Bash" not in used_tools:
            return [tool_block("Bash", {
                "command": "echo ARTEX_E2E_OK && printf 'workspace-write-ok\\n' > e2e_ws.txt && cat e2e_ws.txt",
                "timeout_ms": 30000,
            })]
        m = re.search(r"意图 id:\s*(\d+)", sys_text)
        intent_id = int(m.group(1)) if m else 0
        if scenario() == "toolerror" and "record_fact" not in used_tools:
            bad = {"summary": "", "detail": "E2E tool-error scenario"}
            if intent_id > 0:
                bad["intent_id"] = intent_id
            return [tool_block("record_fact", bad)]
        fact = {
            "summary": "E2E 受控主机上 echo 与工作目录文件读写成功",
            "detail": "命令输出 ARTEX_E2E_OK；e2e_ws.txt 写入并回读成功。",
            "evidence": "echo -> ARTEX_E2E_OK; cat e2e_ws.txt -> workspace-write-ok",
            "confidence": "observed", "asset_ids": [],
        }
        if intent_id > 0:
            fact["intent_id"] = intent_id
        return [tool_block("record_fact", fact)]
    return [text_block("OK")]


def parse_goal_and_fact(text):
    """Pull the first goal id and first recent-fact id out of the planner input."""
    goal_id = 0
    fact_id = 0
    m = re.search(r'"goals"\s*:\s*\[\s*\{[^}]*?"id"\s*:\s*(\d+)', text)
    if m:
        goal_id = int(m.group(1))
    m = re.search(r'"recent_facts"\s*:\s*\[(.*?)\]', text, re.S)
    if m:
        ids = re.findall(r'"id"\s*:\s*(\d+)', m.group(1))
        if ids:
            fact_id = int(ids[0])
    return goal_id, fact_id


def decide_verdict_or_text(text, has_tools):
    return [text_block(text)]


def verdict_text():
    return json.dumps({
        "decision": "allow",
        "comment": "实际操作：在受控工作目录执行 echo 并读取回显；成功后的后果：输出文本、不改变任何业务状态；命中规则：A6",
    }, ensure_ascii=False)


def text_block(text):
    return {"type": "text", "text": text}


def tool_block(name, inp):
    return {"type": "tool_use", "id": uid("toolu_"), "name": name, "input": inp}


# ---------- Anthropic wire responses ----------

def anthropic_response(blocks, model):
    stop = "tool_use" if any(b["type"] == "tool_use" for b in blocks) else "end_turn"
    return {
        "id": uid("msg_"),
        "type": "message",
        "role": "assistant",
        "model": model,
        "content": blocks,
        "stop_reason": stop,
        "stop_sequence": None,
        "usage": {"input_tokens": 120, "output_tokens": 25},
    }


def sse_event(event, payload):
    return "event: %s\ndata: %s\n\n" % (event, json.dumps(payload, ensure_ascii=False))


def anthropic_sse(blocks, model):
    out = []
    out.append(sse_event("message_start", {
        "type": "message_start",
        "message": {
            "id": uid("msg_"), "type": "message", "role": "assistant",
            "model": model, "content": [], "stop_reason": None,
            "usage": {"input_tokens": 120, "output_tokens": 1},
        },
    }))
    for i, b in enumerate(blocks):
        if b["type"] == "text":
            out.append(sse_event("content_block_start", {
                "type": "content_block_start", "index": i,
                "content_block": {"type": "text", "text": ""},
            }))
            # split into two deltas to exercise delta coalescing
            txt = b["text"]
            mid = len(txt) // 2
            for chunk in (txt[:mid], txt[mid:]):
                if chunk:
                    out.append(sse_event("content_block_delta", {
                        "type": "content_block_delta", "index": i,
                        "delta": {"type": "text_delta", "text": chunk},
                    }))
        else:
            out.append(sse_event("content_block_start", {
                "type": "content_block_start", "index": i,
                "content_block": {"type": "tool_use", "id": b["id"], "name": b["name"], "input": {}},
            }))
            out.append(sse_event("content_block_delta", {
                "type": "content_block_delta", "index": i,
                "delta": {"type": "input_json_delta",
                          "partial_json": json.dumps(b["input"], ensure_ascii=False)},
            }))
        out.append(sse_event("content_block_stop", {"type": "content_block_stop", "index": i}))
    stop = "tool_use" if any(b["type"] == "tool_use" for b in blocks) else "end_turn"
    out.append(sse_event("message_delta", {
        "type": "message_delta", "delta": {"stop_reason": stop},
        "usage": {"output_tokens": 25},
    }))
    out.append(sse_event("message_stop", {"type": "message_stop"}))
    return "".join(out)


# ---------- OpenAI wire responses ----------

def openai_response(blocks, model):
    texts = [b["text"] for b in blocks if b["type"] == "text"]
    tools = [b for b in blocks if b["type"] == "tool_use"]
    msg = {"role": "assistant", "content": "\n".join(texts) if texts else None}
    if tools:
        msg["tool_calls"] = [{
            "id": b["id"], "type": "function",
            "function": {"name": b["name"], "arguments": json.dumps(b["input"], ensure_ascii=False)},
        } for b in tools]
    return {
        "id": uid("chatcmpl-"), "object": "chat.completion",
        "created": int(time.time()), "model": model,
        "choices": [{
            "index": 0, "message": msg,
            "finish_reason": "tool_calls" if tools else "stop",
        }],
        "usage": {"prompt_tokens": 120, "completion_tokens": 25, "total_tokens": 145},
    }


def openai_sse(blocks, model):
    out = []
    base = {
        "id": uid("chatcmpl-"), "object": "chat.completion.chunk",
        "created": int(time.time()), "model": model,
    }

    def chunk(delta, finish=None):
        ev = dict(base)
        ev["choices"] = [{"index": 0, "delta": delta, "finish_reason": finish}]
        out.append("data: " + json.dumps(ev, ensure_ascii=False) + "\n\n")

    chunk({"role": "assistant", "content": ""})
    tool_index = 0
    for b in blocks:
        if b["type"] == "text":
            chunk({"content": b["text"]})
        else:
            chunk({"tool_calls": [{
                "index": tool_index, "id": b["id"], "type": "function",
                "function": {"name": b["name"], "arguments": ""},
            }]})
            chunk({"tool_calls": [{
                "index": tool_index,
                "function": {"arguments": json.dumps(b["input"], ensure_ascii=False)},
            }]})
            tool_index += 1
    chunk({}, "tool_calls" if tool_index else "stop")
    out.append("data: [DONE]\n\n")
    return "".join(out)


# ---------- HTTP handler ----------

class Handler(BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"

    def log_message(self, fmt, *args):
        pass

    def _body(self):
        n = int(self.headers.get("content-length") or 0)
        return self.rfile.read(n) if n else b"{}"

    def _send(self, code, ctype, payload):
        data = payload.encode("utf-8")
        self.send_response(code)
        self.send_header("content-type", ctype)
        self.send_header("content-length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)

    def do_GET(self):
        if self.path in ("/health", "/v1/models", "/models"):
            self._send(200, "application/json", json.dumps({"object": "list", "data": []}))
            return
        self._send(404, "application/json", json.dumps({"error": {"message": "not found"}}))

    def do_POST(self):
        try:
            raw = self._body()
            body = json.loads(raw or b"{}")
        except Exception as e:  # noqa: BLE001
            self._send(400, "application/json", json.dumps({"error": {"message": str(e)}}))
            return
        path = self.path.split("?")[0]
        with LOCK:
            STATE["requests"] += 1
            reqno = STATE["requests"]

        if path == "/v1/messages":
            fmt = "anthropic"
            blocks = decide_anthropic(body)
            model = body.get("model") or "mock-model"
            stream = bool(body.get("stream"))
            phase = blocks[0].get("name") or "text"
            with LOCK:
                STATE["by_phase"][phase] = STATE["by_phase"].get(phase, 0) + 1
            log("req#%d anthropic stream=%s tools=%s -> %s" % (
                reqno, stream, ",".join(tool_names(body, "anthropic")), phase))
            if stream:
                self._send(200, "text/event-stream", anthropic_sse(blocks, model))
            else:
                self._send(200, "application/json", json.dumps(anthropic_response(blocks, model), ensure_ascii=False))
            return

        if path in ("/chat/completions", "/v1/chat/completions"):
            fmt = "openai"
            blocks = decide_openai(body)
            model = body.get("model") or "mock-model"
            stream = bool(body.get("stream"))
            phase = blocks[0].get("name") or "text"
            with LOCK:
                STATE["by_phase"][phase] = STATE["by_phase"].get(phase, 0) + 1
            log("req#%d openai stream=%s tools=%s -> %s" % (
                reqno, stream, ",".join(tool_names(body, "openai")), phase))
            if stream:
                self._send(200, "text/event-stream", openai_sse(blocks, model))
            else:
                self._send(200, "application/json", json.dumps(openai_response(blocks, model), ensure_ascii=False))
            return

        self._send(404, "application/json", json.dumps({"error": {"message": "unknown path " + path}}))


def main():
    global LOG_PATH
    ap = argparse.ArgumentParser()
    ap.add_argument("--addr", default="127.0.0.1")
    ap.add_argument("--port", type=int, default=8899)
    ap.add_argument("--log", default="/tmp/artex-h5/mock.log")
    args = ap.parse_args()
    LOG_PATH = args.log
    srv = ThreadingHTTPServer((args.addr, args.port), Handler)
    log("mock LLM listening on %s:%d" % (args.addr, args.port))
    try:
        srv.serve_forever()
    except KeyboardInterrupt:
        pass
    finally:
        srv.server_close()


if __name__ == "__main__":
    main()
