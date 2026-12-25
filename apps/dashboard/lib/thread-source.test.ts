import assert from "node:assert/strict";
import test from "node:test";
import { threadSource } from "./thread-source";

test("the names Agentbox gives its own sources have an icon", () => {
  assert.equal(threadSource("Web dashboard"), "dashboard");
  assert.equal(threadSource("Claude"), "claude");
  assert.equal(threadSource("ChatGPT"), "chatgpt");
  assert.equal(threadSource("Local CLI"), "cli");
});

test("any other name stays in words", () => {
  for (const name of ["Claude Code", "Codex", "Raycast", "homebox", "constructor", "", undefined]) {
    assert.equal(threadSource(name), undefined);
  }
});
