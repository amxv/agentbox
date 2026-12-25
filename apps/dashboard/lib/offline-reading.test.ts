import assert from "node:assert/strict";
import test from "node:test";
import { IDBFactory } from "fake-indexeddb";

const PATH = "/api/threads/t1/view";
const thread = { thread: { id: "t1", updated_at: "1", messages: [] } };

let answer: () => Response = () => Response.json(thread);
Object.assign(globalThis, { window: globalThis, indexedDB: new IDBFactory(), fetch: async () => answer() });

const { ApiError, clearCache, fetchCached, fetchOrSaved, UnauthorizedError } = await import("../app/components/api-cache");
const { NoAnswerError } = await import("../app/components/api-fetch");
const { awaitNewPerson, confirmPerson, readSavedCopy, recallPerson } = await import("../app/components/saved-copies");

const noConnection = () => { throw new TypeError("Failed to fetch"); };

/** A fresh start of the app: nothing in memory, and the copy on the device is all there is. */
async function openSaved() {
  clearCache();
  answer = noConnection;
  return fetchOrSaved(PATH);
}

async function saveThread(userId: string) {
  answer = () => Response.json(thread);
  await confirmPerson({ user_id: userId, actor_name: "Web dashboard" });
  await fetchCached(PATH);
  while (!await readSavedCopy(PATH)) await new Promise((resolve) => setTimeout(resolve, 1));
}

/** Copies are removed in the background, after the screen has its answer. */
async function untilRemoved() {
  for (let left = 200; left > 0 && await readSavedCopy(PATH); left--) await new Promise((resolve) => setTimeout(resolve, 1));
}

test("a saved copy is used when there is no answer, and says when it was saved", async () => {
  await saveThread("ann");
  const { data, savedAt } = await openSaved();
  assert.deepEqual(data, thread);
  assert.ok(savedAt);
  answer = () => Response.json(thread);
  assert.equal((await fetchOrSaved(PATH)).savedAt, undefined);
});

test("an answer that says no is not replaced by a copy", async () => {
  await saveThread("ann");
  answer = () => Response.json({ error: "Broken" }, { status: 500 });
  await assert.rejects(fetchOrSaved(PATH), (err) => err instanceof ApiError && err.status === 500);
  assert.ok((await openSaved()).savedAt);
});

test("an answer that breaks off counts as none, and doesn't replace the copy", async () => {
  await saveThread("ann");
  clearCache();
  answer = () => new Response('{"thread":{"id"');
  assert.deepEqual((await fetchOrSaved(PATH)).data, thread);
});

test("a 403 or 404 removes the copy", async () => {
  for (const status of [403, 404]) {
    await saveThread("ann");
    answer = () => Response.json({ error: "No" }, { status });
    await assert.rejects(fetchOrSaved(PATH));
    await untilRemoved();
    await assert.rejects(openSaved(), NoAnswerError);
  }
});

test("a 401 removes everything, and nobody is remembered", async () => {
  await saveThread("ann");
  answer = () => Response.json({ error: "Unauthorized" }, { status: 401 });
  await assert.rejects(fetchOrSaved(PATH), UnauthorizedError);
  await assert.rejects(openSaved(), NoAnswerError);
  assert.equal(await recallPerson(), null);
});

test("without a connection the last person is remembered, with their copies", async () => {
  await saveThread("ann");
  assert.equal((await recallPerson())?.user_id, "ann");
  assert.deepEqual((await openSaved()).data, thread);
});

test("someone else who signs in gets none of the copies", async () => {
  await saveThread("ann");
  await awaitNewPerson();
  await confirmPerson({ user_id: "ben", actor_name: "Web dashboard" });
  await assert.rejects(openSaved(), NoAnswerError);
});
