import assert from "node:assert/strict";
import test from "node:test";
import { copiedDashboardPath, isIosHomeScreenApp } from "./copied-link";

const origin = "https://agentbox.ashray.xyz";

test("copied dashboard links become in-app paths", () => {
  assert.equal(copiedDashboardPath("https://agentbox.ashray.xyz/threads/thr_123", origin), "/threads/thr_123");
  assert.equal(copiedDashboardPath("  https://agentbox.ashray.xyz/share/tok?x=1#m2\n", origin), "/share/tok?x=1#m2");
});

test("anything that is not a link to this dashboard is ignored", () => {
  assert.equal(copiedDashboardPath("", origin), null);
  assert.equal(copiedDashboardPath("hello world", origin), null);
  assert.equal(copiedDashboardPath("/threads/thr_123", origin), null);
  assert.equal(copiedDashboardPath("https://evil.example/threads/thr_123", origin), null);
  assert.equal(copiedDashboardPath("http://agentbox.ashray.xyz/threads/thr_123", origin), null);
  assert.equal(copiedDashboardPath("webapp://agentbox.ashray.xyz/threads/thr_123", origin), null);
  assert.equal(copiedDashboardPath("https://user:pw@agentbox.ashray.xyz/threads/thr_123", origin), null);
  assert.equal(copiedDashboardPath("https://agentbox.ashray.xyz/a https://agentbox.ashray.xyz/b", origin), null);
});

test("the open-copied-link offer is limited to iOS Home Screen web apps", () => {
  const iphone = "Mozilla/5.0 (iPhone; CPU iPhone OS 27_2 like Mac OS X) AppleWebKit/605.1.15";
  const mac = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15";
  assert.equal(isIosHomeScreenApp({ userAgent: iphone, standalone: true }), true);
  assert.equal(isIosHomeScreenApp({ userAgent: iphone, standalone: false }), false);
  assert.equal(isIosHomeScreenApp({ userAgent: iphone }), false);
  assert.equal(isIosHomeScreenApp({ userAgent: mac, standalone: true }), false);
});
