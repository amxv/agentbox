/**
 * What a person has typed but not posted yet, for one thread or for a new one.
 *
 * It also remembers how far a failed attempt got, so that trying again
 * repeats the same request instead of posting twice.
 */
export type PostDraft = {
  /** Only used for a new thread. */
  title: string;
  body: string;
  /** Names only. A browser can't keep chosen files across a reload. */
  fileNames: string[];
  /** The new thread, once it exists and only its first post is missing. */
  threadId?: string;
  /** Idempotency key for creating the thread. */
  threadKey?: string;
  /** Idempotency key for the post. */
  postKey?: string;
};

type DraftStorage = Pick<Storage, "length" | "key" | "getItem" | "setItem" | "removeItem">;

const DRAFT_PREFIX = "agentbox:draft:v1:";

/** The draft slot for a thread that doesn't exist yet. Every other slot is a thread ID. */
export const NEW_THREAD_SLOT = "new";

export const EMPTY_DRAFT: PostDraft = { title: "", body: "", fileNames: [] };

export function draftStorageKey(userId: string, slot: string) {
  return `${DRAFT_PREFIX}${encodeURIComponent(userId)}:${encodeURIComponent(slot)}`;
}

export function isDraftEmpty(draft: PostDraft) {
  return !draft.title.trim() && !draft.body.trim() && draft.fileNames.length === 0 && !draft.threadId;
}

/** Applies an edit. Changed content is a new request, so it no longer carries the old one's key. */
export function editDraft(draft: PostDraft, changes: Partial<Pick<PostDraft, "title" | "body" | "fileNames">>): PostDraft {
  const next = { ...draft, ...changes };
  if (changes.title !== undefined && changes.title !== draft.title) delete next.threadKey;
  if (changes.fileNames !== undefined || (changes.body !== undefined && changes.body !== draft.body)) delete next.postKey;
  return next;
}

function optionalString(value: unknown) {
  return typeof value === "string" && value ? value : undefined;
}

function parseDraft(raw: string | null): PostDraft {
  try {
    const value = JSON.parse(raw ?? "null");
    if (!value || typeof value !== "object") return EMPTY_DRAFT;
    return {
      title: optionalString(value.title) ?? "",
      body: optionalString(value.body) ?? "",
      fileNames: Array.isArray(value.fileNames) ? value.fileNames.filter((name: unknown) => typeof name === "string") : [],
      threadId: optionalString(value.threadId),
      threadKey: optionalString(value.threadKey),
      postKey: optionalString(value.postKey)
    };
  } catch {
    return EMPTY_DRAFT;
  }
}

/** Reads a draft back after a reload. Its files are gone, so a post that had files can't be repeated as it was. */
export function restoreDraft(storage: DraftStorage, key: string): PostDraft {
  const draft = parseDraft(storage.getItem(key));
  return draft.fileNames.length > 0 ? { ...draft, postKey: undefined } : draft;
}

export function storeDraft(storage: DraftStorage, key: string, draft: PostDraft) {
  if (isDraftEmpty(draft)) storage.removeItem(key);
  else storage.setItem(key, JSON.stringify(draft));
}

/** Removes a draft once it is posted, unless another tab or a later visit has started a different one. */
export function removePostedDraft(storage: DraftStorage, key: string, postKey: string) {
  if (parseDraft(storage.getItem(key)).postKey === postKey) storage.removeItem(key);
}

/** Removes the drafts on this device: everyone's, or everyone's but one person's. */
export function removeDrafts(storage: DraftStorage, exceptUserId?: string) {
  const kept = exceptUserId === undefined ? undefined : draftStorageKey(exceptUserId, "");
  const keys = Array.from({ length: storage.length }, (_, index) => storage.key(index));
  for (const key of keys) {
    if (key?.startsWith(DRAFT_PREFIX) && !(kept && key.startsWith(kept))) storage.removeItem(key);
  }
}
