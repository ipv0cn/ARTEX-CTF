import { initialOverviewTabState, overviewTabReducer } from "./overview-tab.reducer.ts";
import assert from "node:assert/strict";
import test from "node:test";

const reduce = (actions, state = initialOverviewTabState) => actions.reduce(overviewTabReducer, state);

test("scope form tracks optional port, clears it for non-port kinds, and resets on add", () => {
  const withPort = reduce([
    { type: "scopeFormChanged", patch: { kind: "subdomain", value: "api.example.com", port: "8443" } },
  ]);
  assert.deepEqual(withPort.scope.form, { kind: "subdomain", value: "api.example.com", port: "8443" });

  const switchedToICP = reduce([{ type: "scopeFormChanged", patch: { kind: "icp" } }], withPort);
  assert.equal(switchedToICP.scope.form.port, "");

  const added = reduce([{ type: "scopeAdded" }], withPort);
  assert.deepEqual(added.scope.form, { kind: "subdomain", value: "", port: "" });
});
