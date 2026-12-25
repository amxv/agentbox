import { readFileSync } from "node:fs";
import vm from "node:vm";

/** What the tests of `public/sw.js` share. */
export const ORIGIN = "https://agentbox.test";

/** The parts of the browser's cache storage that are used here, in memory. */
export class FakeCaches {
  private readonly sets = new Map<string, Map<string, Response>>();
  async keys() { return [...this.sets.keys()]; }
  async has(name: string) { return this.sets.has(name); }
  async delete(name: string) { return this.sets.delete(name); }
  async open(name: string) {
    const entries = this.sets.get(name) ?? new Map<string, Response>();
    this.sets.set(name, entries);
    return {
      match: async (url: string) => entries.get(url)?.clone(),
      put: async (url: string, response: Response) => { entries.set(url, response); },
      delete: async (url: string) => entries.delete(url),
      keys: async () => [...entries.keys()].map((url) => ({ url: new URL(url, ORIGIN).href }))
    } as unknown as Cache;
  }
}

type FakeEvent = { request?: object; data?: unknown; ports?: object[]; respondWith?: (response: Promise<Response>) => void; waitUntil?: (work: Promise<unknown>) => void; notification?: object };

export type FakeWindow = { focused?: boolean; visibilityState?: string; controlled?: boolean; visited?: string[] };

/** Runs the real service worker file against the fakes. */
export function startWorker(caches: FakeCaches, server: { fetch: (input: string | { url: string }) => Promise<Response> }, edit = (source: string) => source, windows: FakeWindow[] = []) {
  const shown: { title: string; body?: string; data?: { navigate: string }; tag?: string; renotify?: boolean; silent?: boolean }[] = [];
  const iconCounts: number[] = [];
  const opened: string[] = [];
  const clientOf = (window: FakeWindow) => ({
    ...window,
    focus: async () => clientOf(window),
    navigate: async (url: string) => {
      if (window.controlled === false) throw new TypeError("This service worker is not the client's active service worker.");
      (window.visited ??= []).push(url);
      return {};
    }
  });
  const settle = async (name: string, event: FakeEvent) => {
    const work: Promise<unknown>[] = [];
    dispatch(name, { ...event, waitUntil: (promise) => work.push(promise) });
    await Promise.all(work);
  };
  const listeners: { name: string; listener: (event: FakeEvent) => void }[] = [];
  const dispatch = (name: string, event: FakeEvent) => {
    for (const each of listeners) if (each.name === name) each.listener(event);
  };
  const source = edit(readFileSync(new URL("../public/sw.js", import.meta.url), "utf8"));
  vm.runInNewContext(source, {
    URL,
    Response,
    crypto,
    caches,
    fetch: server.fetch,
    self: {
      location: { origin: ORIGIN },
      clients: {
        claim: async () => undefined,
        matchAll: async () => windows.map(clientOf),
        openWindow: async (url: string) => { opened.push(url); }
      },
      navigator: { setAppBadge: async (count: number) => { iconCounts.push(count); } },
      registration: { showNotification: async (title: string, options: object) => { shown.push({ title, ...options }); } },
      skipWaiting: async () => undefined,
      addEventListener: (name: string, listener: (event: FakeEvent) => void) => { listeners.push({ name, listener }); }
    }
  });
  return {
    /** What the browser gets, or nothing if the worker leaves the request alone. */
    async get(path: string, options: { mode?: string; method?: string } = {}) {
      let answer: Promise<Response> | undefined;
      const request = { url: new URL(path, ORIGIN).href, method: "GET", mode: "navigate", ...options };
      dispatch("fetch", { request, respondWith: (response) => { answer = response; } });
      return answer && (await answer).text();
    },
    /** Sends a form the way a browser does, and gives the answer. */
    async send(path: string, form: FormData) {
      let answer: Promise<Response> | undefined;
      const request = { url: new URL(path, ORIGIN).href, method: "POST", mode: "navigate", formData: async () => form };
      dispatch("fetch", { request, respondWith: (response) => { answer = response; } });
      return answer;
    },
    activate: () => settle("activate", {}),
    /** Delivers a message, and gives all notifications shown so far. */
    async push(text: string | null, proposed?: object) {
      await settle("push", { data: text === null ? null : { json: () => JSON.parse(text) }, notification: proposed });
      return shown;
    },
    iconCounts,
    /** Taps a notification, and gives the windows opened so far. */
    async tap(navigate?: string) {
      let closed = false;
      await settle("notificationclick", { notification: { data: navigate && { navigate }, close: () => { closed = true; } } });
      return { closed, opened };
    },
    handles: (name: string) => listeners.some((each) => each.name === name)
  };
}
