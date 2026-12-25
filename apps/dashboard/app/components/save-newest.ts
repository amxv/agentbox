"use client";

import { threadVersion } from "@/lib/offline-store";
import { fetchToSave, UnauthorizedError } from "./api-cache";
import { NoAnswerError } from "./api-fetch";
import { threadViewPath } from "./api-paths";
import { pruneSavedThreads, savedVersions } from "./saved-copies";

/** Threads saved without having been opened. */
const NEWEST_THREADS = 30;
const PARALLEL_FETCHES = 2;

type ListedThread = { id: string; title: string; updated_at: string };

let waiting: ListedThread[] | null = null;
let running = false;

/**
 * Saves the text of the newest threads on the board that have changed since
 * they were last saved. Nothing is marked as read by it.
 */
export async function saveNewestThreads(listed: ListedThread[]) {
  waiting = listed.slice(0, NEWEST_THREADS);
  if (running) return;
  running = true;
  try {
    while (waiting) {
      const threads: ListedThread[] = waiting;
      waiting = null;
      await saveThreads(threads);
    }
  } finally {
    running = false;
  }
}

async function saveThreads(threads: ListedThread[]) {
  const versions = await savedVersions();
  if (!versions) return;
  const changed = threads.filter((thread) => versions.get(thread.id) !== threadVersion(thread));
  let stopped = false;
  await Promise.all(Array.from({ length: PARALLEL_FETCHES }, async () => {
    for (let thread = changed.shift(); thread && !stopped; thread = changed.shift()) {
      try {
        await fetchToSave(threadViewPath(thread.id));
        // A browser that is out of room refuses the others too.
        if (!(await savedVersions())?.has(thread.id)) stopped = true;
      } catch (err) {
        // Without a connection or a session the others fail too. The next time the board loads tries them again.
        if (err instanceof NoAnswerError || err instanceof UnauthorizedError) stopped = true;
      }
    }
  }));
  await pruneSavedThreads(threads.map(({ id }) => id));
}
