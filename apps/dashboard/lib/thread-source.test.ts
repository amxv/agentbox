import assert from "node:assert/strict";
import test from "node:test";
import { isFromCli, threadSource } from "./thread-source";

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

test("a key with a name of its own gets the CLI icon, unless it is named after another app", () => {
  for (const name of ["homebox", "Claude Code", "Local CLI", undefined]) assert.equal(isFromCli(name, "api_key"), true, name);
  for (const name of ["Claude", "ChatGPT", "raycast", "Web dashboard"]) assert.equal(isFromCli(name, "api_key"), false, name);
  for (const via of ["dashboard", "raycast", "assistant", undefined] as const) assert.equal(isFromCli("homebox", via), false, via);
});
