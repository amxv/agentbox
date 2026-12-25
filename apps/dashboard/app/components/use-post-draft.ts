"use client";

import { useEffect, useEffectEvent, useRef, useState } from "react";
import {
  draftStorageKey,
  editDraft,
  EMPTY_DRAFT,
  findFiles,
  isDraftEmpty,
  missingFiles,
  moveDraft,
  needsNewUploads,
  NEW_THREAD_SLOT,
  removeDrafts,
  removePostedDraft,
  restoreDraft,
  SHARED_SLOT,
  storeDraft,
  type PostDraft
} from "@/lib/post-draft";
import {
  createDashboardThread,
  postDashboardMessage,
  uploadDashboardFiles,
  WriteError
} from "./agentbox-write";
import { usePanelSession } from "./panel-session";
import { clearShares, forgetShares, loadSharedFiles } from "./shares";

/** Saving a draft is best-effort: private browsing and full storage must not get in the way of posting. */
function withStorage<T>(action: (storage: Storage) => T): T | undefined {
  try {
    return action(window.localStorage);
  } catch {
    return undefined;
  }
}

/** Removes saved drafts and what was shared from other apps, so that none is left for the next person who signs in. */
export async function clearDrafts(exceptUserId?: string) {
  withStorage((storage) => removeDrafts(storage, exceptUserId));
  await clearShares(exceptUserId);
}

/** Files on their way from the draft of a new thread to the draft of an existing one. */
let movedFiles: { slot: string; files: File[] } | null = null;

export type PostDraftState = ReturnType<typeof usePostDraft>;

/**
 * The text, title and files of a post being written, and the sending of it.
 *
 * Text is saved on the device as it is typed. While the content stays the
 * same, trying again repeats the same request: same key, same uploads, and
 * the same new thread if that part already worked.
 *
 * Files are kept only for as long as the tab, except those that were shared
 * from another app. A restored draft finds them again. Files that the last try
 * had uploaded are not needed again, because their uploads are kept.
 *
 * Render it only once the session has loaded, and key the component by slot,
 * because the saved draft is read once.
 */
export function usePostDraft(slot: string) {
  const { auth } = usePanelSession();
  const userId = auth?.user_id;
  const storageKey = userId ? draftStorageKey(userId, slot) : null;
  const [draft, setDraft] = useState<PostDraft>(() => (
    (storageKey && withStorage((storage) => restoreDraft(storage, storageKey))) || EMPTY_DRAFT
  ));
  const [files, setFiles] = useState<File[]>([]);
  const [findingFiles, setFindingFiles] = useState(draft.fileNames.length > 0);
  const [busy, setBusy] = useState<"creating" | "posting" | null>(null);
  const [error, setError] = useState<{ title: string; detail: string } | null>(null);
  const running = useRef(false);

  const findDraftFiles = useEffectEvent(async () => {
    const moved = movedFiles?.slot === slot ? movedFiles.files : [];
    return findFiles(draft.fileNames, [...moved, ...await loadSharedFiles(draft.shareIds)]);
  });
  useEffect(() => {
    if (!findingFiles) return;
    let active = true;
    void findDraftFiles().then((found) => {
      if (!active) return;
      movedFiles = null;
      setFiles(found);
      setFindingFiles(false);
    });
    return () => { active = false; };
  }, [findingFiles]);

  function save(changed: PostDraft) {
    // An emptied draft is not kept, so the shares it came from would be left behind.
    const emptied = changed.shareIds !== undefined && isDraftEmpty(changed);
    if (emptied) void forgetShares(changed.shareIds);
    const next = emptied ? { ...changed, shareIds: undefined } : changed;
    setDraft(next);
    if (storageKey) withStorage((storage) => storeDraft(storage, storageKey, next));
    return next;
  }

  function edit(changes: Partial<Pick<PostDraft, "title" | "body">>) {
    save(editDraft(draft, changes));
  }

  /** `missing` are the names of files that are still to be chosen again. */
  function changeFiles(next: File[], missing: string[]) {
    setFiles(next);
    save(editDraft(draft, { fileNames: [...missing, ...next.map((file) => file.name)] }));
  }

  async function run<T>(kind: "creating" | "posting", work: () => Promise<T>): Promise<T | undefined> {
    if (running.current) return undefined;
    running.current = true;
    setBusy(kind);
    setError(null);
    try {
      return await work();
    } catch (err) {
      setError({
        title: kind === "creating" ? "Could not create thread" : "Could not post",
        detail: err instanceof Error ? err.message : String(err)
      });
      return undefined;
    } finally {
      running.current = false;
      setBusy(null);
    }
  }

  /** Adds this draft to the one of an existing thread, and tells whether that was possible. The shares it came from go with it. */
  function copyInto(threadId: string, from: PostDraft) {
    if (!userId) return false;
    const target = draftStorageKey(userId, threadId);
    return withStorage((storage) => {
      storeDraft(storage, target, moveDraft(from, restoreDraft(storage, target)));
      return true;
    }) ?? false;
  }

  function leaveTo(threadId: string) {
    movedFiles = { slot: threadId, files };
    setFiles([]);
    save(EMPTY_DRAFT);
  }

  /** Moves everything written here to an existing thread's draft. */
  function moveTo(threadId: string) {
    const moved = copyInto(threadId, draft);
    if (moved) leaveTo(threadId);
    else setError({ title: "Could not add this to the thread", detail: "There is no room left on this device to save it." });
    return moved;
  }

  /** Creates the new thread, or picks up the one an earlier attempt created. */
  async function ensureThread(current: PostDraft) {
    if (slot !== NEW_THREAD_SLOT && slot !== SHARED_SLOT) return { current, threadId: slot };
    if (current.threadId) return { current, threadId: current.threadId };
    const threadKey = current.threadKey ?? crypto.randomUUID();
    const started = save({ ...current, threadKey });
    try {
      const thread = await createDashboardThread(started.title.trim(), threadKey);
      return { current: save({ ...started, threadId: thread.id }), threadId: thread.id };
    } catch (err) {
      if (err instanceof WriteError && err.code === "IDEMPOTENCY_KEY_REUSED") save({ ...started, threadKey: undefined });
      throw err;
    }
  }

  /** Sends the post. Resolves to nothing if it failed, with the reason in `error`. */
  function post() {
    return run("posting", async () => {
      const { current, threadId } = await ensureThread(draft);
      const uploads = current.uploads ?? await uploadDashboardFiles(threadId, files);
      // Saved before sending, so that a reload in the middle still repeats this request.
      const postKey = current.postKey ?? crypto.randomUUID();
      const sent = save({ ...current, postKey, uploads: uploads.length > 0 ? uploads : undefined });
      try {
        const message = await postDashboardMessage(threadId, sent.body, uploads, postKey);
        setDraft(EMPTY_DRAFT);
        setFiles([]);
        if (storageKey) withStorage((storage) => removePostedDraft(storage, storageKey, postKey));
        void forgetShares(current.shareIds);
        return { threadId, messageId: message.id };
      } catch (err) {
        if (err instanceof WriteError && needsNewUploads(err.code)) save({ ...sent, uploads: undefined });
        if (err instanceof WriteError && err.code === "IDEMPOTENCY_KEY_REUSED") save({ ...sent, postKey: undefined });
        throw err;
      }
    });
  }

  /**
   * Opens the new thread without posting, creating it if needed. Anything
   * already written moves to that thread's own draft.
   */
  function createEmpty() {
    return run("creating", async () => {
      const { current, threadId } = await ensureThread(draft);
      copyInto(threadId, { ...current, title: "" });
      leaveTo(threadId);
      return threadId;
    });
  }

  function discard() {
    void forgetShares(draft.shareIds);
    setFiles([]);
    setError(null);
    save(EMPTY_DRAFT);
  }

  const missing = findingFiles ? [] : missingFiles(draft.fileNames, files);
  const uploadedFileNames = draft.uploads ? missing : [];

  return {
    title: draft.title,
    body: draft.body,
    files,
    /** Names of files chosen before a reload, which have to be chosen again. */
    lostFileNames: draft.uploads ? [] : missing,
    /** Names of files that are no longer here, but that the last try had uploaded. They are part of the next one. */
    uploadedFileNames,
    /** The thread exists already, and only its first post is missing. */
    threadCreated: Boolean(draft.threadId),
    hasContent: Boolean(draft.body.trim()) || files.length > 0 || uploadedFileNames.length > 0,
    hasDraft: Boolean(draft.body.trim()) || draft.fileNames.length > 0,
    busy: busy ?? (findingFiles ? "finding files" as const : null),
    error,
    setTitle: (title: string) => edit({ title }),
    setBody: (body: string) => edit({ body }),
    addFiles: (added: File[]) => { if (added.length > 0) changeFiles([...files, ...added], missingFiles(missing, added)); },
    removeFile: (index: number) => changeFiles(files.filter((_, fileIndex) => fileIndex !== index), missing),
    forgetMissingFiles: () => changeFiles(files, []),
    post,
    createEmpty,
    moveTo,
    discard
  };
}
