import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";
import manifest from "../app/manifest";
import { dropOthersShares, readSharedFiles, removeAllShares, removeShares, SHARE_PARAM, SHARE_TARGET, SHARES_CACHE, takeNewShares, type Share } from "./pending-shares";
import { FakeCaches, startWorker } from "./service-worker-fakes";

function form(fields: Record<string, string>, ...files: File[]) {
  const data = new FormData();
  for (const [name, value] of Object.entries(fields)) data.set(name, value);
  for (const file of files) data.append("files", file);
  return data;
}

function newDevice(edit?: (source: string) => string) {
  const caches = new FakeCaches();
  const worker = startWorker(caches, { fetch: async () => { throw new TypeError("Failed to fetch"); } }, edit);
  return {
    caches,
    share: (data: FormData) => worker.send(SHARE_TARGET, data),
    async take(userId = "usr_1") {
      const taken: Share[] = [];
      await takeNewShares(caches, userId, (share) => taken.push(share));
      return taken;
    }
  };
}

test("a share is kept with its files, and opens the board", async () => {
  const { caches, share, take } = newDevice();
  const answer = await share(form(
    { title: " A\r\ntitle ", text: "one\r\ntwo", url: "https://example.com/a" },
    new File(["hello"], "note.txt", { type: "text/plain" }),
    new File([new Uint8Array([0, 255, 13, 10])], "photo.png", { type: "image/png" })
  ));
  assert.equal(answer?.status, 303);
  assert.ok(answer?.headers.get("location")?.endsWith(`/threads?${SHARE_PARAM}=received`));
  const [shared] = await take();
  assert.equal(shared.title, "A title");
  assert.equal(shared.text, "one\ntwo\n\nhttps://example.com/a");
  const files = await readSharedFiles(caches, [shared.id]);
  assert.deepEqual(files.map((file) => file.name), ["note.txt", "photo.png"]);
  assert.equal(files[1].type, "image/png");
  assert.deepEqual([...new Uint8Array(await files[1].arrayBuffer())], [0, 255, 13, 10]);
});

test("a link that the text has already is not repeated", async () => {
  const { share, take } = newDevice();
  await share(form({ text: "Read https://example.com/a now", url: "https://example.com/a" }));
  assert.equal((await take())[0].text, "Read https://example.com/a now");
});

test("sharing works with the saved pages switched off", async () => {
  const { share, take } = newDevice((source) => source.replace("const SAVED_PAGES = true;", "const SAVED_PAGES = false;"));
  await share(form({ text: "hello" }));
  assert.equal((await take()).length, 1);
});

test("a share that can't be kept says so", async () => {
  const { caches, share } = newDevice();
  caches.open = async () => { throw new DOMException("Full", "QuotaExceededError"); };
  assert.ok((await share(form({ text: "hello" })))?.headers.get("location")?.endsWith(`/threads?${SHARE_PARAM}=failed`));
});

test("each share is taken once, oldest first, and its files stay until it is removed", async () => {
  const { caches, share, take } = newDevice();
  await share(form({ text: "first" }, new File(["a"], "a.txt")));
  await share(form({ text: "second" }));
  const [first, second] = await take();
  assert.deepEqual([first.text, second.text], ["first", "second"]);
  assert.deepEqual(await take(), []);
  await share(form({ text: "third" }));
  assert.deepEqual((await take()).map(({ text }) => text), ["third"]);
  assert.equal((await readSharedFiles(caches, [first.id])).length, 1);
  await removeShares(caches, [first.id]);
  assert.deepEqual(await readSharedFiles(caches, [first.id]), []);
  assert.deepEqual(await take(), []);
});

test("a share that can't be written to a draft is dropped, and later ones still arrive", async () => {
  const { caches, share, take } = newDevice();
  await share(form({ text: "too long" }));
  await assert.rejects(takeNewShares(caches, "usr_1", () => { throw new Error("full"); }));
  await share(form({ text: "short" }));
  assert.deepEqual((await take()).map(({ text }) => text), ["short"]);
});

test("a share waits for whoever signs in, and then belongs to that person", async () => {
  const { caches, share, take } = newDevice();
  await share(form({ text: "while signed out" }));
  await dropOthersShares(caches, "usr_1");
  const [taken] = await take("usr_1");
  assert.equal(taken.text, "while signed out");
  await share(form({ text: "after the session ended" }));
  assert.deepEqual((await take("usr_2")).map(({ text }) => text), ["after the session ended"]);
  assert.deepEqual(await readSharedFiles(caches, [taken.id]), []);
  assert.deepEqual(await take("usr_1"), []);
});

test("signing out removes every share", async () => {
  const { caches, share, take } = newDevice();
  await share(form({ text: "hello" }));
  await removeAllShares(caches);
  assert.deepEqual(await caches.keys(), []);
  assert.deepEqual(await take(), []);
});

test("the service worker, the page and the manifest agree on the names", () => {
  const source = readFileSync(new URL("../public/sw.js", import.meta.url), "utf8");
  for (const name of [SHARES_CACHE, SHARE_TARGET, SHARE_PARAM]) assert.ok(source.includes(`"${name}"`), name);
  assert.equal(manifest().share_target?.action, SHARE_TARGET);
  assert.deepEqual(manifest().share_target?.params, { title: "title", text: "text", url: "url", files: [{ name: "files", accept: ["*/*"] }] });
});
