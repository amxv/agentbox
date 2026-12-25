/*
 * Opens the board and thread pages when there is no connection, from the set
 * of pages and scripts that lib/saved-pages.ts saved. With a connection, pages
 * always come from the network, so a deploy shows up as it would without this.
 *
 * It also receives what people share to Agentbox from other apps on Android,
 * keeps it on the device and opens the board, which puts it in a draft. Any
 * website can send something here, so nothing in this file may ever post it.
 *
 * It shows notifications about new posts, and opens the post on a tap. Newer
 * versions of Safari read the same message and do both by themselves.
 *
 * It leaves everything else alone: /api/, signing in, OAuth, public share
 * pages and other sites. Thread text is not here but in IndexedDB.
 *
 * To switch saved pages off, set SAVED_PAGES to false and deploy. Browsers
 * check this file on every visit, whatever the saved pages do. They then get
 * everything from the network again, delete the saved sets and save no more.
 */
const SAVED_PAGES = true;

// Keep these four in sync with lib/saved-pages.ts.
const PAGES_PREFIX = "agentbox-pages-";
const BOARD_PAGE = "/threads";
const THREAD_PAGE = "/threads/saved";
const COMPLETE = "/agentbox-pages-complete";

// Keep these three in sync with lib/pending-shares.ts.
const SHARES_CACHE = "agentbox-shares";
const SHARE_TARGET = "/share-target";
const SHARE_PARAM = "share";

self.addEventListener("install", () => self.skipWaiting());

self.addEventListener("activate", (event) => {
  event.waitUntil((async () => {
    if (!SAVED_PAGES) {
      const names = (await caches.keys()).filter((name) => name.startsWith(PAGES_PREFIX));
      await Promise.all(names.map((name) => caches.delete(name)));
    }
    await self.clients.claim();
  })());
});

self.addEventListener("fetch", (event) => {
  const { request } = event;
  const url = new URL(request.url);
  if (request.method !== "POST" || request.mode !== "navigate" || url.origin !== self.location.origin) return;
  if (url.pathname === SHARE_TARGET) event.respondWith(receiveShare(request));
});

self.addEventListener("push", (event) => {
  // Safari already shows a message that it hands over like this.
  if (event.notification) return;
  let notification;
  let iconCount;
  try {
    ({ notification, app_badge: iconCount } = event.data.json());
  } catch {
    // Browsers expect every push to show something.
  }
  const { title = "Agentbox", body = "There is something new on the board.", navigate = BOARD_PAGE, tag, silent = false } = notification ?? {};
  event.waitUntil(Promise.all([
    self.registration.showNotification(title, {
      body,
      icon: "/icons/agentbox-192.png",
      data: { navigate },
      silent,
      // Without renotify, one that replaces another never makes a sound.
      ...(tag ? { tag, renotify: !silent } : {})
    }),
    showIconCount(iconCount)
  ]));
});

self.addEventListener("notificationclick", (event) => {
  event.notification.close();
  event.waitUntil(openPage(new URL(event.notification.data?.navigate ?? BOARD_PAGE, self.location.origin)));
});

if (SAVED_PAGES) {
  // The page asks before it saves anything. No answer means that saving is off.
  self.addEventListener("message", (event) => {
    if (event.data === "saves-pages?") event.ports[0]?.postMessage(true);
  });

  self.addEventListener("fetch", (event) => {
    const { request } = event;
    const url = new URL(request.url);
    if (request.method !== "GET" || url.origin !== self.location.origin) return;
    if (request.mode === "navigate") {
      if (url.pathname === BOARD_PAGE) event.respondWith(networkFirst(request, BOARD_PAGE));
      else if (/^\/threads\/[^/]+$/.test(url.pathname)) event.respondWith(networkFirst(request, THREAD_PAGE));
    } else if (url.pathname.startsWith("/_next/static/")) {
      // A file under this address never changes. The name comes from its content.
      event.respondWith(findSaved(url.pathname + url.search).then((saved) => saved ?? fetch(request)));
    } else if (url.pathname.startsWith("/brands/") || url.pathname === "/icon.svg") {
      event.respondWith(networkFirst(request, url.pathname));
    }
  });
}

/** The board tells the person when a share could not be kept. */
async function receiveShare(request) {
  let result = "failed";
  try {
    const form = await request.formData();
    const shares = await caches.open(SHARES_CACHE);
    await shares.put(`${SHARE_TARGET}/${crypto.randomUUID()}`, new Response(form));
    result = "received";
  } catch {
    // The form is damaged, or the device is full.
  }
  return Response.redirect(`${self.location.origin}${BOARD_PAGE}?${SHARE_PARAM}=${result}`, 303);
}

/** Android has no number on the icon. It shows a dot by itself. */
async function showIconCount(count) {
  if (count === undefined) return;
  try {
    await self.navigator.setAppBadge?.(Number(count));
  } catch {
    // The app isn't installed, or may not change its icon.
  }
}

/** Uses the window that is open already, if there is one. */
async function openPage(url) {
  if (url.origin !== self.location.origin) return;
  const windows = await self.clients.matchAll({ type: "window", includeUncontrolled: true });
  const shown = windows.find((each) => each.focused) ?? windows.find((each) => each.visibilityState === "visible") ?? windows[0];
  try {
    if (shown && await (await shown.focus()).navigate(url.href)) return;
  } catch {
    // It has closed since, or this worker doesn't control it.
  }
  await self.clients.openWindow(url.href);
}

async function networkFirst(request, savedAs) {
  try {
    return await fetch(request);
  } catch (error) {
    const saved = await findSaved(savedAs);
    if (saved) return saved;
    throw error;
  }
}

/** Looks in the newest complete set. There are two only while an old one is being deleted. */
async function findSaved(url) {
  const names = (await caches.keys()).filter((name) => name.startsWith(PAGES_PREFIX)).reverse();
  for (const name of names) {
    const set = await caches.open(name);
    if (await set.match(COMPLETE)) return set.match(url, { ignoreVary: true });
  }
}
