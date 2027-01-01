import assert from "node:assert/strict";
import test from "node:test";
import { decodeKey, deviceLabel, hasKey, opensWithoutTarget, pushSupport } from "./push";

const IPHONE = "Mozilla/5.0 (iPhone; CPU iPhone OS 18_6 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/26.0 Mobile/15E148 Safari/604.1";
const MAC_SAFARI = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/26.0 Safari/605.1.15";
const ANDROID = "Mozilla/5.0 (Linux; Android 10; K) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0.0.0 Mobile Safari/537.36";
const EDGE = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0.0.0 Safari/537.36 Edg/140.0.0.0";

test("an iPhone needs Agentbox on the Home Screen first, and then a recent iOS", () => {
  const phone = { userAgent: IPHONE, touchPoints: 5 };
  assert.equal(pushSupport({ ...phone, installed: false, capable: false }), "needs-install");
  assert.equal(pushSupport({ ...phone, installed: true, capable: false }), "needs-update");
  assert.equal(pushSupport({ ...phone, installed: true, capable: true }), "supported");
});

test("an iPad that says it is a Mac is treated as an iPad, and a Mac isn't", () => {
  assert.equal(pushSupport({ userAgent: MAC_SAFARI, touchPoints: 5, installed: false, capable: false }), "needs-install");
  assert.equal(pushSupport({ userAgent: MAC_SAFARI, touchPoints: 0, installed: false, capable: true }), "supported");
  assert.equal(pushSupport({ userAgent: MAC_SAFARI, touchPoints: 0, installed: false, capable: false }), "unsupported");
});

test("devices have names that a person can tell apart", () => {
  const label = (userAgent: string, touchPoints = 0) => deviceLabel({ userAgent, touchPoints });
  assert.equal(label(IPHONE, 5), "iPhone");
  assert.equal(label(MAC_SAFARI, 5), "iPad");
  assert.equal(label(MAC_SAFARI), "Safari on Mac");
  assert.equal(label(ANDROID, 5), "Chrome on Android");
  assert.equal(label(EDGE), "Edge on Windows");
  assert.equal(label("curl"), "Browser");
});

test("a subscription made with another key is recognised", () => {
  const key = decodeKey("BP-_AAE");
  assert.deepEqual([...key], [4, 255, 191, 0, 1]);
  assert.equal(hasKey(new Uint8Array([4, 255, 191, 0, 1]).buffer, key), true);
  assert.equal(hasKey(new Uint8Array([4, 255, 191, 0, 2]).buffer, key), false);
  assert.equal(hasKey(null, key), false);
});

test("only a plain open offers the newest unread post", () => {
  const opens = (path: string) => {
    const { pathname, search } = new URL(path, "https://agentbox.test");
    return opensWithoutTarget({ pathname, search });
  };
  assert.equal(opens("/threads"), true);
  assert.equal(opens("/connections"), true);
  assert.equal(opens("/threads/thr_1?message=msg_1"), false);
  assert.equal(opens("/threads/thr_1"), false);
  assert.equal(opens("/threads?share=received"), false);
});
