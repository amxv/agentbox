import assert from "node:assert/strict";
import test from "node:test";
import { threadWebUrl } from "./thread-links";

test("web thread URLs are HTTPS URLs into the dashboard", () => {
  assert.equal(threadWebUrl("https://agentbox.ashray.xyz", "thr_123"),
    "https://agentbox.ashray.xyz/threads/thr_123");
  assert.equal(threadWebUrl("https://agentbox.example", "thr with/slash"),
    "https://agentbox.example/threads/thr%20with%2Fslash");
});

test("link builders reject invalid or empty inputs", () => {
  assert.throws(() => threadWebUrl("javascript:alert(1)", "thr_1"));
  assert.throws(() => threadWebUrl("https://alice:password@example.com", "thr_1"));
  assert.throws(() => threadWebUrl("https://agentbox.example", "   "));
});
