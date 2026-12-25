"use client";

/**
 * A small in-memory cache for panel GET requests.
 *
 * Views render the last known response at once (stale-while-revalidate) and
 * refresh it in the background, so moving between the board and a thread
 * never waits on the network twice. Identical requests in flight are shared,
 * and links can warm an entry on hover before the click. The cache lives
 * only in this tab's memory and is cleared on sign-out.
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
  if (entries.size > MAX_ENTRIES) {
    const oldest = entries.keys().next().value;
    if (oldest !== undefined) entries.delete(oldest);
  }
}

/** Drops every entry whose URL starts with a prefix, so stale lists are not shown after a change. */
export function dropCached(prefix: string) {
  for (const url of entries.keys()) {
    if (url.startsWith(prefix)) entries.delete(url);
  }
}

export function clearCache() {
  entries.clear();
  inflight.clear();
}

async function request<T>(url: string): Promise<T> {
  const response = await fetch(url, { cache: "no-store" });
  if (response.status === 401 || response.status === 403) throw new UnauthorizedError(response.status);
  const data = await response.json().catch(() => ({})) as T & { error?: string };
  if (!response.ok) throw new ApiError(data.error ?? `HTTP ${response.status}`, response.status);
  writeCache(url, data);
  return data;
}

/**
 * GETs JSON through the cache. Concurrent calls for one URL share a request;
 * aborting the signal stops waiting without cancelling the shared request.
 */
export function fetchCached<T>(url: string, signal?: AbortSignal): Promise<T> {
  let pending = inflight.get(url) as Promise<T> | undefined;
  if (!pending) {
    pending = request<T>(url).finally(() => inflight.delete(url));
    inflight.set(url, pending);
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

/** Warms an entry ahead of navigation, for example when a link is hovered. Errors are ignored. */
export function prefetchCached(url: string) {
  const entry = entries.get(url);
  if (inflight.has(url) || (entry && Date.now() - entry.at < PREFETCH_FRESH_MS)) return;
  void fetchCached(url).catch(() => undefined);
}
