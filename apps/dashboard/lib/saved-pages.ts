/**
 * The board and thread pages, saved with their scripts for `public/sw.js` to
 * serve when there is no connection.
 *
 * One set per deploy. A page without its scripts is a blank screen, so a set
 * counts only once its last entry is in, and the set before it stays until
 * then. The pages hold nobody's data: every thread has the same one, and
 * reads its ID from the address.
 */

// Keep these four in sync with public/sw.js.
export const PAGES_PREFIX = "agentbox-pages-";
export const BOARD_PAGE = "/threads";
export const THREAD_PAGE = "/threads/saved";
export const COMPLETE = "/agentbox-pages-complete";

/** Pictures that the pages load by themselves, apart from what Next.js lists. */
const PICTURES = ["/brands/claude.svg", "/brands/openai.svg", "/icon.svg"];
const PARALLEL_DOWNLOADS = 6;

type Browser = {
  caches: Pick<CacheStorage, "keys" | "open" | "delete">;
  fetch: (url: string, init?: RequestInit) => Promise<Response>;
};

function scriptsOf(html: string) {
  return html.match(/\/_next\/static\/[^"'\\\s<>)]+/g) ?? [];
}

async function download({ fetch }: Browser, url: string, init?: RequestInit) {
  const response = await fetch(url, init);
  if (!response.ok || response.redirected) throw new Error(`${url} could not be saved (HTTP ${response.status}).`);
  return response;
}

/** The page names its build, so any deploy gives another set. */
async function setName(html: string) {
  const digest = await crypto.subtle.digest("SHA-256", new TextEncoder().encode(html));
  return PAGES_PREFIX + Array.from(new Uint8Array(digest).slice(0, 12), (byte) => byte.toString(16).padStart(2, "0")).join("");
}

async function deleteSets({ caches }: Browser, except?: string) {
  const names = (await caches.keys()).filter((name) => name.startsWith(PAGES_PREFIX) && name !== except);
  await Promise.all(names.map((name) => caches.delete(name)));
}

/**
 * Saves the pages of the current deploy, unless they are saved already. An
 * interrupted run leaves the previous set in place and is picked up by the
 * next one. `stillWanted` is asked again at the end, since the person may have
 * signed out by then.
 */
export async function savePages(browser: Browser, stillWanted: () => Promise<boolean>) {
  const board = await download(browser, BOARD_PAGE, { cache: "no-cache" });
  const boardHTML = await board.clone().text();
  const name = await setName(boardHTML);
  if (!await stillWanted()) return;
  const set = await browser.caches.open(name);
  if (!await set.match(COMPLETE)) {
    const thread = await download(browser, THREAD_PAGE, { cache: "no-cache" });
    const waiting = [...new Set([...scriptsOf(boardHTML), ...scriptsOf(await thread.clone().text()), ...PICTURES])];
    await Promise.all(Array.from({ length: PARALLEL_DOWNLOADS }, async () => {
      for (let url = waiting.pop(); url; url = waiting.pop()) {
        if (!await set.match(url)) await set.put(url, await download(browser, url));
      }
    }));
    await set.put(BOARD_PAGE, board);
    await set.put(THREAD_PAGE, thread);
    if (await stillWanted()) await set.put(COMPLETE, new Response());
  }
  await deleteSets(browser, await stillWanted() ? name : undefined);
}

export function deletePages(browser: Browser) {
  return deleteSets(browser);
}
