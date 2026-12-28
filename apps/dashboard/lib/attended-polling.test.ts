import assert from "node:assert/strict";
import test, { afterEach, beforeEach } from "node:test";
import { IDLE_AFTER_MS, pollWhileAttended } from "./attended-polling";

const MINUTE = 60_000;

const realNow = Date.now;
const timers = new Map<number, { run: () => void; every: number; next: number }>();
let now = 0;

function wait(ms: number) {
  const until = now + ms;
  for (;;) {
    const [due] = [...timers.values()].sort((a, b) => a.next - b.next);
    if (!due || due.next > until) break;
    now = due.next;
    due.next += due.every;
    due.run();
  }
  now = until;
}

/** A browser window that another one can cover or take the focus from. */
function open({ focused = true } = {}) {
  const page = Object.assign(new EventTarget(), { hidden: false, hasFocus: () => focused });
  const view = Object.assign(new EventTarget(), {
    document: page,
    setInterval(run: () => void, every: number) {
      timers.set(timers.size + 1, { run, every, next: now + every });
      return timers.size;
    },
    clearInterval(id?: number) { if (id) timers.get(id)!.next = Infinity; }
  });
  const checks: number[] = [];
  const signals: AbortSignal[] = [];
  const stop = pollWhileAttended({
    intervalMs: MINUTE,
    check({ awayMs, signal }) { checks.push(awayMs); signals.push(signal); }
  }, view as unknown as Window);
  return {
    stop,
    signals,
    /** The checks since the last look, each as how long nobody was there. */
    checks: () => checks.splice(0),
    send: (type: string, init: object = {}) => view.dispatchEvent(Object.assign(new Event(type), init)),
    focus(on: boolean) { focused = on; view.dispatchEvent(new Event(on ? "focus" : "blur")); },
    loseFocusSilently() { focused = false; },
    hide(on: boolean) { page.hidden = on; page.dispatchEvent(new Event("visibilitychange")); }
  };
}

beforeEach(() => {
  now = 1_000_000;
  timers.clear();
  Date.now = () => now;
});
afterEach(() => { Date.now = realNow; });

test("a page someone is using is checked on every interval", () => {
  const page = open();
  for (let minute = 0; minute < 20; minute += 1) {
    page.send("wheel");
    wait(MINUTE);
  }
  assert.deepEqual(page.checks(), Array(20).fill(0));
  page.stop();
});

test("a visible page beside the window someone works in is left alone until they return", () => {
  const page = open();
  page.focus(false);
  wait(60 * MINUTE);
  page.send("pointermove", { screenX: 5, screenY: 5 });
  assert.deepEqual(page.checks(), []);
  page.focus(true);
  assert.deepEqual(page.checks(), [60 * MINUTE]);
  wait(MINUTE);
  assert.deepEqual(page.checks(), [0]);
  page.stop();
});

test("scrolling a page without giving it the focus counts as reading it", () => {
  const page = open({ focused: false });
  wait(MINUTE);
  page.send("wheel");
  wait(MINUTE);
  assert.deepEqual(page.checks(), [MINUTE, 0]);
  page.focus(false);
  wait(10 * MINUTE);
  assert.deepEqual(page.checks(), []);
  page.stop();
});

test("a page left in front stops being checked, and is checked at the first sign of someone", () => {
  const page = open();
  page.send("pointermove", { screenX: 5, screenY: 5 });
  wait(60 * MINUTE);
  assert.equal(page.checks().length, IDLE_AFTER_MS / MINUTE - 1);
  // The page moved under a resting pointer.
  page.send("pointermove", { screenX: 5, screenY: 5 });
  assert.deepEqual(page.checks(), []);
  page.send("pointermove", { screenX: 6, screenY: 5 });
  assert.equal(page.checks().length, 1);
  page.stop();
});

test("a hidden page is not checked, also when the connection returns", () => {
  const page = open();
  page.hide(true);
  page.send("online");
  wait(10 * MINUTE);
  assert.deepEqual(page.checks(), []);
  page.hide(false);
  // Browsers report both, in either order.
  page.focus(true);
  assert.deepEqual(page.checks(), [10 * MINUTE]);
  page.send("online");
  assert.deepEqual(page.checks(), [0]);
  page.stop();
});

test("a page brought back by the browser counts as long unseen", () => {
  const page = open();
  page.send("pageshow", { persisted: false });
  assert.deepEqual(page.checks(), []);
  page.send("pageshow", { persisted: true });
  assert.deepEqual(page.checks(), [Infinity]);
  page.stop();
});

test("focus moving into a frame of the page is not leaving, and leaving from there is noticed", () => {
  const page = open();
  page.send("blur");
  wait(MINUTE);
  assert.deepEqual(page.checks(), [0]);
  // The window gets no second blur event when its frame had the focus.
  page.loseFocusSilently();
  wait(3 * MINUTE);
  assert.deepEqual(page.checks(), []);
  page.stop();
});

test("nothing is checked once polling has stopped, and a check on its way is called off", () => {
  const page = open();
  wait(MINUTE);
  page.stop();
  assert.equal(page.signals[0].aborted, true);
  page.focus(false);
  page.focus(true);
  wait(10 * MINUTE);
  assert.deepEqual(page.checks(), [0]);
});
