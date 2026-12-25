import assert from "node:assert/strict";
import test from "node:test";
import { IDBFactory } from "fake-indexeddb";
import { BOARD_PATH, MAX_OPENED_THREADS, OfflineStore, threadVersion } from "./offline-store";

const ANN = { user_id: "usr_ann", actor_name: "Web dashboard" };
const BEN = { user_id: "usr_ben", actor_name: "Web dashboard" };

const viewPath = (id: string) => `/api/threads/${id}/view`;
const view = (id: string, updatedAt = "1") => ({ thread: { id, updated_at: updatedAt, messages: [] } });

async function newStore() {
  const factory = new IDBFactory();
  const store = new OfflineStore(() => factory);
  await store.signIn(ANN);
  return { store, factory };
}

/** Everything in the database, as text. */
async function contents(factory: IDBFactory) {
  const database = await new Promise<IDBDatabase>((resolve) => {
    const request = factory.open("agentbox-offline");
    request.onsuccess = () => resolve(request.result);
  });
  const names = [...database.objectStoreNames];
  const all = await Promise.all(names.flatMap((name) => ["getAllKeys", "getAll"].map((method) => new Promise((resolve) => {
    const request = database.transaction(name).objectStore(name)[method as "getAll"]();
    request.onsuccess = () => resolve(request.result);
  }))));
  database.close();
  return all.flat();
}

test("a saved thread is read back with the time it was saved", async () => {
  const { store } = await newStore();
  const before = Date.now();
  await store.save(ANN.user_id, viewPath("t1"), view("t1"));
  const copy = await store.read(ANN.user_id, viewPath("t1"));
  assert.deepEqual(copy?.data, view("t1"));
  assert.ok(copy && copy.savedAt >= before);
  assert.equal((await store.versions(ANN.user_id))?.get("t1"), threadVersion(view("t1").thread));
});

test("a renamed thread no longer matches its saved copy", async () => {
  const { store } = await newStore();
  const listed = { id: "t1", title: "Before", updated_at: "1" };
  await store.save(ANN.user_id, viewPath("t1"), { thread: { ...listed, messages: [] } });
  const saved = (await store.versions(ANN.user_id))?.get("t1");
  assert.equal(saved, threadVersion(listed));
  assert.notEqual(saved, threadVersion({ ...listed, title: "After" }));
});

test("search results and other filters are not saved", async () => {
  const { store } = await newStore();
  await store.save(ANN.user_id, "/api/threads?limit=50&query=x", { threads: [] });
  assert.equal(await store.read(ANN.user_id, "/api/threads?limit=50&query=x"), undefined);
});

test("signing out leaves nothing in the database", async () => {
  const { store, factory } = await newStore();
  await store.save(ANN.user_id, BOARD_PATH, { threads: [{ id: "t1" }] });
  await store.save(ANN.user_id, viewPath("t1"), view("t1"));
  await store.noteOpened(ANN.user_id, "t1");
  await store.wipe();
  assert.deepEqual(await contents(factory), []);
  // An answer that was still on its way when they signed out.
  await store.save(ANN.user_id, viewPath("t2"), view("t2"));
  assert.deepEqual(await contents(factory), []);
});

test("a second person sees nothing of the first, and it is deleted", async () => {
  const { store, factory } = await newStore();
  await store.save(ANN.user_id, viewPath("t1"), view("t1"));
  await store.signIn(BEN);
  assert.equal(await store.read(BEN.user_id, viewPath("t1")), undefined);
  assert.equal(await store.read(ANN.user_id, viewPath("t1")), undefined);
  // Another tab that still thinks it is the first person's.
  await store.save(ANN.user_id, viewPath("t2"), view("t2"));
  assert.ok(!JSON.stringify(await contents(factory)).includes("usr_ann"));
});

test("between signing in and knowing who it is, nothing can be read", async () => {
  const { store } = await newStore();
  await store.save(ANN.user_id, viewPath("t1"), view("t1"));
  await store.forgetPerson();
  assert.equal(await store.person(), undefined);
  assert.equal(await store.read(ANN.user_id, viewPath("t1")), undefined);
  await store.signIn(ANN);
  assert.deepEqual((await store.read(ANN.user_id, viewPath("t1")))?.data, view("t1"));
});

test("removing a thread takes its settings and its row on the board with it", async () => {
  const { store } = await newStore();
  await store.save(ANN.user_id, BOARD_PATH, { threads: [{ id: "t1" }, { id: "t2" }], page: { limit: 50 } });
  await store.save(ANN.user_id, viewPath("t1"), view("t1"));
  await store.save(ANN.user_id, "/api/threads/t1/display-preference", { preference: {} });
  await store.remove(ANN.user_id, viewPath("t1"));
  assert.equal(await store.read(ANN.user_id, viewPath("t1")), undefined);
  assert.equal(await store.read(ANN.user_id, "/api/threads/t1/display-preference"), undefined);
  assert.equal((await store.versions(ANN.user_id))?.has("t1"), false);
  assert.deepEqual((await store.read(ANN.user_id, BOARD_PATH))?.data, { threads: [{ id: "t2" }], page: { limit: 50 } });
});

test("pruning keeps the newest and the last opened, and drops the least recently opened first", async (context) => {
  const realNow = Date.now;
  context.after(() => { Date.now = realNow; });
  const { store } = await newStore();
  for (let index = 0; index < MAX_OPENED_THREADS + 2; index++) {
    Date.now = () => 1000 + index;
    await store.save(ANN.user_id, viewPath(`opened${index}`), view(`opened${index}`));
    await store.noteOpened(ANN.user_id, `opened${index}`);
  }
  // Saved again by the background, which isn't opening it.
  Date.now = () => 9999;
  await store.save(ANN.user_id, viewPath("opened1"), view("opened1", "2"));
  await store.save(ANN.user_id, viewPath("newest"), view("newest"));
  await store.save(ANN.user_id, viewPath("neverOpened"), view("neverOpened"));
  await store.prune(ANN.user_id, ["newest", "opened0"]);
  const left = await store.versions(ANN.user_id);
  assert.equal(left?.size, MAX_OPENED_THREADS + 2);
  assert.deepEqual(["newest", "opened0", "opened1", "opened2", "neverOpened"].map((id) => left?.has(id)), [true, true, false, true, false]);
  assert.equal(await store.read(ANN.user_id, viewPath("neverOpened")), undefined);
});

test("a browser without storage reads as an empty one", async () => {
  const store = new OfflineStore(() => { throw new Error("The operation is insecure."); });
  await store.signIn(ANN);
  await store.save(ANN.user_id, viewPath("t1"), view("t1"));
  assert.equal(await store.person(), undefined);
  assert.equal(await store.versions(ANN.user_id), undefined);
});
