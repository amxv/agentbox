/** The ordinary HTTPS URL remains the reliable, shareable thread deep link. */
export function threadWebUrl(origin: string, threadId: string): string {
  const base = new URL(origin);
  if ((base.protocol !== "https:" && base.protocol !== "http:") || base.username || base.password) {
    throw new Error("Expected an HTTP(S) dashboard origin");
  }
  if (!threadId.trim()) throw new Error("Thread ID is required");
  return new URL(`/threads/${encodeURIComponent(threadId)}`, base).toString();
}
