import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";
import { BOARD_PAGE, COMPLETE, deletePages, savePages, THREAD_PAGE } from "./saved-pages";
import { FakeCaches, ORIGIN, startWorker } from "./service-worker-fakes";

/** A server with one deploy live. Scripts of other deploys are gone, as they are after a real one. */
function newServer() {
  const server = {
    deploy: "one",
    online: true,
    broken: "",
    requests: [] as string[],
    async fetch(input: string | { url: string }) {
      const { pathname } = new URL(typeof input === "string" ? input : input.url, ORIGIN);
      server.requests.push(pathname);
      if (!server.online) throw new TypeError("Failed to fetch");
      if (pathname === server.broken) return new Response("", { status: 500 });
      const page = pathname === BOARD_PAGE ? "board" : pathname.startsWith("/threads/") ? "thread" : null;
      if (page) return new Response(`<script src="/_next/static/chunks/${page}-${server.deploy}.js"></script><script>push("[\\"/_next/static/chunks/lazy-${page}-${server.deploy}.js\\"]")</script>`);
      if (pathname.startsWith("/_next/") && !pathname.includes(`-${server.deploy}.`)) return new Response("", { status: 404 });
      return new Response(`${pathname} from the network`);
    }
  };
  return server;
}

function newDevice() {
  const caches = new FakeCaches();
  const server = newServer();
  const browser = { caches, fetch: (url: string) => server.fetch(url) };
  return { caches, server, browser, worker: startWorker(caches, server), save: (stillWanted = () => true) => savePages(browser, async () => stillWanted()) };
}

test("with no connection, one saved page opens any thread, with its scripts", async () => {
  const { server, worker, save } = newDevice();
  await save();
  server.online = false;
  assert.match(await worker.get("/threads?share=1") ?? "", /board-one\.js/);
  assert.match(await worker.get("/threads/thr_never_opened?message=msg_1") ?? "", /thread-one\.js/);
  for (const script of ["board-one", "lazy-board-one", "thread-one", "lazy-thread-one"]) {
    assert.match(await worker.get(`/_next/static/chunks/${script}.js`, { mode: "no-cors" }) ?? "", /from the network/);
  }
  assert.ok(await worker.get("/brands/claude.svg", { mode: "no-cors" }));
});

test("with a connection, pages come from the network, so a deploy shows at once", async () => {
  const { server, worker, save } = newDevice();
  await save();
  server.deploy = "two";
  assert.match(await worker.get("/threads") ?? "", /board-two\.js/);
  assert.match(await worker.get("/threads/thr_1") ?? "", /thread-two\.js/);
});

test("a deploy replaces the set, and the same deploy isn't saved twice", async () => {
  const { caches, server, worker, save } = newDevice();
  await save();
  server.deploy = "two";
  await save();
  assert.equal((await caches.keys()).length, 1);
  server.requests.length = 0;
  await save();
  assert.deepEqual(server.requests, [BOARD_PAGE]);
  server.online = false;
  assert.match(await worker.get("/threads/thr_1") ?? "", /thread-two\.js/);
});

test("the old set survives an update that is interrupted, and the next one finishes it", async () => {
  const { caches, server, worker, save } = newDevice();
  await save();
  server.deploy = "two";
  server.broken = "/_next/static/chunks/thread-two.js";
  await assert.rejects(save());
  server.online = false;
  assert.match(await worker.get("/threads") ?? "", /board-one\.js/);
  assert.match(await worker.get("/threads/thr_1") ?? "", /thread-one\.js/);
  assert.ok(await worker.get("/_next/static/chunks/thread-one.js", { mode: "no-cors" }));

  server.online = true;
  server.broken = "";
  await save();
  server.online = false;
  assert.equal((await caches.keys()).length, 1);
  assert.match(await worker.get("/threads/thr_1") ?? "", /thread-two\.js/);
});

test("signing out leaves no pages, also when they were still being saved", async () => {
  const { caches, browser, save } = newDevice();
  await save();
  await deletePages(browser);
  assert.deepEqual(await caches.keys(), []);
  let asked = 0;
  await save(() => ++asked === 1);
  assert.ok(asked > 1);
  assert.deepEqual(await caches.keys(), []);
});

test("everything but the board, threads and their files is left alone", async () => {
  const { server, worker, save } = newDevice();
  await save();
  server.requests.length = 0;
  for (const path of ["/", "/login", "/connections", "/share/token", "/threads/thr_1/more", "/api/oauth/authorize", "https://elsewhere.test/threads"]) {
    assert.equal(await worker.get(path), undefined, path);
  }
  assert.equal(await worker.get("/api/threads?limit=50", { mode: "cors" }), undefined);
  assert.equal(await worker.get("/threads?_rsc=1", { mode: "cors" }), undefined);
  assert.equal(await worker.get("/threads", { method: "POST" }), undefined);
  assert.deepEqual(server.requests, []);
});

test("switched off, it serves no pages, deletes the saved pages and lets no more be saved", async () => {
  const { caches, server, save } = newDevice();
  await save();
  const off = startWorker(caches, server, (source) => source.replace("const SAVED_PAGES = true;", "const SAVED_PAGES = false;"));
  await off.activate();
  for (const path of ["/threads", "/threads/thr_1", "/_next/static/chunks/board-one.js"]) assert.equal(await off.get(path), undefined, path);
  assert.equal(off.handles("message"), false);
  assert.deepEqual(await caches.keys(), []);
});

test("the service worker and the page agree on the names", () => {
  const source = readFileSync(new URL("../public/sw.js", import.meta.url), "utf8");
  for (const name of [BOARD_PAGE, THREAD_PAGE, COMPLETE]) assert.ok(source.includes(`"${name}"`), name);
});
