import type { Share } from "./pending-shares";

/** A finished upload, ready to be attached to a post. */
export type UploadedAsset = { upload_id: string };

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
  /** Names only. A browser can't keep chosen files across a reload, except those of a share. */
  fileNames: string[];
  /** Shares from other apps that this draft came from. Their files stay in `pending-shares.ts` until the draft is gone. */
  shareIds?: string[];
  /** The new thread, once it exists and only its first post is missing. */
  threadId?: string;
  /** Idempotency key for creating the thread. */
  threadKey?: string;
  /** Idempotency key for the post. */
  postKey?: string;
  /** The files as the last try sent them. Only the same uploads repeat the same post. */
  uploads?: UploadedAsset[];
};

type DraftStorage = Pick<Storage, "length" | "key" | "getItem" | "setItem" | "removeItem">;

const DRAFT_PREFIX = "agentbox:draft:v1:";

/**
 * The draft slots for a thread that doesn't exist yet. Every other slot is a
 * thread ID. What was shared from another app has a slot of its own, so that
 * it never mixes with a thread that the person was already writing.
 */
export const NEW_THREAD_SLOT = "new";
export const SHARED_SLOT = "shared";

export const EMPTY_DRAFT: PostDraft = { title: "", body: "", fileNames: [] };

export function draftStorageKey(userId: string, slot: string) {
  return `${DRAFT_PREFIX}${encodeURIComponent(userId)}:${encodeURIComponent(slot)}`;
}

export function isDraftEmpty(draft: PostDraft) {
  return !draft.title.trim() && !draft.body.trim() && draft.fileNames.length === 0 && !draft.threadId;
}

/** Applies an edit. Changed content is a new request, so it no longer carries the old one's key and uploads. */
export function editDraft(draft: PostDraft, changes: Partial<Pick<PostDraft, "title" | "body" | "fileNames">>): PostDraft {
  const next = { ...draft, ...changes };
  if (changes.title !== undefined && changes.title !== draft.title) delete next.threadKey;
  if (changes.fileNames !== undefined || (changes.body !== undefined && changes.body !== draft.body)) {
    delete next.postKey;
    delete next.uploads;
  }
  return next;
}

function joinText(...parts: string[]) {
  return parts.filter((part) => part.trim()).join("\n\n");
}

/** Puts a share into the draft for shares, after anything shared before that is still waiting there. */
export function addShare(draft: PostDraft, share: Share): PostDraft {
  const extraTitle = draft.title.trim() ? share.title : "";
  return {
    ...editDraft(draft, {
      title: draft.title.trim() ? draft.title : share.title,
      body: joinText(draft.body, extraTitle, share.text),
      fileNames: [...draft.fileNames, ...share.files.map((file) => file.name)]
    }),
    shareIds: [...draft.shareIds ?? [], share.id]
  };
}

/** Puts a draft for a new thread after what is already written for an existing one. The title becomes the first line. */
export function moveDraft(from: PostDraft, to: PostDraft): PostDraft {
  const shareIds = [...to.shareIds ?? [], ...from.shareIds ?? []];
  return {
    ...editDraft(to, {
      body: joinText(to.body, from.body.includes(from.title.trim()) ? "" : from.title.trim(), from.body),
      fileNames: [...to.fileNames, ...from.fileNames]
    }),
    ...(shareIds.length > 0 ? { shareIds } : {})
  };
}

/** Finds the files of a restored draft again, by name. What isn't there has to be chosen again. */
export function findFiles<T extends { name: string }>(names: string[], available: T[]) {
  const left = [...available];
  return names.flatMap((name) => {
    const index = left.findIndex((file) => file.name === name);
    return index < 0 ? [] : left.splice(index, 1);
  });
}

/** The names that have no file. */
export function missingFiles(names: string[], files: { name: string }[]) {
  const left = files.map((file) => file.name);
  return names.filter((name) => {
    const index = left.indexOf(name);
    if (index >= 0) left.splice(index, 1);
    return index < 0;
  });
}

function optionalString(value: unknown) {
  return typeof value === "string" && value ? value : undefined;
}

function strings(value: unknown): string[] {
  return Array.isArray(value) ? value.filter((item) => typeof item === "string") : [];
}

function uploadedAssets(value: unknown): UploadedAsset[] | undefined {
  if (!Array.isArray(value)) return undefined;
  const uploads = value.flatMap((item) => optionalString(item?.upload_id) ? [{ upload_id: item.upload_id as string }] : []);
  return uploads.length > 0 ? uploads : undefined;
}

function parseDraft(raw: string | null): PostDraft {
  try {
    const value = JSON.parse(raw ?? "null");
    if (!value || typeof value !== "object") return EMPTY_DRAFT;
    return {
      title: optionalString(value.title) ?? "",
      body: optionalString(value.body) ?? "",
      fileNames: strings(value.fileNames),
      shareIds: strings(value.shareIds).length > 0 ? strings(value.shareIds) : undefined,
      threadId: optionalString(value.threadId),
      threadKey: optionalString(value.threadKey),
      postKey: optionalString(value.postKey),
      uploads: uploadedAssets(value.uploads)
    };
  } catch {
    return EMPTY_DRAFT;
  }
}

/**
 * Whether the next try has to send the files again. Prepared uploads expire
 * after a few minutes. While an earlier try is still attaching them they are
 * kept, because other uploads would make it a different post, and post twice.
 */
export function needsNewUploads(errorCode: string | undefined) {
  return errorCode !== undefined && errorCode.startsWith("UPLOAD_") && errorCode !== "UPLOAD_FINALIZING";
}

/** Reads a draft back after a reload. A post with files can be repeated as it was only if they had all been uploaded. */
export function restoreDraft(storage: DraftStorage, key: string): PostDraft {
  const draft = parseDraft(storage.getItem(key));
  return draft.fileNames.length > 0 && !draft.uploads ? { ...draft, postKey: undefined } : draft;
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
