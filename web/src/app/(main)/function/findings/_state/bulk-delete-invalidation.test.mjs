import { QueryClient, QueryObserver } from "@tanstack/react-query";

import { queryKeys } from "@/lib/query/keys";

import { invalidateBulkDeleteQueries } from "./bulk-delete-invalidation.ts";
import assert from "node:assert/strict";
import test from "node:test";

test("bulk delete invalidates the finding lists, stats and deleted finding details", async () => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const statsKey = queryKeys.findingStats();
  const pageKey = queryKeys.findingsPage({ page: 1, pageSize: 20 });
  const findKey = queryKeys.getFinding("1");
  client.setQueryData(statsKey, { total: 2 });
  client.setQueryData(pageKey, { items: [], total: 2 });
  client.setQueryData(findKey, { id: "1" });

  await invalidateBulkDeleteQueries(client, { ids: ["1"] });

  assert.equal(client.getQueryState(statsKey)?.isInvalidated, true);
  assert.equal(client.getQueryState(pageKey)?.isInvalidated, true);
  assert.equal(client.getQueryState(findKey)?.isInvalidated, true);
});

test("bulk delete refreshes stats before the invalidation settles", async () => {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, staleTime: Number.POSITIVE_INFINITY } },
  });
  const statsKey = queryKeys.findingStats();
  client.setQueryData(statsKey, { total: 2 });

  let resolveStats;
  const refreshedStats = new Promise((resolve) => {
    resolveStats = resolve;
  });
  let markStarted;
  const refreshStarted = new Promise((resolve) => {
    markStarted = resolve;
  });
  let calls = 0;
  const observer = new QueryObserver(client, {
    queryKey: statsKey,
    queryFn: async () => {
      calls++;
      markStarted();
      return refreshedStats;
    },
  });
  const unsubscribe = observer.subscribe(() => undefined);

  const invalidation = invalidateBulkDeleteQueries(client, { ids: ["1"] });
  await refreshStarted;
  assert.deepEqual(client.getQueryData(statsKey), { total: 2 });
  assert.equal(client.getQueryState(statsKey)?.isInvalidated, true);
  assert.equal(calls, 1);

  resolveStats({ total: 1 });
  await invalidation;

  assert.deepEqual(client.getQueryData(statsKey), { total: 1 });
  unsubscribe();
});
