"use client";

import { BOARD_PATH } from "@/lib/offline-store";
import type { Audience } from "@/lib/trash";
import { dropCached, fetchCached, UnauthorizedError } from "./api-cache";
import { apiFetch } from "./api-fetch";
import { threadViewPath } from "./api-paths";
import { clearNotifications } from "./notifications";
import { pendingPostsChanged } from "./pending-posts";
import { removeSavedCopy } from "./saved-copies";

/** Renaming, deleting and restoring a thread. Only its owner can. Afterwards no list or saved copy still shows the thread as it was. */

const LISTS = "/api/threads?";

function threadPath(threadId: string) {
  return `/api/threads/${encodeURIComponent(threadId)}`;
}

async function change<T>(url: string, init?: RequestInit): Promise<{ status: number; data: T }> {
  const response = await apiFetch(url, { cache: "no-store", ...init });
  if (response.status === 401) throw new UnauthorizedError(response.status);
  const data = await response.json().catch(() => ({})) as T & { error?: string };
  if (!response.ok && response.status !== 404) throw new Error(data.error ?? `HTTP ${response.status}`);
  return { status: response.status, data };
}

/** Returns the title as the server keeps it. The caller loads the thread again, which also saves it on the device. */
export async function renameThread(threadId: string, title: string) {
  const { status, data } = await change<{ thread?: { title: string }; error?: string }>(threadPath(threadId), {
    method: "PATCH",
    headers: { "content-type": "application/json" },
    body: JSON.stringify({ title })
  });
  if (status === 404 || !data.thread) throw new Error(data.error ?? `HTTP ${status}`);
  dropCached(LISTS);
  dropCached(threadViewPath(threadId));
  // Also brings the board that is saved on this device up to date.
  void fetchCached(BOARD_PATH).catch(() => undefined);
  return data.thread.title;
}

/** A thread that was just deleted, for the board to say so and offer to undo it. */
export type DeletedThread = { id: string; title: string; hadPublicLink: boolean };

let justDeleted: DeletedThread | null = null;

export async function deleteThread(thread: DeletedThread) {
  // Its owner gets a 404 only when it is deleted already, such as by an earlier try whose answer was lost.
  await change(threadPath(thread.id), { method: "DELETE" });
  pendingPostsChanged();
  void clearNotifications(thread.id);
  dropCached(LISTS);
  dropCached(`${threadPath(thread.id)}/`);
  await removeSavedCopy(threadViewPath(thread.id));
  justDeleted = thread;
}

export function lastDeletedThread() {
  return justDeleted;
}

/** Once the board shows it, a later visit to the board doesn't again. */
export function forgetDeletedThread() {
  justDeleted = null;
}

export async function restoreThread(threadId: string) {
  const { status } = await change(`${threadPath(threadId)}/restore`, { method: "POST" });
  if (status === 404) throw new Error("It is no longer in the trash.");
  pendingPostsChanged();
  dropCached(LISTS);
}

/** Asks who can open a thread now. What the screen knows may be out of date. */
export async function loadAudience(threadId: string): Promise<Audience> {
  const { data } = await change<{ visibility?: { shared_teams: { name: string }[]; public: boolean }; error?: string }>(`${threadPath(threadId)}/visibility`);
  if (!data.visibility) throw new Error(data.error ?? "Agentbox did not say who can open this thread.");
  return { teams: data.visibility.shared_teams.map((team) => team.name), public: data.visibility.public };
}
