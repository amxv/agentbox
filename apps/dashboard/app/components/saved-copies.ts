"use client";

import { OfflineStore, type SavedCopy, type SavedPerson } from "@/lib/offline-store";
import { deletePages, savePages } from "@/lib/saved-pages";
import { startServiceWorker } from "./service-worker";

/**
 * What this tab saves for reading without a connection, and for whom.
 *
 * Text is saved only for a person whom the server has confirmed, and read
 * back only for that same person. See `lib/offline-store.ts` for the text and
 * `lib/saved-pages.ts` for the pages it is shown on.
 */

type Reader = { userId?: string; confirmed: boolean };

const store = new OfflineStore(() => window.indexedDB);
let settle: (reader: Reader) => void = () => undefined;
let reader = newReader();

/** Loads and saves wait for the session check, which starts at the same time as they do. */
function newReader() {
  return new Promise<Reader>((resolve) => { settle = resolve; });
}

function setReader(next: Reader) {
  settle(next);
  reader = Promise.resolve(next);
}

async function confirmedReader() {
  const { userId, confirmed } = await reader;
  return confirmed ? userId : undefined;
}

/** The server said who is signed in. */
export async function confirmPerson(person: SavedPerson) {
  await store.signIn(person);
  setReader({ userId: person.user_id, confirmed: true });
}

/** The server could not be asked. Returns the person who was signed in the last time it could. */
export async function recallPerson() {
  const person = await store.person();
  setReader({ userId: person?.user_id, confirmed: false });
  return person ?? null;
}

/** Someone signed in, and the next session check tells who. */
export async function awaitNewPerson() {
  reader = newReader();
  await store.forgetPerson();
}

/** Removes everything that is saved on this device, for signing out and for a session that has ended. */
export async function wipeSavedCopies() {
  setReader({ confirmed: false });
  await store.wipe();
  await deleteSavedPages();
}

export async function readSavedCopy(url: string): Promise<SavedCopy | undefined> {
  const { userId } = await reader;
  return userId ? store.read(userId, url) : undefined;
}

/**
 * The copy of whoever was signed in last, without waiting for the server to
 * say who is now. Only for showing something until its answer is there. A
 * session that has ended removes the copy, and so does signing in or out.
 */
export async function peekSavedCopy(url: string): Promise<SavedCopy | undefined> {
  const person = await store.person();
  return person ? store.read(person.user_id, url) : undefined;
}

export async function saveCopy(url: string, data: unknown) {
  const userId = await confirmedReader();
  if (userId) await store.save(userId, url, data);
}

export async function removeSavedCopy(url: string) {
  const { userId } = await reader;
  if (userId) await store.remove(userId, url);
}

export async function noteThreadOpened(threadId: string) {
  const { userId } = await reader;
  if (userId) await store.noteOpened(userId, threadId);
}

/** The `threadVersion` of each saved thread, or nothing if saving isn't possible. */
export async function savedVersions() {
  const userId = await confirmedReader();
  return userId ? store.versions(userId) : undefined;
}

export async function pruneSavedThreads(newest: string[]) {
  const userId = await confirmedReader();
  if (userId) await store.prune(userId, newest);
}

function pageStorage() {
  return { caches: window.caches, fetch: (url: string, init?: RequestInit) => fetch(url, init) };
}

async function deleteSavedPages() {
  try {
    await deletePages(pageStorage());
  } catch {
    // There is no cache storage outside a secure page, and so nothing in it.
  }
}

/** A service worker that has saved pages switched off doesn't answer. */
function savesPages(worker: ServiceWorker) {
  return new Promise<boolean>((resolve) => {
    const { port1, port2 } = new MessageChannel();
    port1.onmessage = () => resolve(true);
    window.setTimeout(() => resolve(false), 3_000);
    worker.postMessage("saves-pages?", [port2]);
  });
}

/** Installs the service worker, and saves the pages of this deploy for it. Call it once somebody is signed in. */
export async function setUpSavedPages() {
  if (!("serviceWorker" in navigator)) return;
  try {
    if (process.env.NODE_ENV !== "production") {
      // One left by a production build on the same address would get in the way of `next dev`.
      for (const registration of await navigator.serviceWorker.getRegistrations()) await registration.unregister();
      return;
    }
    const { active } = await startServiceWorker();
    if (!active || !await savesPages(active)) return;
    await savePages(pageStorage(), async () => {
      const userId = await confirmedReader();
      return userId !== undefined && (await store.person())?.user_id === userId;
    });
  } catch {
    // The next visit tries again. Until then the pages saved before still work.
  }
}
