import assert from "node:assert/strict";
import test from "node:test";
import { deletionWarning, removalTime } from "./trash";

test("a deleted thread is removed 30 days later", () => {
  assert.equal(removalTime("2026-12-25T10:00:00.000Z").toISOString(), "2027-01-24T10:00:00.000Z");
});

test("deleting says who loses access, and what does not come back", () => {
  assert.equal(deletionWarning({ teams: [], public: false }).access, "Nobody else has access to it.");
  assert.equal(deletionWarning({ teams: ["Lab"], public: false }).access, "Everyone in Lab loses access at once.");
  assert.equal(deletionWarning({ teams: ["Lab", "Design", "Ops"], public: true }).access, "Everyone in Lab, Design and Ops loses access at once, and the public link stops working.");
  assert.equal(deletionWarning({ teams: [], public: true }).access, "The public link stops working at once.");
  assert.match(deletionWarning({ teams: [], public: true }).restore, /30 days.*link would have to be created again/);
  assert.doesNotMatch(deletionWarning({ teams: ["Lab"], public: false }).restore, /link/);
  assert.match(deletionWarning("unknown").access, /Everyone it is shared with/);
});
