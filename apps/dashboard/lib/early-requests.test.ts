import assert from "node:assert/strict";
import test from "node:test";
import { IDBFactory } from "fake-indexeddb";

let asked: string[] = [];
let answer: () => Response = () => Response.json({});
Object.assign(globalThis, {
  window: globalThis,
  indexedDB: new IDBFactory(),
  location: { pathname: "/threads" },
  fetch: async (path: string) => { asked.push(path); return answer(); }
});

const { EARLY_REQUESTS_SCRIPT, dropEarlyRequests } = await import("../app/components/early-requests");
const { apiFetch, NoAnswerError } = await import("../app/components/api-fetch");
const { confirmPerson, peekSavedCopy, saveCopy, wipeSavedCopies, awaitNewPerson } = await import("../app/components/saved-copies");
const { BOARD_PATH } = await import("./offline-store");

function loadPage(pathname: string) {
  dropEarlyRequests();
  asked = [];
  Object.assign(globalThis, { location: { pathname } });
  new Function(EARLY_REQUESTS_SCRIPT)();
}

test("the board's first request uses the early answer, and later ones ask again", async () => {
  answer = () => Response.json({ threads: [] });
  loadPage("/threads");
  assert.equal(asked.filter((path) => path === BOARD_PATH).length, 1);
  assert.deepEqual(await (await apiFetch(BOARD_PATH)).json(), { threads: [] });
  assert.equal(asked.filter((path) => path === BOARD_PATH).length, 1);
  await apiFetch(BOARD_PATH);
  assert.equal(asked.filter((path) => path === BOARD_PATH).length, 2);
});

test("other pages ask for nothing early, and a post never takes an early answer", async () => {
  loadPage("/login");
  assert.deepEqual(asked, []);
  loadPage("/threads");
  await apiFetch(BOARD_PATH, { method: "POST" });
  assert.equal(asked.filter((path) => path === BOARD_PATH).length, 2);
});

test("an early request without an answer counts as no connection", async () => {
  answer = () => { throw new TypeError("Failed to fetch"); };
  loadPage("/threads");
  await assert.rejects(apiFetch(BOARD_PATH), NoAnswerError);
});

test("the last copy can be shown before the server says who is signed in, but not after signing out or in", async () => {
  const ann = { user_id: "ann", actor_name: "Web dashboard" };
  await confirmPerson(ann);
  await saveCopy(BOARD_PATH, { threads: ["a"] });
  assert.deepEqual((await peekSavedCopy(BOARD_PATH))?.data, { threads: ["a"] });
  await awaitNewPerson();
  assert.equal(await peekSavedCopy(BOARD_PATH), undefined);
  await confirmPerson(ann);
  await saveCopy(BOARD_PATH, { threads: ["a"] });
  await wipeSavedCopies();
  assert.equal(await peekSavedCopy(BOARD_PATH), undefined);
});
