import assert from "node:assert/strict";
import test from "node:test";
import {
  addShare,
  draftStorageKey,
  editDraft,
  EMPTY_DRAFT,
  findFiles,
  missingFiles,
  moveDraft,
  needsNewUploads,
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

test("a post can be repeated after a reload, unless its files had not all been uploaded", () => {
  const storage = memoryStorage();
  storeDraft(storage, key, { ...EMPTY_DRAFT, body: "B", postKey: "post", threadId: "thr_new" });
  assert.equal(restoreDraft(storage, key).postKey, "post");
  assert.equal(restoreDraft(storage, key).threadId, "thr_new");
  storeDraft(storage, key, { ...EMPTY_DRAFT, body: "B", fileNames: ["a.txt"], postKey: "post" });
  assert.equal(restoreDraft(storage, key).postKey, undefined);
  assert.deepEqual(restoreDraft(storage, key).fileNames, ["a.txt"]);
  const sent = { ...EMPTY_DRAFT, body: "B", fileNames: ["a.txt"], postKey: "post", uploads: [{ upload_id: "upl_1" }] };
  storeDraft(storage, key, sent);
  const { postKey, uploads } = restoreDraft(storage, key);
  assert.deepEqual({ postKey, uploads }, { postKey: "post", uploads: [{ upload_id: "upl_1" }] });
  // Another post than the one that was sent.
  assert.equal(editDraft(sent, { body: "B2" }).uploads, undefined);
  assert.equal(editDraft(sent, { fileNames: ["a.txt", "b.txt"] }).uploads, undefined);
  storage.setItem(key, JSON.stringify({ ...sent, uploads: [null, 7] }));
  assert.equal(restoreDraft(storage, key).postKey, undefined);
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

const share = (id: string, title: string, text: string, ...files: string[]) => ({ id, title, text, files: files.map((name) => new File(["x"], name)) });

test("a share fills an empty draft, and the next one goes after it", () => {
  const first = addShare(EMPTY_DRAFT, share("s1", "A page", "https://example.com", "a.png"));
  assert.deepEqual(first, { title: "A page", body: "https://example.com", fileNames: ["a.png"], shareIds: ["s1"] });
  const second = addShare({ ...first, postKey: "post", threadKey: "thread" }, share("s2", "Another", "more", "b.png"));
  assert.deepEqual(second, { title: "A page", body: "https://example.com\n\nAnother\n\nmore", fileNames: ["a.png", "b.png"], shareIds: ["s1", "s2"], threadKey: "thread" });
  const storage = memoryStorage();
  storeDraft(storage, key, second);
  assert.deepEqual(restoreDraft(storage, key).shareIds, ["s1", "s2"]);
});

test("a draft moved to an existing thread goes after what is there, with its title as text", () => {
  const from = addShare(EMPTY_DRAFT, share("s1", "A page", "https://example.com", "a.png"));
  assert.deepEqual(moveDraft({ ...from, threadId: "thr_new", threadKey: "k" }, EMPTY_DRAFT), { title: "", body: "A page\n\nhttps://example.com", fileNames: ["a.png"], shareIds: ["s1"] });
  assert.equal(moveDraft(from, { ...EMPTY_DRAFT, body: "Started here" }).body, "Started here\n\nA page\n\nhttps://example.com");
  assert.equal(moveDraft({ ...EMPTY_DRAFT, title: "Hello", body: "Hello there" }, EMPTY_DRAFT).body, "Hello there");
});

test("files are found again by name, and the others are missing", () => {
  const [one, two, other] = [{ name: "image.jpg", n: 1 }, { name: "image.jpg", n: 2 }, { name: "other.txt", n: 3 }];
  assert.deepEqual(findFiles(["image.jpg", "image.jpg", "gone.txt"], [one, other, two]), [one, two]);
  assert.deepEqual(missingFiles(["image.jpg", "image.jpg", "gone.txt"], [one]), ["image.jpg", "gone.txt"]);
  assert.deepEqual(missingFiles(["image.jpg"], [one]), []);
});

test("files are sent again when their uploads are gone, but not while an earlier try is using them", () => {
  assert.equal(needsNewUploads("UPLOAD_UNAVAILABLE"), true);
  assert.equal(needsNewUploads("UPLOAD_NOT_MATERIALIZED"), true);
  assert.equal(needsNewUploads("UPLOAD_FINALIZING"), false);
  assert.equal(needsNewUploads("PAYLOAD_TOO_LARGE"), false);
  assert.equal(needsNewUploads(undefined), false);
});
