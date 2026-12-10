/** API paths shared by views that prefetch for one another. */
export function threadViewPath(threadId: string) {
  return `/api/threads/${encodeURIComponent(threadId)}/view`;
}

export function threadDisplayPreferencePath(threadId: string) {
  return `/api/threads/${encodeURIComponent(threadId)}/display-preference`;
}
