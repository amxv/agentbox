"use client";

import { useRef, useState } from "react";
import {
  draftStorageKey,
  editDraft,
  EMPTY_DRAFT,
  NEW_THREAD_SLOT,
  removeDrafts,
  removePostedDraft,
  restoreDraft,
  storeDraft,
  type PostDraft
} from "@/lib/post-draft";
import {
  createDashboardThread,
  postDashboardMessage,
  uploadDashboardFiles,
  WriteError,
  type UploadedAsset
} from "./agentbox-write";
import { usePanelSession } from "./panel-session";

/** Saving a draft is best-effort: private browsing and full storage must not get in the way of posting. */
function withStorage<T>(action: (storage: Storage) => T): T | undefined {
  try {
    return action(window.localStorage);
  } catch {
    return undefined;
  }
}

/** Removes saved drafts, so that none is left for the next person who signs in. */
export function clearDrafts(exceptUserId?: string) {
  withStorage((storage) => removeDrafts(storage, exceptUserId));
}

export type PostDraftState = ReturnType<typeof usePostDraft>;

/**
 * The text, title and files of a post being written, and the sending of it.
 *
 * Text is saved on the device as it is typed. While the content stays the
 * same, trying again repeats the same request: same key, same uploads, and
 * the same new thread if that part already worked.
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
  const [busy, setBusy] = useState<"creating" | "posting" | null>(null);
  const [error, setError] = useState<{ title: string; detail: string } | null>(null);
  const uploads = useRef<UploadedAsset[] | null>(null);
  const running = useRef(false);

  function save(next: PostDraft) {
    setDraft(next);
    if (storageKey) withStorage((storage) => storeDraft(storage, storageKey, next));
    return next;
  }

  function edit(changes: Partial<Pick<PostDraft, "title" | "body">>) {
    const next = save(editDraft(draft, changes));
    if (!next.postKey) uploads.current = null;
  }

  function changeFiles(next: File[]) {
    setFiles(next);
    uploads.current = null;
    save(editDraft(draft, { fileNames: next.map((file) => file.name) }));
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

  /** Creates the new thread, or picks up the one an earlier attempt created. */
  async function ensureThread(current: PostDraft) {
    if (slot !== NEW_THREAD_SLOT) return { current, threadId: slot };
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
      uploads.current ??= await uploadDashboardFiles(threadId, files);
      // Saved before sending, so that a reload in the middle still repeats this request.
      const postKey = current.postKey ?? crypto.randomUUID();
      save({ ...current, postKey });
      try {
        const message = await postDashboardMessage(threadId, current.body, uploads.current, postKey);
        uploads.current = null;
        setDraft(EMPTY_DRAFT);
        setFiles([]);
        if (storageKey) withStorage((storage) => removePostedDraft(storage, storageKey, postKey));
        return { threadId, messageId: message.id };
      } catch (err) {
        // Prepared uploads expire after a few minutes. The next try sends the files again.
        if (err instanceof WriteError && err.code?.startsWith("UPLOAD_")) uploads.current = null;
        if (err instanceof WriteError && err.code === "IDEMPOTENCY_KEY_REUSED") save({ ...current, postKey: undefined });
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
      if (userId) {
        withStorage((storage) => storeDraft(storage, draftStorageKey(userId, threadId), { ...EMPTY_DRAFT, body: current.body, fileNames: current.fileNames }));
      }
      setFiles([]);
      save(EMPTY_DRAFT);
      return threadId;
    });
  }

  return {
    title: draft.title,
    body: draft.body,
    files,
    /** Names of files chosen before a reload, which have to be chosen again. */
    lostFileNames: files.length === 0 ? draft.fileNames : [],
    /** The thread exists already, and only its first post is missing. */
    threadCreated: Boolean(draft.threadId),
    hasContent: Boolean(draft.body.trim()) || files.length > 0,
    hasDraft: Boolean(draft.body.trim()) || draft.fileNames.length > 0,
    busy,
    error,
    setTitle: (title: string) => edit({ title }),
    setBody: (body: string) => edit({ body }),
    addFiles: (added: File[]) => { if (added.length > 0) changeFiles([...files, ...added]); },
    removeFile: (index: number) => changeFiles(files.filter((_, fileIndex) => fileIndex !== index)),
    forgetLostFiles: () => changeFiles([]),
    post,
    createEmpty
  };
}
