"use client";

import {
  ChevronDownIcon,
  ChevronsDownUpIcon,
  ChevronsUpDownIcon,
  CloudOffIcon,
  DownloadIcon,
  EyeIcon,
  FileTextIcon,
  MessageSquareIcon,
  ShieldAlertIcon
} from "lucide-react";
import { usePathname, useRouter, useSearchParams } from "next/navigation";
import { Fragment, useCallback, useEffect, useEffectEvent, useMemo, useRef, useState, useSyncExternalStore } from "react";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger
} from "@/components/ui/collapsible";
import {
  Empty,
  EmptyDescription,
  EmptyHeader,
  EmptyMedia,
  EmptyTitle
} from "@/components/ui/empty";
import { Skeleton } from "@/components/ui/skeleton";
import { Spinner } from "@/components/ui/spinner";
import { firstNewPost } from "@/lib/new-posts";
import { isFromCli, type PostedVia } from "@/lib/thread-source";
import { cn } from "@/lib/utils";
import { BusyLabel } from "../../components/busy-label";
import { CopyButton } from "../../components/copy-button";
import { MessageContent } from "./message-content";
import { MessageMenu } from "./message-menu";
import { AddPost } from "../../components/add-post";
import { ApiError, dropCached, fetchCached, fetchOrSaved, readCache, UnauthorizedError, type Loaded } from "../../components/api-cache";
import { apiFetch, NoAnswerError } from "../../components/api-fetch";
import { loginPathForCurrentPage, threadIdFromPath, threadViewPath } from "../../components/api-paths";
import { useThreadTitle } from "../../components/use-thread-title";
import { ThreadMenu } from "./thread-menu";
import { ThreadVisibilityControl } from "./thread-visibility-control";
import { attributionLabel } from "../../components/attribution";
import { markThreadShown, shownPosition, updateReaderState, type ReaderState } from "../../components/reader-state";
import { NeedsConnection, SavedCopyNotice } from "../../components/saved-copy-notice";
import { noteThreadOpened } from "../../components/saved-copies";
import { ThreadSourceIcon } from "../../components/thread-source-icon";
import { clearNotifications } from "../../components/notifications";
import { useOffline } from "../../components/use-offline";
import { ThreadMarkdownPreviewButton, useThreadMarkdownPreview } from "../../components/thread-markdown-preview";
import { isPlainTextMessage } from "./markdown-utils";
import { usePanelSession } from "../../components/panel-session";
import { MonoValue, PanelMain } from "../../components/panel-shell";

const THREAD_POLL_INTERVAL_MS = 60_000;

/** Attachment contents never change, so a preview read once is kept for the tab's lifetime. */
const markdownPreviewCache = new Map<string, string>();
const LARGE_MARKDOWN_THRESHOLD = 300_000;

type Asset = {
  id: string;
  file_name: string;
  mime_type: string | null;
  size_bytes: number;
  download_path?: string | null;
  preview_path?: string | null;
  purged_at?: string | null;
  unavailable?: boolean;
  unavailable_reason?: string;
};

type AssetResolution = {
  available: boolean;
  download_url?: string;
  preview_url?: string;
  preview_failed?: boolean;
  unavailable_reason?: string;
};

type Message = {
  id: string;
  author: string;
  body: string;
  body_content_type?: string | null;
  created_at: string;
  assets: Asset[];
  created_by_user_id?: string;
  created_by_user_display_name?: string;
  created_by_actor_name?: string;
  posted_via?: PostedVia;
};

type Thread = {
  id: string;
  title: string;
  updated_at: string;
  created_by: string;
  created_by_user_display_name?: string;
  created_by_actor_name?: string;
  posted_via?: PostedVia;
  visibility_summary: { owned_by_me: boolean };
  reader?: ReaderState;
  messages: Message[];
};

function formatDate(value: string) {
  return new Date(value).toLocaleString(undefined, {
    dateStyle: "medium",
    timeStyle: "short"
  });
}

function formatCompactDate(value: string) {
  return new Date(value).toLocaleString(undefined, {
    month: "short", day: "numeric", hour: "numeric", minute: "2-digit"
  });
}

function formatBytes(bytes: number) {
  if (!Number.isFinite(bytes) || bytes <= 0) return "0 B";
  const units = ["B", "KB", "MB", "GB"];
  const index = Math.min(Math.floor(Math.log(bytes) / Math.log(1024)), units.length - 1);
  const value = bytes / 1024 ** index;
  return `${value.toFixed(value >= 10 || index === 0 ? 0 : 1)} ${units[index]}`;
}

function getMessagePreview(body: string) {
  const normalized = body.replace(/\s+/g, " ").trim();
  if (!normalized) return "Empty message";
  return normalized.length > 150 ? `${normalized.slice(0, 150)}…` : normalized;
}

function getMessageKind(contentType?: string | null) {
  if (!contentType) return "Auto";
  if (contentType.includes("markdown")) return "Markdown";
  if (contentType.includes("plain")) return "Plain text";
  return contentType;
}

function isPreviewableImage(asset: Asset) {
  return Boolean(asset.preview_path && asset.mime_type?.toLowerCase().startsWith("image/") && !asset.purged_at);
}

function isMarkdownAsset(asset: Asset) {
  const mimeType = asset.mime_type?.toLowerCase().trim() ?? "";
  if (mimeType.startsWith("text/markdown")) return true;
  return /\.(md|markdown|mdown|mkd)$/i.test(asset.file_name);
}

type ThreadViewResponse = { thread: Thread };

/** A post to bring to the top of the screen once it is there. */
type ScrollTarget = { messageId: string; focus: boolean };

/**
 * Scrolls a post to the top, and keeps it there for a moment while the page
 * settles. Safari doesn't adjust the scroll position when something above
 * changes height, such as a title whose font has just loaded.
 */
function scrollToPost(article: HTMLElement) {
  const align = () => article.scrollIntoView({ block: "start" });
  const observer = new ResizeObserver(align);
  const inputs = ["wheel", "touchstart", "pointerdown", "keydown"] as const;
  function stop() {
    observer.disconnect();
    window.clearTimeout(timer);
    for (const input of inputs) window.removeEventListener(input, stop, true);
  }
  const timer = window.setTimeout(stop, 2_000);
  for (const input of inputs) window.addEventListener(input, stop, { capture: true, passive: true });
  align();
  observer.observe(document.body);
  return stop;
}

/**
 * The posts this person had not been shown when the thread was opened, which
 * can include their own. `shown` is how far this tab had shown it before,
 * which a cached copy may not know yet.
 */
function unseenMessages(thread: Thread | null | undefined, shown: number) {
  if (!thread?.reader?.unread_count) return [];
  return thread.messages.slice(Math.max(thread.reader.last_read_position, shown));
}

function initiallyExpanded(thread: Thread | null | undefined, linkedMessageId: string | null, shown: number) {
  const expanded = new Set(linkedMessageId ? [linkedMessageId] : []);
  if (thread?.messages.length === 1) expanded.add(thread.messages[0].id);
  for (const message of unseenMessages(thread, shown)) expanded.add(message.id);
  return expanded;
}

const subscribeToNothing = () => () => undefined;

/**
 * Reads the thread's ID from the address once React has taken over the page.
 * Without a connection every thread opens from one saved page, so nothing
 * that depends on the ID may be in the HTML.
 */
export function ThreadView() {
  const threadId = threadIdFromPath(usePathname());
  const mounted = useSyncExternalStore(subscribeToNothing, () => true, () => false);
  if (!mounted || !threadId) {
    return (
      <PanelMain className="gap-6 pb-10 sm:gap-8 sm:pb-14">
        <div className="flex flex-col gap-3 border-b pb-6" aria-hidden="true">
          <Skeleton className="h-8 w-3/5 max-w-md" />
          <Skeleton className="h-4 w-52" />
        </div>
        <MessageSkeleton />
      </PanelMain>
    );
  }
  return <OpenThread key={threadId} threadId={threadId} />;
}

function OpenThread({ threadId }: { threadId: string }) {
  const router = useRouter();
  const { auth, loading: sessionLoading } = usePanelSession();
  // A link to one post opens the thread there, with that post expanded.
  const linkedMessageId = useSearchParams().get("message");
  const [thread, setThread] = useState<Thread | null>(() => readCache<ThreadViewResponse>(threadViewPath(threadId))?.thread ?? null);
  const [shownBefore] = useState(() => shownPosition(threadId));
  const [loading, setLoading] = useState(() => thread === null);
  const [error, setError] = useState<string | null>(null);
  /** When the thread on screen was saved, if there was no connection to load it. */
  const [savedAt, setSavedAt] = useState<number | undefined>();
  const [needsConnection, setNeedsConnection] = useState(false);
  const offline = useOffline() || savedAt !== undefined;
  const [changingState, setChangingState] = useState(false);
  const [stateError, setStateError] = useState<{ title: string; text: string } | null>(null);
  const [expandedMessages, setExpandedMessages] = useState<Set<string>>(() => initiallyExpanded(thread, linkedMessageId, shownBefore));
  // The "New since you last looked" line stays where it was when the thread
  // opened. Until the server has answered, a cached copy decides.
  const [unseen, setUnseen] = useState<Message[]>(() => unseenMessages(thread, shownBefore));
  // Until it is known who is reading, their own posts can't be told apart.
  const firstNewId = sessionLoading ? undefined : firstNewPost(unseen, auth?.user_id)?.id;
  const [answered, setAnswered] = useState(false);
  const [scrollTarget, setScrollTarget] = useState<ScrollTarget | null>(() => linkedMessageId ? { messageId: linkedMessageId, focus: true } : null);
  const [openedLink, setOpenedLink] = useState(linkedMessageId);
  if (linkedMessageId !== openedLink) {
    // Another link was followed while this thread was already open.
    setOpenedLink(linkedMessageId);
    if (linkedMessageId) {
      setScrollTarget({ messageId: linkedMessageId, focus: true });
      setExpandedMessages((current) => new Set(current).add(linkedMessageId));
    }
  }
  const [rawMessageOverrides, setRawMessageOverrides] = useState<Record<string, boolean>>({});
  const [assetResolutions, setAssetResolutions] = useState<Record<string, AssetResolution>>({});
  const [assetBusy, setAssetBusy] = useState<string | null>(null);
  const [downloadAllBusy, setDownloadAllBusy] = useState<string | null>(null);
  const [markdownPreviewBodies, setMarkdownPreviewBodies] = useState<Record<string, string>>({});
  const [markdownPreviewErrors, setMarkdownPreviewErrors] = useState<Record<string, string>>({});
  const [expandedMarkdownPreviews, setExpandedMarkdownPreviews] = useState<Set<string>>(() => new Set());
  const markdownPreview = useThreadMarkdownPreview(threadId);
  useThreadTitle(thread);
  const currentThread = useRef<Thread | null>(null);
  const probedAt = useRef(Date.now());
  const pendingProbe = useRef(false);
  const previewRequests = useRef(new Map<string, AbortController>());

  useEffect(() => {
    const controllers = previewRequests.current;
    return () => {
      for (const controller of controllers.values()) controller.abort();
      controllers.clear();
    };
  }, [threadId]);

  const loadThread = useCallback(async function loadThread(options: { quiet?: boolean; signal?: AbortSignal } = {}) {
    const url = threadViewPath(threadId);

    function apply(nextThread: Thread, quiet: boolean) {
      const previousIDs = new Set(currentThread.current?.messages.map((message) => message.id) ?? []);
      const known = currentThread.current !== null;
      currentThread.current = nextThread;
      setThread(nextThread);
      setExpandedMessages((current) => {
        const next = new Set<string>();
        for (const message of nextThread.messages) {
          if (current.has(message.id)) next.add(message.id);
          else if (known && quiet && !previousIDs.has(message.id)) next.add(message.id);
        }
        if (!known) for (const id of initiallyExpanded(nextThread, null, shownBefore)) next.add(id);
        return next;
      });
    }

    // A cached copy (from an earlier visit or a hover prefetch) renders at once;
    // the request below then refreshes it in place.
    const cached = options.quiet ? undefined : readCache<ThreadViewResponse>(url)?.thread;
    if (!options.quiet) {
      setError(null);
      setNeedsConnection(false);
      setAssetResolutions({});
      setMarkdownPreviewBodies({});
      setMarkdownPreviewErrors({});
      setExpandedMarkdownPreviews(new Set());
      if (cached) {
        apply(cached, false);
        setLoading(false);
      } else {
        setLoading(true);
      }
    }
    try {
      // A quiet refresh leaves the screen as it is when there is no answer.
      const { data, savedAt: copySavedAt }: Loaded<ThreadViewResponse> = options.quiet
        ? { data: await fetchCached<ThreadViewResponse>(url, options.signal) }
        : await fetchOrSaved<ThreadViewResponse>(url, options.signal);
      if (options.signal?.aborted) return;
      apply(data.thread, options.quiet || Boolean(cached));
      setSavedAt(copySavedAt);
      setNeedsConnection(false);
      if (!options.quiet) setUnseen(unseenMessages(data.thread, shownBefore));
    } catch (err) {
      if (err instanceof UnauthorizedError) {
        router.replace(loginPathForCurrentPage());
        return;
      }
      if (options.signal?.aborted) return;
      if (err instanceof ApiError && err.status === 404) {
        // It was deleted, or is no longer shared with this person.
        currentThread.current = null;
        setThread(null);
        setSavedAt(undefined);
        setNeedsConnection(false);
        setError(err.message);
      } else if (!options.quiet && !cached) {
        if (err instanceof NoAnswerError) setNeedsConnection(true);
        else setError(err instanceof Error ? err.message : String(err));
      }
    } finally {
      if (!options.quiet && !options.signal?.aborted) {
        setLoading(false);
        setAnswered(true);
      }
    }
  }, [router, shownBefore, threadId]);

  useEffect(() => {
    const controller = new AbortController();
    currentThread.current = null;
    const timeout = window.setTimeout(() => { void loadThread({ signal: controller.signal }); }, 0);
    return () => {
      controller.abort();
      window.clearTimeout(timeout);
    };
  }, [loadThread]);

  useEffect(() => { void noteThreadOpened(threadId); }, [threadId]);

  const outOfTouch = savedAt !== undefined || needsConnection;
  useEffect(() => {
    const controller = new AbortController();
    probedAt.current = Date.now();

    async function checkForNewMessages() {
      if (document.hidden || pendingProbe.current) return;
      if (!outOfTouch && !currentThread.current) return;
      pendingProbe.current = true;
      probedAt.current = Date.now();
      try {
        if (outOfTouch) {
          // A thread that was saved, or never came, has to be loaded whether or not anything changed.
          await loadThread({ quiet: true, signal: controller.signal });
          return;
        }
        const response = await apiFetch(`/api/threads/${encodeURIComponent(threadId)}/activity`, {
          cache: "no-store", signal: controller.signal
        });
        if (response.status === 401) {
          router.replace(loginPathForCurrentPage());
          return;
        }
        if (response.status === 404) {
          await loadThread({ quiet: true, signal: controller.signal });
          return;
        }
        if (!response.ok) return;
        const data = await response.json();
        if (!controller.signal.aborted && data.updated_at !== currentThread.current?.updated_at) {
          await loadThread({ quiet: true, signal: controller.signal });
        }
      } catch {
        // Background polling is best-effort; leave the existing reader usable.
      } finally {
        pendingProbe.current = false;
      }
    }

    function resume() {
      if (!document.hidden && Date.now() - probedAt.current >= THREAD_POLL_INTERVAL_MS) {
        void checkForNewMessages();
      }
    }

    function reconnect() {
      if (outOfTouch) void checkForNewMessages();
    }

    const timer = window.setInterval(() => { void checkForNewMessages(); }, THREAD_POLL_INTERVAL_MS);
    document.addEventListener("visibilitychange", resume);
    window.addEventListener("focus", resume);
    window.addEventListener("online", reconnect);
    return () => {
      controller.abort();
      window.clearInterval(timer);
      document.removeEventListener("visibilitychange", resume);
      window.removeEventListener("focus", resume);
      window.removeEventListener("online", reconnect);
    };
  }, [loadThread, outOfTouch, router, threadId]);

  useEffect(() => {
    const assets = thread?.messages.flatMap((message) => message.assets).filter(isPreviewableImage) ?? [];
    if (assets.length === 0 || offline) return;

    for (const asset of assets) {
      if (!asset.preview_path || previewRequests.current.has(asset.id)) continue;
      const controller = new AbortController();
      previewRequests.current.set(asset.id, controller);
      void apiFetch(asset.preview_path, { cache: "no-store", signal: controller.signal })
        .then(async (response) => {
          const data = await response.json().catch(() => ({}));
          if (!response.ok) {
            setAssetResolutions((current) => ({
              ...current,
              [asset.id]: { ...current[asset.id], available: true, preview_failed: true }
            }));
            return;
          }
          if (data.available === false) {
            setAssetResolutions((current) => ({
              ...current,
              [asset.id]: {
                available: false,
                unavailable_reason: data.unavailable_reason || "Attachment unavailable"
              }
            }));
            return;
          }
          if (typeof data.preview_url !== "string" || data.preview_url === "") return;
          setAssetResolutions((current) => ({
            ...current,
            [asset.id]: { ...current[asset.id], available: true, preview_url: data.preview_url }
          }));
        })
        .catch((err) => {
          if (err instanceof DOMException && err.name === "AbortError") return;
          // Tried again once there is a connection.
          if (err instanceof NoAnswerError) previewRequests.current.delete(asset.id);
          setAssetResolutions((current) => ({
            ...current,
            [asset.id]: { ...current[asset.id], available: true, preview_failed: true }
          }));
        });
    }

  }, [offline, thread]);

  // Opening a thread marks it read, up to the last message on screen. A tab in
  // the background has not shown anything yet. While a cached copy is on screen,
  // wait for the server: its answer has to say how far was read before now.
  // Leaving earlier counts as having seen the copy. Without a connection the
  // server can't be told, so the thread stays unread until it is opened with one.
  const messagesShown = !loading && markdownPreview.ready && !error;
  useEffect(() => {
    if (!thread || !messagesShown || offline) return;
    const { id, messages, reader } = thread;
    if (messages.length <= (reader?.last_read_position ?? 0)) return;
    function markShown() {
      if (!document.hidden) markThreadShown(id, messages.length);
    }
    if (!answered) return markShown;
    markShown();
    document.addEventListener("visibilitychange", markShown);
    return () => document.removeEventListener("visibilitychange", markShown);
  }, [answered, messagesShown, offline, thread]);

  // The person may have come from another notification than this thread's.
  useEffect(() => {
    if (!answered || !messagesShown || offline) return;
    function clear() {
      if (!document.hidden) void clearNotifications(threadId);
    }
    clear();
    document.addEventListener("visibilitychange", clear);
    return () => document.removeEventListener("visibilitychange", clear);
  }, [answered, messagesShown, offline, thread, threadId]);

  async function changeReaderState(change: Parameters<typeof updateReaderState>[1], failure: string) {
    if (!thread || changingState) return;
    setChangingState(true);
    setStateError(null);
    try {
      await updateReaderState(thread.id, change);
      dropCached("/api/threads?");
      await loadThread({ quiet: true });
    } catch (err) {
      setStateError({ title: failure, text: err instanceof Error ? err.message : String(err) });
    } finally {
      setChangingState(false);
    }
  }

  function toggleArchived() {
    // Archiving covers only what is on screen, so a post that arrived in the
    // meantime keeps the thread on the board and shows up in the reload.
    void changeReaderState(thread?.reader?.archived
      ? { archived: false }
      : { archived: true, read_through: thread?.messages.length }, "Could not change the archive");
  }

  function toggleMuted() {
    const muted = !thread?.reader?.muted;
    void changeReaderState({ muted }, `Could not ${muted ? "mute" : "unmute"} the thread`);
  }

  function showNewTitle(title: string) {
    setThread((current) => current && { ...current, title });
    void loadThread({ quiet: true });
  }

  // Bring the linked or just added post to the top. If it isn't in the thread as
  // loaded, look for newer posts. The second look is for a refresh that was already
  // under way when the post was added. After that, leave the page alone.
  const settledTarget = useRef<ScrollTarget | null>(null);
  const stopScrolling = useRef<(() => void) | null>(null);
  useEffect(() => () => stopScrolling.current?.(), []);
  const lookedFor = useRef<{ target: ScrollTarget; times: number } | null>(null);
  useEffect(() => {
    if (!scrollTarget || !messagesShown || settledTarget.current === scrollTarget) return;
    if (!thread?.messages.some((message) => message.id === scrollTarget.messageId)) {
      const times = lookedFor.current?.target === scrollTarget ? lookedFor.current.times : 0;
      if (times >= 2) return;
      lookedFor.current = { target: scrollTarget, times: times + 1 };
      void loadThread({ quiet: true });
      return;
    }
    const article = document.getElementById(scrollTarget.messageId);
    if (!article) return;
    settledTarget.current = scrollTarget;
    stopScrolling.current?.();
    stopScrolling.current = scrollToPost(article);
    if (scrollTarget.focus) article.focus({ preventScroll: true });
  }, [loadThread, messagesShown, scrollTarget, thread]);

  const assetCount = useMemo(
    () => thread?.messages.reduce((total, message) => total + message.assets.length, 0) ?? 0,
    [thread]
  );
  const plainTextCount = useMemo(
    () => thread?.messages.filter((message) => isPlainTextMessage(message.body, message.body_content_type)).length ?? 0,
    [thread]
  );
  const allExpanded = thread !== null && thread.messages.length > 0 && thread.messages.every((message) => expandedMessages.has(message.id));

  function toggleAllMessages() {
    if (!thread) return;
    setExpandedMessages(allExpanded ? new Set() : new Set(thread.messages.map((message) => message.id)));
  }

  function toggleMarkdownForMessage(messageId: string, enabled: boolean) {
    markdownPreview.setMessageMarkdown(messageId, enabled);
    setRawMessageOverrides((current) => {
      const next = { ...current };
      delete next[messageId];
      return next;
    });
  }

  function toggleMessage(messageId: string) {
    setExpandedMessages((current) => {
      const next = new Set(current);
      if (next.has(messageId)) next.delete(messageId);
      else next.add(messageId);
      return next;
    });
  }

  async function getSignedAssetURL(asset: Asset, kind: "download" | "preview") {
    const path = kind === "preview" ? asset.preview_path : asset.download_path;
    if (!path || asset.purged_at) throw new Error("Attachment unavailable");
    const response = await apiFetch(path, { cache: "no-store" });
    const data = await response.json().catch(() => ({}));
    if (!response.ok) throw new Error(data.error ?? `HTTP ${response.status}`);
    if (data.available === false) {
      const unavailableReason = data.unavailable_reason || "Attachment unavailable";
      setAssetResolutions((current) => ({
        ...current,
        [asset.id]: { available: false, unavailable_reason: unavailableReason }
      }));
      throw new Error(unavailableReason);
    }
    const field = kind === "preview" ? "preview_url" : "download_url";
    const signedURL = data[field];
    if (typeof signedURL !== "string" || signedURL === "") throw new Error(`The attachment ${kind} URL was not returned.`);
    setAssetResolutions((current) => ({
      ...current,
      [asset.id]: { ...current[asset.id], available: true, [field]: signedURL }
    }));
    return signedURL;
  }

  async function resolveAsset(asset: Asset, kind: "download" | "preview") {
    const busyKey = `${kind}:${asset.id}`;
    setAssetBusy(busyKey);
    setError(null);
    try {
      const signedURL = await getSignedAssetURL(asset, kind);
      if (kind === "download") window.location.assign(signedURL);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setAssetBusy((current) => current === busyKey ? null : current);
    }
  }

  async function toggleMarkdownPreview(asset: Asset) {
    if (expandedMarkdownPreviews.has(asset.id)) {
      setExpandedMarkdownPreviews((current) => {
        const next = new Set(current);
        next.delete(asset.id);
        return next;
      });
      return;
    }

    const cachedBody = markdownPreviewBodies[asset.id] ?? markdownPreviewCache.get(asset.id);
    if (cachedBody !== undefined) {
      setMarkdownPreviewBodies((current) => current[asset.id] === cachedBody ? current : { ...current, [asset.id]: cachedBody });
      setExpandedMarkdownPreviews((current) => new Set(current).add(asset.id));
      return;
    }

    const busyKey = `preview:${asset.id}`;
    setAssetBusy(busyKey);
    setMarkdownPreviewErrors((current) => {
      const next = { ...current };
      delete next[asset.id];
      return next;
    });
    try {
      // Read through the dashboard's origin: signed storage URLs are not
      // readable cross-origin from every dashboard domain.
      const response = await apiFetch(`/assets/${encodeURIComponent(asset.id)}/preview-text`, { cache: "no-store" });
      if (response.status === 410) {
        const data = await response.json().catch(() => ({}));
        const unavailableReason = data.error || "Attachment unavailable";
        setAssetResolutions((current) => ({ ...current, [asset.id]: { available: false, unavailable_reason: unavailableReason } }));
        throw new Error(unavailableReason);
      }
      if (!response.ok) {
        const data = await response.json().catch(() => ({}));
        throw new Error(data.error ?? `Preview failed with HTTP ${response.status}`);
      }
      const body = await response.text();
      markdownPreviewCache.set(asset.id, body);
      setMarkdownPreviewBodies((current) => ({ ...current, [asset.id]: body }));
      setExpandedMarkdownPreviews((current) => new Set(current).add(asset.id));
    } catch (err) {
      setMarkdownPreviewErrors((current) => ({
        ...current,
        [asset.id]: err instanceof Error ? err.message : String(err)
      }));
    } finally {
      setAssetBusy((current) => current === busyKey ? null : current);
    }
  }

  // A thread with a single message is read, not scanned: open its Markdown
  // attachment right away (once per thread, so closing it sticks).
  const autoOpenedThread = useRef<string | null>(null);
  const openSingleMessagePreview = useEffectEvent((current: Thread) => {
    if (current.messages.length !== 1 || autoOpenedThread.current === current.id) return;
    autoOpenedThread.current = current.id;
    const asset = current.messages[0].assets.find((candidate) => (
      candidate.preview_path && !candidate.purged_at && !candidate.unavailable && isMarkdownAsset(candidate)
    ));
    if (asset && !expandedMarkdownPreviews.has(asset.id)) void toggleMarkdownPreview(asset);
  });
  useEffect(() => {
    if (thread && !offline) openSingleMessagePreview(thread);
  }, [offline, thread]);

  async function downloadAllAttachments(message: Message) {
    const assets = message.assets.filter((asset) => asset.download_path && !asset.purged_at && assetResolutions[asset.id]?.available !== false);
    if (assets.length === 0) return;
    setDownloadAllBusy(message.id);
    setError(null);
    try {
      const results = await Promise.allSettled(assets.map(async (asset) => ({ asset, url: await getSignedAssetURL(asset, "download") })));
      let failed = 0;
      for (const result of results) {
        if (result.status === "rejected") {
          failed += 1;
          continue;
        }
        const link = document.createElement("a");
        link.href = result.value.url;
        link.download = result.value.asset.file_name;
        link.style.display = "none";
        document.body.appendChild(link);
        link.click();
        link.remove();
      }
      if (failed > 0) setError(`${failed} attachment${failed === 1 ? "" : "s"} could not be downloaded.`);
    } finally {
      setDownloadAllBusy((current) => current === message.id ? null : current);
    }
  }

  const messageCount = thread?.messages.length ?? 0;

  return (
    <>
      <PanelMain className="gap-6 pb-10 sm:gap-8 sm:pb-14">
        <header className="panel-enter flex min-w-0 flex-col gap-4 border-b pb-6 lg:flex-row lg:items-end lg:justify-between lg:gap-10">
          <div className="flex min-w-0 flex-col gap-2.5">
            <h1 className="max-w-5xl font-heading text-[1.75rem] leading-[1.1] font-normal tracking-[-0.03em] text-balance break-words sm:text-[2.1rem]">
              {thread?.title ?? (loading ? "\u00a0" : "Thread")}
            </h1>
            <p className="text-[13px] text-muted-foreground">
              {thread
                ? `${messageCount} ${messageCount === 1 ? "message" : "messages"}${assetCount ? ` · ${assetCount} ${assetCount === 1 ? "attachment" : "attachments"}` : ""} · Updated ${formatDate(thread.updated_at)}${thread.reader?.archived ? " · Archived" : ""}${thread.reader?.muted ? " · Muted" : ""}`
                : "\u00a0"}
            </p>
            <div className="-mt-1.5 flex min-w-0 flex-wrap items-center gap-x-4 gap-y-1 text-[13px] text-muted-foreground">
              {thread ? (
                <span className="flex min-w-0 items-center gap-1.5">
                  {attributionLabel(thread.created_by_user_display_name, thread.created_by_actor_name, thread.created_by)}
                  {isFromCli(thread.created_by_actor_name ?? thread.created_by, thread.posted_via) ? <ThreadSourceIcon source="cli" /> : null}
                </span>
              ) : null}
              <span className="flex min-w-0 items-center gap-0.5">
                <MonoValue className="text-[11px] text-faint">{thread?.id ?? threadId}</MonoValue>
                <CopyButton value={thread?.id ?? threadId} label="Copy thread ID" size="icon-xs" />
              </span>
            </div>
          </div>
          <div className="flex min-w-0 shrink-0 flex-wrap items-center gap-1.5">
            {thread?.messages.length ? (
              <Button
                type="button"
                size="icon-sm"
                variant="ghost"
                className="-ml-3 sm:ml-0"
                onClick={toggleAllMessages}
                aria-label={allExpanded ? "Collapse all messages" : "Expand all messages"}
                title={allExpanded ? "Collapse all messages" : "Expand all messages"}
              >
                {allExpanded ? <ChevronsDownUpIcon aria-hidden="true" /> : <ChevronsUpDownIcon aria-hidden="true" />}
              </Button>
            ) : null}
            <ThreadMarkdownPreviewButton
              active={markdownPreview.allPlainAsMarkdown}
              count={plainTextCount}
              onToggle={markdownPreview.toggleAll}
            />
            {thread ? <ThreadVisibilityControl threadId={thread.id} /> : null}
            {thread ? (
              <ThreadMenu
                thread={thread}
                owned={thread.visibility_summary.owned_by_me}
                archived={thread.reader?.archived ?? false}
                offline={offline}
                muted={thread.reader?.muted ?? false}
                busy={changingState}
                onToggleArchived={toggleArchived}
                onToggleMuted={toggleMuted}
                onRenamed={showNewTitle}
              />
            ) : null}
          </div>
        </header>

        {savedAt !== undefined ? <SavedCopyNotice savedAt={savedAt} /> : null}
        {needsConnection ? <NeedsConnection>This thread isn&apos;t saved on this device yet. Open it once with a connection.</NeedsConnection> : null}

        {error ? (
          <Alert variant="destructive">
            <ShieldAlertIcon />
            <AlertTitle>Could not load thread</AlertTitle>
            <AlertDescription>{error}</AlertDescription>
          </Alert>
        ) : null}
        {stateError ? (
          <Alert variant="destructive" role="status">
            <ShieldAlertIcon />
            <AlertTitle>{stateError.title}</AlertTitle>
            <AlertDescription>{stateError.text}</AlertDescription>
          </Alert>
        ) : null}
        {markdownPreview.error ? (
          <Alert variant="destructive" role="status">
            <ShieldAlertIcon />
            <AlertTitle>Markdown display preference not synced</AlertTitle>
            <AlertDescription>{markdownPreview.error}</AlertDescription>
          </Alert>
        ) : null}

        <section className="flex min-w-0 flex-col" aria-label="Thread messages">
          {loading || !markdownPreview.ready ? <MessageSkeleton /> : null}
          {!loading && markdownPreview.ready && !error && thread?.messages.length === 0 ? (
            <Empty className="border py-16">
              <EmptyHeader>
                <EmptyMedia variant="icon"><MessageSquareIcon /></EmptyMedia>
                <EmptyTitle>No messages yet</EmptyTitle>
                <EmptyDescription>Add the first post to begin the thread.</EmptyDescription>
              </EmptyHeader>
            </Empty>
          ) : null}
          {!loading && markdownPreview.ready && !error ? thread?.messages.map((message, index) => {
            const isExpanded = expandedMessages.has(message.id);
            const isPlain = isPlainTextMessage(message.body, message.body_content_type);
            const forceMarkdown = isPlain && markdownPreview.isMessageMarkdown(message.id);
            const canRenderMarkdown = !isPlain || forceMarkdown;
            const showRaw = rawMessageOverrides[message.id] ?? (!canRenderMarkdown || message.body.length > LARGE_MARKDOWN_THRESHOLD);
            const isLatest = index === thread.messages.length - 1;
            const hasBody = message.body.trim() !== "";
            const single = thread.messages.length === 1;
            return (
              <Fragment key={message.id}>
                {/* Not above the first post: there is nothing older to set it apart from. */}
                {index > 0 && message.id === firstNewId ? <NewPostsLine /> : null}
                <Collapsible
                  open={isExpanded}
                  onOpenChange={() => toggleMessage(message.id)}
                  render={<article />}
                  id={message.id}
                  tabIndex={-1}
                  className={cn(
                    "relative min-w-0 scroll-mt-[calc(76px+env(safe-area-inset-top))] outline-none sm:scroll-mt-[calc(88px+env(safe-area-inset-top))]",
                    !single && [
                      "pb-8 pl-6 sm:pb-12 sm:pl-8",
                      "before:absolute before:top-[18px] before:-bottom-[14px] before:left-[3px] before:w-px before:bg-line-strong last:pb-0 last:before:hidden",
                      "after:absolute after:top-[15px] after:left-0 after:size-[7px] after:rounded-full after:shadow-[0_0_0_5px_var(--background)]",
                      isLatest ? "after:bg-signal" : "after:bg-foreground"
                    ]
                  )}
                >
                  <div className="-mr-2 flex min-w-0 items-center touch:-mr-3">
                    <CollapsibleTrigger
                      render={<button type="button" className="group/trigger -ml-2 flex min-w-0 flex-1 items-center gap-2.5 rounded-xl px-2 py-1.5 text-left outline-none focus-visible:ring-2 focus-visible:ring-ring touch:min-h-11" />}
                    >
                      <span className="flex min-w-0 flex-col">
                        <span className="flex min-w-0 items-center gap-1.5">
                          <strong className="min-w-0 truncate text-[14.5px] font-[560]">
                            {attributionLabel(message.created_by_user_display_name, message.created_by_actor_name, message.author)}
                          </strong>
                          {isFromCli(message.created_by_actor_name ?? message.author, message.posted_via) ? <span className="flex text-muted-foreground"><ThreadSourceIcon source="cli" /></span> : null}
                        </span>
                        <time className="font-mono text-[11px] tracking-[0.02em] text-muted-foreground sm:hidden" dateTime={message.created_at}>
                          {formatCompactDate(message.created_at)}
                        </time>
                      </span>
                      {hasBody ? (
                        <Badge variant="outline" className="hidden shrink-0 sm:inline-flex">
                          {forceMarkdown ? "Markdown · preview" : getMessageKind(message.body_content_type)}
                        </Badge>
                      ) : null}
                      <span className="ml-auto flex shrink-0 items-center gap-2.5 text-faint">
                        <time className="hidden font-mono text-[11px] tracking-[0.02em] text-muted-foreground sm:inline" dateTime={message.created_at} title={formatDate(message.created_at)}>
                          {formatCompactDate(message.created_at)}
                        </time>
                        {!single ? <span className="font-mono text-[11px] tracking-[0.02em]">{String(index + 1).padStart(2, "0")}</span> : null}
                        <ChevronDownIcon className={cn("size-3.5 transition-transform group-hover/trigger:text-foreground", isExpanded && "rotate-180")} />
                      </span>
                    </CollapsibleTrigger>
                    <MessageMenu
                      position={index + 1}
                      messageId={message.id}
                      body={message.body}
                      asMarkdown={hasBody && isPlain ? forceMarkdown : undefined}
                      onAsMarkdownChange={(enabled) => toggleMarkdownForMessage(message.id, enabled)}
                      showRaw={hasBody && canRenderMarkdown ? showRaw : undefined}
                      onShowRawChange={(enabled) => setRawMessageOverrides((current) => ({ ...current, [message.id]: enabled }))}
                    />
                  </div>
                  {!isExpanded ? (
                    <CollapsibleTrigger render={<button type="button" className="mt-0.5 block w-full rounded-xl text-left outline-none focus-visible:ring-2 focus-visible:ring-ring touch:min-h-11" />}>
                      <span className="line-clamp-2 min-w-0 text-[14.5px]/relaxed break-words text-muted-foreground transition-colors hover:text-foreground">
                        {hasBody ? getMessagePreview(message.body) : message.assets.map((asset) => asset.file_name).join(", ")}
                      </span>
                    </CollapsibleTrigger>
                  ) : null}
                  <CollapsibleContent>
                    <div className="flex min-w-0 flex-col gap-5 pt-2">
                      {hasBody ? (
                        <MessageContent
                          body={message.body}
                          contentType={message.body_content_type}
                          forceMarkdown={forceMarkdown}
                          sourceMode={showRaw}
                          hideToolbar
                        />
                      ) : null}
                      {message.assets.length > 0 ? (
                        <section className="flex min-w-0 flex-col gap-2" aria-label="Attachments">
                          {message.assets.length > 1 && message.assets.some((asset) => asset.download_path && !asset.purged_at) ? (
                            <div className="flex justify-end">
                              <Button variant="ghost" size="xs" disabled={offline || downloadAllBusy === message.id} onClick={() => void downloadAllAttachments(message)}>
                                <BusyLabel busy={downloadAllBusy === message.id}>
                                  <DownloadIcon data-icon="inline-start" />
                                  Download all
                                </BusyLabel>
                              </Button>
                            </div>
                          ) : null}
                          {message.assets.map((asset) => (
                            <AttachmentItem
                              key={asset.id}
                              asset={asset}
                              offline={offline}
                              resolution={assetResolutions[asset.id]}
                              previewBusy={assetBusy === `preview:${asset.id}`}
                              downloadBusy={assetBusy === `download:${asset.id}`}
                              markdownOpen={expandedMarkdownPreviews.has(asset.id)}
                              markdownBody={markdownPreviewBodies[asset.id]}
                              markdownError={markdownPreviewErrors[asset.id]}
                              onToggleMarkdown={() => void toggleMarkdownPreview(asset)}
                              onPreview={() => void resolveAsset(asset, "preview")}
                              onDownload={() => void resolveAsset(asset, "download")}
                            />
                          ))}
                        </section>
                      ) : null}
                    </div>
                  </CollapsibleContent>
                </Collapsible>
              </Fragment>
            );
          }) : null}
        </section>
      </PanelMain>
      {thread && !sessionLoading ? (
        <AddPost key={threadId} threadId={threadId} onPosted={(messageId) => setScrollTarget({ messageId, focus: false })} />
      ) : null}
    </>
  );
}

/** Sets the posts that are new to this person apart from the ones above. */
function NewPostsLine() {
  return (
    <h2 className="relative mb-6 flex items-center gap-3 bg-background text-[13px] leading-5 text-signal sm:mb-8" data-new-posts>
      New since you last looked
      <span className="h-px flex-1 bg-signal/40" aria-hidden="true" />
    </h2>
  );
}

/**
 * One attachment: a slim file row with its actions, and below it, full width,
 * an image or an opened Markdown preview.
 */
function AttachmentItem({
  asset,
  offline,
  resolution,
  previewBusy,
  downloadBusy,
  markdownOpen,
  markdownBody,
  markdownError,
  onToggleMarkdown,
  onPreview,
  onDownload
}: {
  asset: Asset;
  /** Only the text of posts is saved, so a file can't be opened without a connection. */
  offline: boolean;
  resolution?: AssetResolution;
  previewBusy: boolean;
  downloadBusy: boolean;
  markdownOpen: boolean;
  markdownBody?: string;
  markdownError?: string;
  onToggleMarkdown: () => void;
  onPreview: () => void;
  onDownload: () => void;
}) {
  const unavailable = Boolean(asset.unavailable || resolution?.available === false);
  const unavailableReason = resolution?.unavailable_reason || asset.unavailable_reason || "Attachment unavailable";
  const image = isPreviewableImage(asset);
  const markdown = Boolean(asset.preview_path && isMarkdownAsset(asset));
  const showMarkdown = markdownOpen && markdownBody !== undefined;
  const needsConnection = offline && !asset.purged_at && !unavailable;

  return (
    <div className="flex min-w-0 flex-col gap-3">
      {!asset.purged_at && !unavailable && image && resolution?.preview_url ? (
        // eslint-disable-next-line @next/next/no-img-element
        <img className="max-h-[40rem] w-full rounded-[14px] border bg-secondary object-contain" src={resolution.preview_url} alt={asset.file_name} loading="lazy" />
      ) : null}
      {image && !resolution?.preview_url && !resolution?.preview_failed && !unavailable && !asset.purged_at && !offline ? (
        <Skeleton className="h-64 w-full rounded-[14px]" />
      ) : null}
      <div className={cn("flex min-w-0 items-center gap-3 rounded-xl border bg-card py-2 pr-2 pl-2.5", (asset.purged_at || unavailable) && "opacity-70")}>
        <span className="flex size-8 shrink-0 items-center justify-center rounded-[9px] bg-secondary text-foreground">{needsConnection ? <CloudOffIcon className="size-4" /> : <FileTextIcon className="size-4" />}</span>
        <div className="flex min-w-0 flex-1 flex-col">
          <span className="truncate text-[13.5px] font-medium" title={asset.file_name}>{asset.file_name}</span>
          <span className="truncate font-mono text-[10.5px] tracking-[0.02em] text-muted-foreground">
            {asset.purged_at ? "Deleted by deployment owner" : unavailable ? unavailableReason : `${needsConnection ? "Needs a connection · " : ""}${asset.mime_type ?? "Unknown type"} · ${formatBytes(asset.size_bytes)}`}
          </span>
        </div>
        {!asset.purged_at && !unavailable && !needsConnection ? (
          <div className="flex shrink-0 items-center gap-0.5">
            {markdown ? (
              <Button size="sm" variant={markdownOpen ? "secondary" : "ghost"} disabled={previewBusy} onClick={onToggleMarkdown} aria-pressed={markdownOpen}>
                <BusyLabel busy={previewBusy}>
                  <EyeIcon data-icon="inline-start" />
                  <span className="sr-only sm:not-sr-only">{markdownOpen ? "Hide" : markdownError ? "Retry" : "Preview"}</span>
                </BusyLabel>
              </Button>
            ) : asset.preview_path && !resolution?.preview_url && (!image || resolution?.preview_failed) ? (
              <Button size="sm" variant="ghost" disabled={previewBusy} onClick={onPreview}>
                <BusyLabel busy={previewBusy}>
                  <EyeIcon data-icon="inline-start" />
                  <span className="sr-only sm:not-sr-only">{resolution?.preview_failed ? "Retry" : "Preview"}</span>
                </BusyLabel>
              </Button>
            ) : null}
            {asset.download_path ? (
              <Button size="icon-sm" variant="ghost" disabled={downloadBusy} onClick={onDownload} aria-label={`Download ${asset.file_name}`} title="Download">
                {downloadBusy ? <Spinner /> : <DownloadIcon />}
              </Button>
            ) : null}
          </div>
        ) : null}
      </div>
      {markdownError ? (
        <Alert variant="destructive"><AlertTitle>Could not preview this attachment</AlertTitle><AlertDescription>{markdownError}</AlertDescription></Alert>
      ) : null}
      {showMarkdown ? (
        <div className="min-w-0 pt-2">
          <MessageContent body={markdownBody} contentType="text/markdown" />
        </div>
      ) : null}
    </div>
  );
}

function MessageSkeleton() {
  return (
    <div className="flex flex-col gap-12" aria-label="Loading thread" aria-busy="true">
      {Array.from({ length: 3 }).map((_, index) => (
        <div className="flex flex-col gap-3 pl-7 sm:pl-9" key={index}>
          <div className="flex items-center justify-between gap-6">
            <Skeleton className="h-4 w-44" />
            <Skeleton className="h-3 w-24" />
          </div>
          <Skeleton className="h-3 w-full" />
          <Skeleton className="h-3 w-2/3" />
        </div>
      ))}
    </div>
  );
}
