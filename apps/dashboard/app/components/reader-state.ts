"use client";

/** The signed-in person's private state for one thread. */
export type ReaderState = {
  unread_count: number;
  last_read_position: number;
  archived: boolean;
  muted: boolean;
};

type ReaderStateChange = {
  /** Position of the last message shown. Positions run from 1 with no gaps. */
  read_through?: number;
  archived?: boolean;
  muted?: boolean;
};

/**
 * How far this tab has shown each thread. A list that was loaded before the
 * server heard about it, or from the cache, still shows the right dot.
 */
const shownThrough = new Map<string, number>();

export async function updateReaderState(threadId: string, change: ReaderStateChange): Promise<ReaderState> {
  const response = await fetch(`/api/threads/${encodeURIComponent(threadId)}/reader-state`, {
    method: "PATCH",
    headers: { "content-type": "application/json" },
    body: JSON.stringify(change),
    // Leaving the thread right after opening it must not cancel the save.
    keepalive: true
  });
  const data = await response.json().catch(() => ({})) as { reader?: ReaderState; error?: string };
  if (!response.ok || !data.reader) throw new Error(data.error ?? `HTTP ${response.status}`);
  return data.reader;
}

/** Records that the person has seen a thread up to a position. Tries again on the next call if saving fails. */
export function markThreadShown(threadId: string, position: number) {
  const previous = shownThrough.get(threadId) ?? 0;
  if (position <= previous) return;
  shownThrough.set(threadId, position);
  updateReaderState(threadId, { read_through: position }).catch(() => {
    if (shownThrough.get(threadId) === position) shownThrough.set(threadId, previous);
  });
}

export function isThreadUnread(thread: { id: string; message_count?: number; reader?: ReaderState }) {
  if (!thread.reader?.unread_count) return false;
  return (thread.message_count ?? 0) > (shownThrough.get(thread.id) ?? 0);
}

/** Forgets what was shown, so that it never applies to the next person who signs in. */
export function clearShownThreads() {
  shownThrough.clear();
}
