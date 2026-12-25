"use client";

import { isSavedPath } from "@/lib/offline-store";
import { apiFetch, NoAnswerError } from "./api-fetch";
import { dropEarlyRequests } from "./early-requests";
import { readSavedCopy, removeSavedCopy, saveCopy } from "./saved-copies";

/**
 * A small in-memory cache for panel GET requests.
 *
 * Views render the last known response at once (stale-while-revalidate) and
 * refresh it in the background, so moving between the board and a thread
 * never waits on the network twice. Identical requests in flight are shared,
 * and links can warm an entry on hover before the click. The cache lives
 * only in this tab's memory and is cleared on sign-out.
 *
 * Beneath it, the board and the text of threads are also saved on the device.
 * `fetchOrSaved` falls back to that copy when there is no connection.
 */

export class UnauthorizedError extends Error {
  constructor(readonly status: number) {
    super(status === 403 ? "Forbidden" : "Unauthorized");
  }
}

export class ApiError extends Error {
  constructor(message: string, readonly status: number) {
    super(message);
  }
}

type Entry = { data: unknown; at: number };

const entries = new Map<string, Entry>();
const inflight = new Map<string, Promise<unknown>>();
const MAX_ENTRIES = 80;

/** How long a prefetched or cached entry counts as fresh enough to skip a hover prefetch. */
const PREFETCH_FRESH_MS = 20_000;

export function readCache<T>(url: string): T | undefined {
  return entries.get(url)?.data as T | undefined;
}

export function writeCache(url: string, data: unknown) {
  entries.delete(url);
  entries.set(url, { data, at: Date.now() });
  if (isSavedPath(url)) void saveCopy(url, data);
  if (entries.size > MAX_ENTRIES) {
    const oldest = entries.keys().next().value;
    if (oldest !== undefined) entries.delete(oldest);
  }
}

/**
 * Drops every entry whose URL starts with a prefix, so stale lists are not
 * shown after a change. An answer that is still on its way may be from before
 * the change, so it is not kept either, here or on the device.
 */
export function dropCached(prefix: string) {
  for (const known of [entries, inflight]) {
    for (const url of known.keys()) {
      if (url.startsWith(prefix)) known.delete(url);
    }
  }
}

export function clearCache() {
  dropEarlyRequests();
  entries.clear();
  inflight.clear();
}

async function request<T>(url: string): Promise<T> {
  const response = await apiFetch(url, { cache: "no-store" });
  if (response.status === 401) {
    clearCache();
  } else if (response.status === 403 || response.status === 404) {
    // The person may no longer see this, so no copy of it stays.
    entries.delete(url);
    void removeSavedCopy(url);
  }
  if (response.status === 401 || response.status === 403) throw new UnauthorizedError(response.status);
  const data = await response.json().catch(() => {
    // An answer that breaks off must not replace a good copy.
    if (response.ok) throw new NoAnswerError();
    return {};
  }) as T & { error?: string };
  if (!response.ok) throw new ApiError(data.error ?? `HTTP ${response.status}`, response.status);
  return data;
}

/**
 * GETs JSON through the cache. Concurrent calls for one URL share a request;
 * aborting the signal stops waiting without cancelling the shared request.
 */
export function fetchCached<T>(url: string, signal?: AbortSignal): Promise<T> {
  let pending = inflight.get(url) as Promise<T> | undefined;
  if (!pending) {
    const started: Promise<T> = request<T>(url)
      .then((data) => {
        if (inflight.get(url) === started) writeCache(url, data);
        return data;
      })
      .finally(() => { if (inflight.get(url) === started) inflight.delete(url); });
    inflight.set(url, started);
    pending = started;
  }
  if (!signal) return pending;
  return new Promise<T>((resolve, reject) => {
    if (signal.aborted) {
      reject(new DOMException("Aborted", "AbortError"));
      return;
    }
    const onAbort = () => reject(new DOMException("Aborted", "AbortError"));
    signal.addEventListener("abort", onAbort, { once: true });
    pending.then(resolve, reject).finally(() => signal.removeEventListener("abort", onAbort));
  });
}

/** `savedAt` is set on a copy from before, shown because there is no connection. */
export type Loaded<T> = { data: T; savedAt?: number };

/** Like `fetchCached`, but without a connection it gives the last copy, from this tab or from the device. */
export async function fetchOrSaved<T>(url: string, signal?: AbortSignal): Promise<Loaded<T>> {
  try {
    return { data: await fetchCached<T>(url, signal) };
  } catch (err) {
    if (!(err instanceof NoAnswerError)) throw err;
    const entry = entries.get(url);
    if (entry) return { data: entry.data as T, savedAt: entry.at };
    const copy = await readSavedCopy(url);
    if (signal?.aborted) throw new DOMException("Aborted", "AbortError");
    if (!copy) throw err;
    return copy as Loaded<T>;
  }
}

/** Fetches something only to save it on the device. What this tab shows stays as it is. */
export async function fetchToSave(url: string) {
  await saveCopy(url, await request(url));
}

/** Warms an entry ahead of navigation, for example when a link is hovered. Errors are ignored. */
export function prefetchCached(url: string) {
  const entry = entries.get(url);
  if (inflight.has(url) || (entry && Date.now() - entry.at < PREFETCH_FRESH_MS)) return;
  void fetchCached(url).catch(() => undefined);
}
