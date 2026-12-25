/**
 * Thread text saved on this device, so that it can be read with no connection.
 *
 * It holds API responses as they came, under the person they were for, and
 * who that person is. There is only ever one person's text in it. Everything
 * here is best-effort: a browser that refuses storage reads as an empty one.
 */

/** The signed-in person, as far as a screen needs to know them without a connection. */
export type SavedPerson = {
  user_id: string;
  user_display_name?: string;
  actor_name: string;
  is_owner?: boolean;
};

export type SavedCopy = { data: unknown; savedAt: number };

/** What is known about a thread without reading its text. */
type ThreadNote = { version?: string; openedAt?: number };

type ThreadList = { threads?: { id: string }[] };

/** Opened threads that are kept, on top of the newest ones. */
export const MAX_OPENED_THREADS = 100;

export const BOARD_PATH = "/api/threads?limit=50";
export const TEAMS_PATH = "/api/me/teams";
const THREAD_PATH = /^\/api\/threads\/([^/?]+)\/(?:view|display-preference)$/;
const VIEW_PATH = /^\/api\/threads\/[^/?]+\/view$/;

const PEOPLE = "people";
const COPIES = "copies";
const THREADS = "threads";
const STORES = [PEOPLE, COPIES, THREADS];
/** Key of the one record in the people store. */
const CURRENT = "current";

/** Tells whether a saved thread is still as the board lists it. Renaming doesn't change `updated_at`. */
export function threadVersion({ updated_at, title }: { updated_at?: string; title?: string }) {
  return `${updated_at} ${title}`;
}

function threadOf(url: string) {
  return THREAD_PATH.exec(url)?.[1];
}

/** The board, its teams, and the text of threads. Search results and other filters are not saved. */
export function isSavedPath(url: string) {
  return url === BOARD_PATH || url === TEAMS_PATH || THREAD_PATH.test(url);
}

function answer<T>(request: IDBRequest<T>) {
  return new Promise<T>((resolve, reject) => {
    request.onsuccess = () => resolve(request.result);
    request.onerror = () => reject(request.error);
  });
}

type Stores = { people: IDBObjectStore; copies: IDBObjectStore; threads: IDBObjectStore };

export class OfflineStore {
  private database: Promise<IDBDatabase> | null = null;

  constructor(private readonly factory: () => IDBFactory) {}

  private open() {
    this.database ??= new Promise<IDBDatabase>((resolve, reject) => {
      const request = this.factory().open("agentbox-offline", 1);
      request.onupgradeneeded = () => {
        for (const name of STORES) request.result.createObjectStore(name);
      };
      request.onerror = () => reject(request.error);
      request.onsuccess = () => {
        const database = request.result;
        const forget = () => { this.database = null; };
        // Phones close the database of an app that has been in the background.
        database.onclose = forget;
        database.onversionchange = () => { database.close(); forget(); };
        resolve(database);
      };
    }).catch((error) => {
      this.database = null;
      throw error;
    });
    return this.database;
  }

  /** Runs one transaction. Resolves to nothing if it failed, in which case it changed nothing. */
  private async run<T>(mode: IDBTransactionMode, work: (stores: Stores) => Promise<T>): Promise<T | undefined> {
    try {
      const transaction = (await this.open()).transaction(STORES, mode);
      const finished = new Promise<void>((resolve, reject) => {
        transaction.oncomplete = () => resolve();
        transaction.onabort = () => reject(transaction.error);
      });
      finished.catch(() => undefined);
      const result = await work({
        people: transaction.objectStore(PEOPLE),
        copies: transaction.objectStore(COPIES),
        threads: transaction.objectStore(THREADS)
      }).catch((error) => {
        try { transaction.abort(); } catch { /* It has ended by itself. */ }
        throw error;
      });
      await finished;
      return result;
    } catch {
      return undefined;
    }
  }

  /** Like `run`, for one person's text. Does nothing once someone else is signed in, or nobody is. */
  private runFor<T>(userId: string, mode: IDBTransactionMode, work: (stores: Stores) => Promise<T>) {
    return this.run(mode, async (stores) => {
      const current = await answer<SavedPerson | undefined>(stores.people.get(CURRENT));
      return current?.user_id === userId ? work(stores) : undefined;
    });
  }

  person() {
    return this.run("readonly", ({ people }) => answer<SavedPerson | undefined>(people.get(CURRENT)));
  }

  /** Remembers who is signed in, and removes what was saved for anyone else. */
  async signIn(person: SavedPerson) {
    await this.run("readwrite", async ({ people, copies, threads }) => {
      const current = await answer<SavedPerson | undefined>(people.get(CURRENT));
      if (current?.user_id !== person.user_id) {
        for (const store of [copies, threads]) {
          for (const key of await answer(store.getAllKeys()) as [string, string][]) {
            if (key[0] !== person.user_id) store.delete(key);
          }
        }
      }
      await answer(people.put(person, CURRENT));
    });
  }

  /** Someone has just signed in, and it isn't known yet who. Until it is, nothing can be read. */
  async forgetPerson() {
    await this.run("readwrite", ({ people }) => answer(people.clear()));
  }

  async wipe() {
    await this.run("readwrite", ({ people, copies, threads }) => Promise.all([people, copies, threads].map((store) => answer(store.clear()))));
  }

  read(userId: string, url: string) {
    return this.runFor(userId, "readonly", ({ copies }) => answer<SavedCopy | undefined>(copies.get([userId, url])));
  }

  async save(userId: string, url: string, data: unknown) {
    if (!isSavedPath(url)) return;
    await this.runFor(userId, "readwrite", async ({ copies, threads }) => {
      if (VIEW_PATH.test(url)) {
        const key = [userId, threadOf(url)!];
        const note = await answer<ThreadNote | undefined>(threads.get(key));
        const version = threadVersion((data as { thread?: { updated_at?: string; title?: string } }).thread ?? {});
        threads.put({ ...note, version } satisfies ThreadNote, key);
      }
      await answer(copies.put({ data, savedAt: Date.now() } satisfies SavedCopy, [userId, url]));
    });
  }

  /** Removes a copy that the person may no longer see. A thread goes with its row on the saved board. */
  async remove(userId: string, url: string) {
    await this.runFor(userId, "readwrite", async ({ copies, threads }) => {
      const threadId = threadOf(url);
      if (!threadId) {
        await answer(copies.delete([userId, url]));
        return;
      }
      for (const key of await answer(copies.getAllKeys()) as [string, string][]) {
        if (threadOf(key[1]) === threadId) copies.delete(key);
      }
      const board = await answer<SavedCopy | undefined>(copies.get([userId, BOARD_PATH]));
      const list = board?.data as ThreadList | undefined;
      if (board && list?.threads) {
        const left = list.threads.filter((thread) => encodeURIComponent(thread.id) !== threadId);
        copies.put({ ...board, data: { ...list, threads: left } }, [userId, BOARD_PATH]);
      }
      await answer(threads.delete([userId, threadId]));
    });
  }

  /** The person opened this thread, so it is kept for longer than one that was only fetched ahead of time. */
  async noteOpened(userId: string, threadId: string) {
    await this.runFor(userId, "readwrite", async ({ threads }) => {
      const key = [userId, encodeURIComponent(threadId)];
      const note = await answer<ThreadNote | undefined>(threads.get(key));
      await answer(threads.put({ ...note, openedAt: Date.now() } satisfies ThreadNote, key));
    });
  }

  /** The `threadVersion` of each saved thread, by thread ID. Nothing if this browser can't save. */
  versions(userId: string) {
    return this.runFor(userId, "readonly", async ({ threads }) => {
      const [keys, notes] = await Promise.all([answer(threads.getAllKeys()), answer<ThreadNote[]>(threads.getAll())]);
      return new Map(notes.map((note, index) => [decodeURIComponent((keys[index] as string[])[1]), note.version]));
    });
  }

  /** Keeps the newest threads and the ones opened most recently, and drops the rest. */
  async prune(userId: string, newest: string[]) {
    await this.runFor(userId, "readwrite", async ({ copies, threads }) => {
      const [keys, notes] = await Promise.all([answer(threads.getAllKeys()), answer<ThreadNote[]>(threads.getAll())]);
      const ids = keys.map((key) => (key as string[])[1]);
      const opened = ids
        .map((id, index) => ({ id, openedAt: notes[index].openedAt ?? 0 }))
        .filter(({ openedAt }) => openedAt > 0)
        .sort((left, right) => right.openedAt - left.openedAt)
        .slice(0, MAX_OPENED_THREADS);
      const kept = new Set([...newest.map(encodeURIComponent), ...opened.map(({ id }) => id)]);
      for (const id of ids) {
        if (!kept.has(id)) threads.delete([userId, id]);
      }
      for (const key of await answer(copies.getAllKeys()) as [string, string][]) {
        const threadId = threadOf(key[1]);
        if (threadId && !kept.has(threadId)) copies.delete(key);
      }
    });
  }
}
