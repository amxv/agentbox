"use client";

import { addShare, draftStorageKey, isDraftEmpty, restoreDraft, SHARED_SLOT, storeDraft } from "@/lib/post-draft";
import { dropOthersShares, readSharedFiles, removeAllShares, removeShares, takeNewShares } from "@/lib/pending-shares";

/** One tab at a time, so that no share lands in a draft twice. */
function withShares<T>(action: (caches: CacheStorage) => Promise<T>) {
  return navigator.locks.request("agentbox-shares", () => action(window.caches));
}

/** The browser keeps shares only on a secure page, so elsewhere there are none to work on. */
function canShare() {
  return "caches" in window && "locks" in navigator;
}

/**
 * Writes what was shared from other apps into the draft for shares, and tells
 * whether something is waiting there. Rejects if a share could not be kept.
 */
export async function receiveShares(userId: string) {
  if (!canShare()) return false;
  const key = draftStorageKey(userId, SHARED_SLOT);
  await withShares((caches) => takeNewShares(caches, userId, (share) => {
    storeDraft(window.localStorage, key, addShare(restoreDraft(window.localStorage, key), share));
  }));
  return isShareWaiting(userId);
}

/** Whether something was shared that is neither posted nor discarded. */
export function isShareWaiting(userId: string) {
  return !isDraftEmpty(restoreDraft(window.localStorage, draftStorageKey(userId, SHARED_SLOT)));
}

export async function loadSharedFiles(shareIds: string[] | undefined) {
  if (!shareIds?.length || !canShare()) return [];
  return withShares((caches) => readSharedFiles(caches, shareIds)).catch(() => []);
}

/** Once a draft is posted or discarded, the shares it came from are of no more use. */
export async function forgetShares(shareIds: string[] | undefined) {
  if (!shareIds?.length || !canShare()) return;
  await withShares((caches) => removeShares(caches, shareIds)).catch(() => undefined);
}

/** Removes everything that was shared on this device, or what belongs to anyone but one person. */
export async function clearShares(exceptUserId?: string) {
  if (!canShare()) return;
  await withShares((caches) => exceptUserId === undefined ? removeAllShares(caches) : dropOthersShares(caches, exceptUserId)).catch(() => undefined);
}
