import assert from "node:assert/strict";
import test from "node:test";
import { FakeCaches, ORIGIN, startWorker, type FakeWindow } from "./service-worker-fakes";

const POST = `${ORIGIN}/threads/thr_1?message=msg_1`;
const MESSAGE = JSON.stringify({ web_push: 8030, notification: { title: "Worker hosting", body: "homebox: Done.", navigate: POST } });

function worker(windows: FakeWindow[] = [], edit?: (source: string) => string) {
  return startWorker(new FakeCaches(), { fetch: async () => new Response("") }, edit, windows);
}

test("a message is shown as a notification, also while saved pages are switched off", async () => {
  for (const edit of [undefined, (source: string) => source.replace("SAVED_PAGES = true", "SAVED_PAGES = false")]) {
    const [shown] = await worker([], edit).push(MESSAGE);
    assert.equal(shown.title, "Worker hosting");
    assert.equal(shown.body, "homebox: Done.");
    assert.equal(shown.data?.navigate, POST);
  }
});

test("a message that Safari shows by itself is not shown twice", async () => {
  assert.deepEqual(await worker().push(null, { title: "Worker hosting" }), []);
});

test("a message that can't be read still shows something", async () => {
  for (const text of [null, "not JSON", "{}"]) {
    const shown = await worker().push(text);
    assert.equal(shown.length, 1);
    assert.equal(shown[0].title, "Agentbox");
  }
});

test("a tap opens the post in the window that the person used last", async () => {
  const hidden: FakeWindow = { visibilityState: "hidden" };
  const visible: FakeWindow = { visibilityState: "visible" };
  const focused: FakeWindow = { visibilityState: "visible", focused: true };
  const { closed, opened } = await worker([hidden, visible, focused]).tap(POST);
  assert.equal(closed, true);
  assert.deepEqual(opened, []);
  assert.deepEqual(focused.visited, [POST]);
  await worker([hidden, visible]).tap(POST);
  assert.deepEqual(visible.visited, [POST]);
  await worker([hidden]).tap(POST);
  assert.deepEqual(hidden.visited, [POST]);
});

test("a tap opens a window when none is there or the open one can't be used", async () => {
  assert.deepEqual((await worker().tap(POST)).opened, [POST]);
  assert.deepEqual((await worker([{ controlled: false }]).tap(POST)).opened, [POST]);
  assert.deepEqual((await worker().tap()).opened, [`${ORIGIN}/threads`]);
});

test("a tap never leads to another site", async () => {
  const open: FakeWindow = {};
  assert.deepEqual((await worker([open]).tap("https://example.com/")).opened, []);
  assert.equal(open.visited, undefined);
});
