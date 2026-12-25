"use client";

import { apiFetch } from "./api-fetch";
import { hasNotifications } from "./notifications";

/** The unread post that a person most likely came for. */
export type PendingPost = { thread_id: string; thread_title: string; message_id: string };

/** The unread threads that notify this person, leaving out muted and archived ones. */
export type PendingPosts = { count: number; newest: PendingPost | null };

/** Several changes often come together, such as opening a thread and archiving it. */
const CHANGE_DELAY_MS = 400;

const listeners = new Set<(pending: PendingPosts) => void>();
let latestRequest = 0;
let changeTimer: number | undefined;

/** Calls back after every answer. Returns how to stop. */
export function onPendingPosts(listener: (pending: PendingPosts) => void) {
  listeners.add(listener);
  return () => { listeners.delete(listener); };
}

/**
 * Asks the server what is waiting and puts the number on the app's icon, where
 * the browser has one. Does nothing on a device without notifications.
 */
export async function refreshPendingPosts(): Promise<PendingPosts | null> {
  if (!hasNotifications()) return null;
  latestRequest += 1;
  const request = latestRequest;
  try {
    const response = await apiFetch("/api/push/pending", { cache: "no-store" });
    if (!response.ok) return null;
    const pending = await response.json() as PendingPosts;
    // A later request knows better, and notifications may be off by now.
    if (request !== latestRequest || !hasNotifications()) return null;
    if (pending.count > 0) void navigator.setAppBadge?.(pending.count).catch(() => undefined);
    else void navigator.clearAppBadge?.().catch(() => undefined);
    for (const listener of listeners) listener(pending);
    return pending;
  } catch {
    // The icon keeps its number until the next change, push or visit.
    return null;
  }
}

/** Call it after anything that can change what is waiting, such as reading a thread. */
export function pendingPostsChanged() {
  window.clearTimeout(changeTimer);
  changeTimer = window.setTimeout(() => { void refreshPendingPosts(); }, CHANGE_DELAY_MS);
}
