"use client";

import { UnauthorizedError } from "./api-cache";
import { apiFetch } from "./api-fetch";
import { pendingPostsChanged } from "./pending-posts";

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
  const response = await apiFetch(`/api/threads/${encodeURIComponent(threadId)}/reader-state`, {
    method: "PATCH",
    headers: { "content-type": "application/json" },
    body: JSON.stringify(change),
    // Leaving the thread right after opening it must not cancel the save.
    keepalive: true
  });
  const data = await response.json().catch(() => ({})) as { reader?: ReaderState; error?: string };
  if (!response.ok || !data.reader) throw new Error(data.error ?? `HTTP ${response.status}`);
  pendingPostsChanged();
  return data.reader;
}

/** Records that the person has seen a thread up to a position. Tries again on the next call if saving fails. */
export function markThreadShown(threadId: string, position: number) {
  const previous = shownPosition(threadId);
  if (position <= previous) return;
  shownThrough.set(threadId, position);
  updateReaderState(threadId, { read_through: position }).catch(() => {
    if (shownThrough.get(threadId) === position) shownThrough.set(threadId, previous);
  });
}

type ListedThread = { id: string; message_count?: number; reader?: ReaderState };

/** How many posts in a listed thread are new to this person, leaving out what this tab has shown since the list was loaded. */
export function unreadPosts(thread: ListedThread) {
  return Math.max(0, Math.min(thread.reader?.unread_count ?? 0, (thread.message_count ?? 0) - shownPosition(thread.id)));
}

export function isThreadUnread(thread: ListedThread) {
  return unreadPosts(thread) > 0;
}

/** Position of the last message this tab has shown in a thread, or 0. */
export function shownPosition(threadId: string) {
  return shownThrough.get(threadId) ?? 0;
}

/** Marks every thread as read. The listed ones lose their dot at once, also in lists and threads loaded before. */
export async function markAllThreadsRead(listed: ListedThread[]) {
  const response = await apiFetch("/api/me/read-all", { method: "POST" });
  if (response.status === 401) throw new UnauthorizedError(response.status);
  if (!response.ok) {
    const data = await response.json().catch(() => ({})) as { error?: string };
    throw new Error(data.error ?? `HTTP ${response.status}`);
  }
  pendingPostsChanged();
  for (const { id, message_count = 0 } of listed) shownThrough.set(id, Math.max(message_count, shownPosition(id)));
}

/** Forgets what was shown, so that it never applies to the next person who signs in. */
export function clearShownThreads() {
  shownThrough.clear();
}
