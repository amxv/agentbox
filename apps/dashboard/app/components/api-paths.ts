/** API paths shared by views that prefetch for one another, and the way to the sign-in page. `lib/offline-store.ts` recognises the ones it saves. */
export function threadViewPath(threadId: string) {
  return `/api/threads/${encodeURIComponent(threadId)}/view`;
}

/** The thread that the address bar is on. */
export function threadIdFromPath(pathname: string) {
  const [, section, id, ...rest] = pathname.split("/");
  return section === "threads" && id && rest.length === 0 ? decodeURIComponent(id) : null;
}

export function threadDisplayPreferencePath(threadId: string) {
  return `/api/threads/${encodeURIComponent(threadId)}/display-preference`;
}

/** Signing in returns to the same address, including a link to one post. */
export function loginPathForCurrentPage() {
  const current = window.location.pathname + window.location.search;
  // Two requests can both find the session gone, and the first one has already left.
  return window.location.pathname === "/login" ? current : `/login?next=${encodeURIComponent(current)}`;
}
