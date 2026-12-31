import { createTaskSheetReducer, initialCreateTaskSheetState } from "./create-task-sheet.reducer.ts";
import assert from "node:assert/strict";
import test from "node:test";

const reduce = (actions, state = initialCreateTaskSheetState) => actions.reduce(createTaskSheetReducer, state);

test("defaults to goal mode and turbo enabled", () => {
  assert.equal(initialCreateTaskSheetState.form.taskMode, "goal");
  assert.equal(initialCreateTaskSheetState.form.turbo, true);
});

test("taskCreated resets taskMode and turbo to defaults", () => {
  const draft = reduce([
    { type: "openChanged", open: true },
    { type: "formFieldChanged", patch: { taskMode: "ctf", turbo: false } },
  ]);
  const s = reduce([{ type: "taskCreated", submitted: draft.form }], draft);
  assert.equal(s.open, false);
  assert.equal(s.form.taskMode, "goal");
  assert.equal(s.form.turbo, true);
});

test("worker memory profile defaults standard, can select heavy only when available, and resets on taskCreated", () => {
  assert.equal(initialCreateTaskSheetState.form.workerMemoryProfile, "standard");
  const unavailable = reduce([
    { type: "workerMemoryProfilesLoaded", heavyAvailable: false },
    { type: "formFieldChanged", patch: { workerMemoryProfile: "heavy" } },
  ]);
  assert.equal(unavailable.form.workerMemoryProfile, "standard");
  const available = reduce([
    { type: "workerMemoryProfilesLoaded", heavyAvailable: true, standardMiB: 4096, heavyMiB: 6144 },
    { type: "formFieldChanged", patch: { workerMemoryProfile: "heavy" } },
  ]);
  assert.equal(available.form.workerMemoryProfile, "heavy");
  assert.equal(available.options.workerMemoryProfiles.heavyMiB, 6144);
  const reopened = reduce(
    [
      { type: "openChanged", open: true },
      { type: "formFieldChanged", patch: { name: "new draft" } },
    ],
    available,
  );
  assert.equal(reopened.options.workerMemoryProfiles.heavyAvailable, false);
  assert.equal(reopened.form.workerMemoryProfile, "heavy");
  const reset = reduce([{ type: "taskCreated", submitted: available.form }], available);
  assert.equal(reset.form.workerMemoryProfile, "standard");
  const revoked = reduce([{ type: "workerMemoryProfilesLoaded", heavyAvailable: false }], available);
  assert.equal(revoked.form.workerMemoryProfile, "standard");
});

test("late creation success does not discard edits in this or a reopened drawer", () => {
  const submitted = reduce([
    { type: "openChanged", open: true },
    { type: "formFieldChanged", patch: { name: "first" } },
    { type: "request/started", key: "create" },
  ]);
  for (const reopen of [false, true]) {
    const next = reduce(
      [
        ...(reopen
          ? [
              { type: "openChanged", open: false },
              { type: "openChanged", open: true },
            ]
          : []),
        { type: "workerMemoryProfilesLoaded", heavyAvailable: true },
        { type: "formFieldChanged", patch: { name: "next", workerMemoryProfile: "heavy" } },
        { type: "taskCreated", submitted: submitted.form },
        { type: "request/finished", key: "create" },
      ],
      submitted,
    );
    assert.equal(next.open, true);
    assert.equal(next.form.name, "next");
    assert.equal(next.form.workerMemoryProfile, "heavy");
    assert.equal(next.requests.create.pending, false);
  }
});

test("a completed submission clears an unchanged draft after reopening", () => {
  const draft = reduce([
    { type: "openChanged", open: true },
    { type: "formFieldChanged", patch: { name: "already submitted" } },
  ]);
  const next = reduce(
    [
      { type: "openChanged", open: false },
      { type: "openChanged", open: true },
      { type: "taskCreated", submitted: draft.form, reopened: true },
    ],
    draft,
  );
  assert.equal(next.open, true);
  assert.equal(next.form.name, "");
});

test("capability loss after reopening only preserves user edits made since submission", () => {
  const draft = reduce([
    { type: "openChanged", open: true },
    { type: "workerMemoryProfilesLoaded", heavyAvailable: true },
    { type: "formFieldChanged", patch: { name: "sent", workerMemoryProfile: "heavy" } },
    { type: "credentialAdded" },
    { type: "request/started", key: "create" },
  ]);
  const reopened = reduce(
    [
      { type: "openChanged", open: false },
      { type: "openChanged", open: true },
    ],
    draft,
  );
  const finish = (state) =>
    reduce(
      [
        { type: "workerMemoryProfilesLoaded", heavyAvailable: false },
        { type: "taskCreated", submitted: draft.form, reopened: true },
      ],
      state,
    );
  const clean = finish(reopened);
  assert.equal(clean.open, true);
  assert.equal(clean.form.name, "");
  assert.deepEqual(clean.form.credentials, []);
  const edited = finish(reduce([{ type: "formFieldChanged", patch: { name: "next" } }], reopened));
  assert.equal(edited.form.name, "next");
  assert.equal(edited.form.workerMemoryProfile, "standard");
});

test("undoing edits while creating leaves no submitted draft to send twice", () => {
  const sent = reduce([
    { type: "openChanged", open: true },
    { type: "workerMemoryProfilesLoaded", heavyAvailable: true },
    {
      type: "formFieldChanged",
      patch: { name: "First", goal: "demo", description: "sample", workerMemoryProfile: "heavy" },
    },
    { type: "request/started", key: "create" },
  ]);
  for (const reopen of [false, true]) {
    const next = reduce(
      [
        { type: "formFieldChanged", patch: { name: "Second" } },
        { type: "credentialAdded" },
        ...(reopen
          ? [
              { type: "openChanged", open: false },
              { type: "openChanged", open: true },
              { type: "workerMemoryProfilesLoaded", heavyAvailable: false },
            ]
          : []),
        { type: "credentialRemoved", index: 0 },
        { type: "formFieldChanged", patch: { name: "First" } },
        { type: "taskCreated", submitted: sent.form, reopened: reopen },
      ],
      sent,
    );
    assert.equal(next.form.description, "");
    assert.equal(next.form.goal, "");
    assert.equal(next.open, reopen);
  }
});
