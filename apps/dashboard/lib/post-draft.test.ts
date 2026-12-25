import assert from "node:assert/strict";
import test from "node:test";
import {
  draftStorageKey,
  editDraft,
  EMPTY_DRAFT,
  NEW_THREAD_SLOT,
  removeDrafts,
  removePostedDraft,
  restoreDraft,
  storeDraft
} from "./post-draft";

function memoryStorage() {
  const values = new Map<string, string>();
  return {
    get length() { return values.size; },
    key: (index: number) => [...values.keys()][index] ?? null,
    getItem: (key: string) => values.get(key) ?? null,
    setItem: (key: string, value: string) => { values.set(key, value); },
    removeItem: (key: string) => { values.delete(key); }
  };
}

const key = draftStorageKey("usr_1", "thr_1");

test("a draft survives a reload, separately per person and thread", () => {
  const storage = memoryStorage();
  storeDraft(storage, key, { ...EMPTY_DRAFT, body: "half a thought" });
  assert.equal(restoreDraft(storage, key).body, "half a thought");
  assert.equal(restoreDraft(storage, draftStorageKey("usr_2", "thr_1")).body, "");
  assert.equal(restoreDraft(storage, draftStorageKey("usr_1", NEW_THREAD_SLOT)).body, "");
});

test("an emptied draft leaves nothing behind", () => {
  const storage = memoryStorage();
  storeDraft(storage, key, { ...EMPTY_DRAFT, body: "text" });
  storeDraft(storage, key, { ...EMPTY_DRAFT, body: "  " });
  assert.equal(storage.length, 0);
});

test("the same content keeps its key, and changed content loses it", () => {
  const draft = { ...EMPTY_DRAFT, title: "T", body: "B", threadKey: "thread", postKey: "post" };
  assert.deepEqual(editDraft(draft, { body: "B", title: "T" }), draft);
  assert.equal(editDraft(draft, { body: "B2" }).postKey, undefined);
  assert.equal(editDraft(draft, { body: "B2" }).threadKey, "thread");
  assert.equal(editDraft(draft, { title: "T2" }).threadKey, undefined);
  assert.equal(editDraft(draft, { fileNames: ["a.txt"] }).postKey, undefined);
});

test("a text post can be repeated after a reload, but one with files can't", () => {
  const storage = memoryStorage();
  storeDraft(storage, key, { ...EMPTY_DRAFT, body: "B", postKey: "post", threadId: "thr_new" });
  assert.equal(restoreDraft(storage, key).postKey, "post");
  assert.equal(restoreDraft(storage, key).threadId, "thr_new");
  storeDraft(storage, key, { ...EMPTY_DRAFT, body: "B", fileNames: ["a.txt"], postKey: "post" });
  assert.equal(restoreDraft(storage, key).postKey, undefined);
  assert.deepEqual(restoreDraft(storage, key).fileNames, ["a.txt"]);
});

test("posting clears only the draft that was posted", () => {
  const storage = memoryStorage();
  storeDraft(storage, key, { ...EMPTY_DRAFT, body: "newer", postKey: "second" });
  removePostedDraft(storage, key, "first");
  assert.equal(restoreDraft(storage, key).body, "newer");
  removePostedDraft(storage, key, "second");
  assert.equal(storage.length, 0);
});

test("signing out removes every draft and nothing else", () => {
  const storage = memoryStorage();
  storage.setItem("agentbox_theme", "dark");
  storeDraft(storage, key, { ...EMPTY_DRAFT, body: "one" });
  storeDraft(storage, draftStorageKey("usr_2", NEW_THREAD_SLOT), { ...EMPTY_DRAFT, title: "two" });
  removeDrafts(storage);
  assert.equal(storage.length, 1);
  assert.equal(storage.getItem("agentbox_theme"), "dark");
});

test("another person signing in removes the drafts of the one before", () => {
  const storage = memoryStorage();
  storeDraft(storage, key, { ...EMPTY_DRAFT, body: "one" });
  storeDraft(storage, draftStorageKey("usr_2", "thr_1"), { ...EMPTY_DRAFT, body: "two" });
  removeDrafts(storage, "usr_2");
  assert.equal(restoreDraft(storage, key).body, "");
  assert.equal(restoreDraft(storage, draftStorageKey("usr_2", "thr_1")).body, "two");
});

test("an unreadable draft counts as empty", () => {
  const storage = memoryStorage();
  storage.setItem(key, "{not json");
  assert.deepEqual(restoreDraft(storage, key), EMPTY_DRAFT);
});
