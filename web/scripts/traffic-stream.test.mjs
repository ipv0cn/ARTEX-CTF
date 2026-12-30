import ts from "typescript";

import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import { test } from "node:test";
import { setImmediate } from "node:timers/promises";
import { fileURLToPath } from "node:url";
import vm from "node:vm";

const web = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const modules = new Map();

function message(seq, direction = "c2s") {
  return { seq, direction, ts: seq, kind: 1, type: "text", size: 1, payload: String(seq) };
}

// Fixture streams served by the fetch stub below, mirroring /api/traffic/stream
// paging: offsets count rows in the filtered result, and the meta warning row
// is always kept so a filtered page does not silently drop the limit note.
const streams = {
  "x-ws": [
    ...Array.from({ length: 120 }, (_, index) => message(index + 1, index % 2 === 0 ? "c2s" : "s2c")),
    { seq: 121, direction: "meta", ts: 121, kind: 1, type: "meta", size: 1, payload: "" },
  ],
  "x-sse": [message(1, "s2c"), message(2, "s2c"), message(3, "s2c")],
};
const exchanges = {
  "x-ws": { id: "x-ws", stream_kind: "websocket" },
  "x-sse": { id: "x-sse", stream_kind: "sse" },
  "x-9": { id: "x-9" },
};

function streamPage(id, offset, limit, direction) {
  const all = streams[id] ?? [];
  const rows = direction ? all.filter((row) => row.direction === direction || row.type === "meta") : all;
  const messageTotal = direction
    ? all.filter((row) => row.direction === direction).length
    : all.filter((row) => row.type !== "meta").length;
  return { items: rows.slice(offset, offset + limit), total: rows.length, message_total: messageTotal };
}

const requests = [];
function fixtureFetch(url) {
  const request = new URL(url, "https://fixture.invalid");
  requests.push(request);
  let body;
  if (request.pathname === "/api/traffic/exchange") {
    body = exchanges[request.searchParams.get("id")] ?? {};
  } else if (request.pathname === "/api/traffic/stream") {
    body = streamPage(
      request.searchParams.get("exchange"),
      Number(request.searchParams.get("offset")),
      Number(request.searchParams.get("limit")),
      request.searchParams.get("direction") ?? "",
    );
  } else {
    throw new Error(`unexpected request: ${request.pathname}`);
  }
  return Promise.resolve({ ok: true, status: 200, json: async () => body });
}

const globals = {
  Error,
  URL,
  URLSearchParams,
  TextEncoder,
  EventTarget,
  Event,
  MessageEvent,
  AbortController,
  structuredClone,
  Headers,
  fetch: fixtureFetch,
  setTimeout: (callback) => callback(),
};

// Run the same TypeScript modules as the UI, without a browser or live server.
function loadModule(file) {
  if (modules.has(file)) return modules.get(file);
  const exports = {};
  modules.set(file, exports);
  const output = ts.transpileModule(fs.readFileSync(file, "utf8"), {
    compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 },
  }).outputText;
  vm.runInNewContext(output, {
    exports,
    ...globals,
    require: (name) => {
      if (name === "@/i18n") return { t: (key) => key };
      const base = name.startsWith("@/")
        ? path.join(web, "src", name.slice(2))
        : path.resolve(path.dirname(file), name);
      return loadModule(`${base}.ts`);
    },
  });
  return exports;
}

const { createTrafficStreamPager } = loadModule(path.join(web, "src/lib/traffic-stream.ts"));
const { api } = loadModule(path.join(web, "src/lib/api.ts"));
const plain = (value) => JSON.parse(JSON.stringify(value));
// Await an event-loop turn so promises crossing the vm context also settle.
const flush = () => setImmediate();

function pendingPager() {
  const calls = [];
  let state;
  const pager = createTrafficStreamPager(
    (...args) =>
      new Promise((resolve, reject) => {
        calls.push({ args, resolve, reject });
      }),
    (next) => {
      state = next;
    },
  );
  return { pager, calls, state: () => state };
}

test("traffic API forwards exchange, offset, limit, and direction to the stream route", async () => {
  requests.length = 0;
  const all = await api.trafficStream("x-ws");
  assert.equal(all.total, 121);
  assert.equal(all.message_total, 120);
  assert.equal(all.items.length, 50);
  assert.deepEqual(plain(all.items.slice(0, 2).map((item) => item.direction)), ["c2s", "s2c"]);
  assert.equal(requests[0].pathname, "/api/traffic/stream");
  assert.equal(requests[0].searchParams.get("exchange"), "x-ws");
  assert.equal(requests[0].searchParams.get("offset"), "0");
  assert.equal(requests[0].searchParams.get("limit"), "50");
  assert.equal(requests[0].searchParams.get("direction"), null);

  for (const direction of ["c2s", "s2c"]) {
    const first = await api.trafficStream("x-ws", 0, 50, direction);
    const last = await api.trafficStream("x-ws", 50, 50, direction);
    assert.equal(first.total, 61);
    assert.equal(last.total, 61);
    assert.equal(first.message_total, 60);
    assert.equal(last.message_total, 60);
    assert.equal(first.items.length, 50);
    assert.equal(last.items.length, 11);
    assert.equal(first.items[0].seq, direction === "c2s" ? 1 : 2);
    assert.equal(last.items[0].seq, direction === "c2s" ? 101 : 102);
    assert.ok(
      [...first.items, ...last.items].every((item) => item.direction === direction || item.direction === "meta"),
    );
    assert.equal(last.items.at(-1).type, "meta");
    assert.equal(last.items.at(-1).seq, 121);
  }
  const lastRequest = requests.at(-1);
  assert.equal(lastRequest.searchParams.get("direction"), "s2c");
  assert.equal(lastRequest.searchParams.get("offset"), "50");
});

test("traffic exchange lookup encodes the id and preserves the stream kind", async () => {
  assert.equal((await api.trafficExchange("x-ws")).stream_kind, "websocket");
  assert.equal((await api.trafficExchange("x-sse")).stream_kind, "sse");
  assert.equal((await api.trafficExchange("x-9")).stream_kind, undefined);
  await api.trafficExchange("a/b c");
  assert.equal(requests.at(-1).searchParams.get("id"), "a/b c");
  assert.deepEqual(plain(await api.trafficStream("x-sse", 0, 50, "c2s")), {
    items: [],
    total: 0,
    message_total: 0,
  });
  const events = await api.trafficStream("x-sse", 0, 50, "s2c");
  assert.equal(events.total, 3);
  assert.equal(events.message_total, 3);
});

test("warning-only results keep the recording warning with a zero message total", async () => {
  const id = "test-sse-with-limit";
  streams[id] = [{ ...message(4, "meta"), type: "meta" }];
  try {
    const page = await api.trafficStream(id, 0, 50, "c2s");
    assert.equal(page.total, 1);
    assert.equal(page.message_total, 0);
    assert.deepEqual(plain(page.items), [{ ...message(4, "meta"), type: "meta" }]);
    const beyond = await api.trafficStream(id, 1, 50, "c2s");
    assert.equal(beyond.total, 1);
    assert.equal(beyond.message_total, 0);
    assert.deepEqual(plain(beyond.items), []);
  } finally {
    delete streams[id];
  }
});

test("changing the filter or exchange resets pagination and discards a stale response", async () => {
  const p = pendingPager();
  p.pager.select("ws", "c2s");
  p.calls[0].resolve({ items: [message(1), message(3)], total: 60, message_total: 60 });
  await flush();
  p.pager.loadMore();

  p.pager.select("ws", "s2c");
  assert.deepEqual(plain(p.state().items), []);
  assert.equal(p.state().total, 0);
  assert.equal(p.state().messageTotal, 0);
  assert.equal(p.state().loadingMore, false);
  assert.deepEqual(p.calls[2].args, ["ws", 0, 50, "s2c"]);
  p.calls[1].resolve({ items: [message(5)], total: 60, message_total: 60 });
  await flush();
  assert.deepEqual(plain(p.state().items), []);
  assert.equal(p.state().loading, true);

  p.pager.select("sse", "s2c");
  p.calls[2].resolve({ items: [message(2, "s2c")], total: 60, message_total: 60 });
  p.calls[3].resolve({ items: [message(1, "s2c")], total: 1, message_total: 1 });
  await flush();
  assert.deepEqual(p.calls[3].args, ["sse", 0, 50, "s2c"]);
  assert.deepEqual(plain(p.state().items.map((item) => item.seq)), [1]);
  assert.equal(p.state().total, 1);
  assert.equal(p.state().messageTotal, 1);
});

test("Load more uses the filtered offset, and Refresh invalidates a pending page and its error", async () => {
  const p = pendingPager();
  p.pager.select("ws", "s2c");
  p.calls[0].resolve({ items: [message(2, "s2c"), message(4, "s2c")], total: 4, message_total: 3 });
  await flush();
  p.pager.loadMore();
  p.pager.loadMore();
  assert.equal(p.calls.length, 2);
  assert.deepEqual(p.calls[1].args, ["ws", 2, 50, "s2c"]);

  p.pager.refresh();
  assert.deepEqual(p.calls[2].args, ["ws", 0, 50, "s2c"]);
  p.calls[1].reject(new Error("old page failed"));
  await flush();
  assert.equal(p.state().error, null);
  assert.equal(p.state().loading, true);
  p.calls[2].resolve({ items: [message(2, "s2c")], total: 2, message_total: 1 });
  await flush();
  assert.equal(p.state().messageTotal, 1);
  // All actual messages are loaded, but the warning must still be fetched.
  p.pager.loadMore();
  assert.deepEqual(p.calls[3].args, ["ws", 1, 50, "s2c"]);
  p.calls[3].resolve({ items: [{ ...message(121, "meta"), type: "meta" }], total: 2, message_total: 1 });
  await flush();
  assert.deepEqual(plain(p.state().items.map((item) => item.seq)), [2, 121]);
  assert.equal(p.state().messageTotal, 1);
  p.pager.loadMore();
  assert.equal(p.calls.length, 4);
});

test("cancellation suppresses late results, and a current error can be refreshed", async () => {
  const p = pendingPager();
  p.pager.select("ws", "");
  p.pager.cancel();
  p.calls[0].resolve({ items: [message(1)], total: 1, message_total: 1 });
  await flush();
  assert.deepEqual(plain(p.state().items), []);
  p.pager.select("sse", "c2s");
  p.calls[1].reject(new Error("connection lost"));
  await flush();
  assert.equal(p.state().error, "connection lost");
  assert.equal(p.state().loading, false);
  p.pager.refresh();
  assert.deepEqual(p.calls[2].args, ["sse", 0, 50, "c2s"]);
  p.calls[2].resolve({ items: [], total: 0, message_total: 0 });
  await flush();
  assert.equal(p.state().error, null);
  assert.equal(p.state().loading, false);
  assert.equal(p.state().total, 0);
  assert.equal(p.state().messageTotal, 0);
});

test("the pager keeps separate message and row totals through pagination and exchange changes", async () => {
  let state;
  const calls = [];
  const pager = createTrafficStreamPager(
    (...args) => {
      calls.push(args);
      return api.trafficStream(...args);
    },
    (next) => {
      state = next;
    },
  );
  pager.select("x-ws", "c2s");
  await flush();
  assert.equal(state.items.length, 50);
  assert.equal(state.total, 61);
  assert.equal(state.messageTotal, 60);
  assert.ok(state.items.every((item) => item.type !== "meta"));
  pager.loadMore();
  await flush();
  assert.deepEqual(calls[1], ["x-ws", 50, 50, "c2s"]);
  assert.equal(state.items.length, 61);
  assert.equal(state.items.filter((item) => item.type !== "meta").length, 60);
  assert.equal(state.messageTotal, 60);
  assert.equal(state.items.at(-1).type, "meta");
  pager.loadMore();
  assert.equal(calls.length, 2);

  pager.select("x-sse", "");
  assert.equal(state.messageTotal, 0);
  await flush();
  assert.equal(state.total, 3);
  assert.equal(state.messageTotal, 3);
});
