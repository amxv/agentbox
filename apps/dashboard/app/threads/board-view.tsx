"use client";

import { ArchiveIcon, CheckCheckIcon, ClipboardListIcon, GlobeIcon, LockIcon, PlusIcon, SearchIcon, Share2Icon, Trash2Icon, XIcon } from "lucide-react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { useCallback, useEffect, useRef, useState, type FormEvent } from "react";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Empty, EmptyContent, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle } from "@/components/ui/empty";
import { Field, FieldDescription, FieldGroup, FieldLabel } from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import {
  InputGroup,
  InputGroupAddon,
  InputGroupButton,
  InputGroupInput
} from "@/components/ui/input-group";
import { Skeleton } from "@/components/ui/skeleton";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
import { openComposerOn } from "../components/add-post";
import { MessageComposer } from "../components/message-composer";
import { fetchCached, fetchOrSaved, prefetchCached, readCache, UnauthorizedError } from "../components/api-cache";
import { apiFetch, NoAnswerError } from "../components/api-fetch";
import { loginPathForCurrentPage, threadDisplayPreferencePath, threadViewPath } from "../components/api-paths";
import { attributionLabel } from "../components/attribution";
import { usePanelSession } from "../components/panel-session";
import { isThreadUnread, markAllThreadsRead, unreadPosts, type ReaderState } from "../components/reader-state";
import { NeedsConnection, SavedCopyNotice } from "../components/saved-copy-notice";
import { peekSavedCopy } from "../components/saved-copies";
import { saveNewestThreads } from "../components/save-newest";
import { isShareWaiting, receiveShares } from "../components/shares";
import { forgetDeletedThread, lastDeletedThread, restoreThread, type DeletedThread } from "../components/thread-changes";
import { ThreadSourceIcon, NamedIcon } from "../components/thread-source-icon";
import { useOffline } from "../components/use-offline";
import { usePostDraft } from "../components/use-post-draft";
import { BOARD_PATH, TEAMS_PATH } from "@/lib/offline-store";
import { SHARE_PARAM } from "@/lib/pending-shares";
import { NEW_THREAD_SLOT, SHARED_SLOT } from "@/lib/post-draft";
import { previewLine } from "@/lib/preview-line";
import { shortRelativeTime } from "@/lib/relative-time";
import { isFromCli, threadSource, type PostedVia } from "@/lib/thread-source";
import { TRASH_DAYS } from "@/lib/trash";
import { cn } from "@/lib/utils";
import { BusyLabel } from "../components/busy-label";
import { MonoValue, PanelMain } from "../components/panel-shell";
import { ThreadPicker } from "./thread-picker";
import { TrashList, TrashNoticeBar, type TrashNotice } from "./trash-list";

type Thread = {
  id: string;
  title: string;
  updated_at: string;
  created_by: string;
  created_by_user_display_name?: string;
  created_by_actor_name?: string;
  posted_via?: PostedVia;
  message_count?: number;
  /** Start of the last message, on one line. Empty when that message has only files. */
  last_message_preview?: string;
  reader?: ReaderState;
  /** Only in the trash. */
  deleted_at?: string;
  visibility_summary: {
    owned_by_me: boolean;
    private: boolean;
    shared_with_me: boolean;
    shared_teams: Team[];
    matched_teams: Team[];
    public: boolean;
  };
};

type Team = {
  id: string;
  slug: string;
  name: string;
};

type BoardFilter = "all" | "private" | "shared" | "public" | "archived" | "trash" | `team:${string}`;

type ThreadPageInfo = {
  limit: number;
  has_more: boolean;
  next_cursor?: string;
};

const initialThreadPage: ThreadPageInfo = { limit: 50, has_more: false };
const visiblePollIntervalMs = 30_000;
const searchedPollIntervalMs = 60_000;
const fullRefreshAfterInactiveMs = 15_000;
const autoRefreshDedupMs = 1_000;

function threadQuery(filter: BoardFilter, searchQuery: string, cursor?: string, limit = 50) {
  const query = new URLSearchParams({ limit: String(limit) });
  if (filter.startsWith("team:")) {
    query.set("filter", "team");
    query.set("team", filter.slice("team:".length));
  } else if (filter !== "all") {
    query.set("filter", filter);
  }
  if (searchQuery) query.set("query", searchQuery);
  if (cursor) query.set("cursor", cursor);
  return query;
}

type ThreadListResponse = { threads?: Thread[]; page?: ThreadPageInfo };
type TeamsResponse = { teams?: Team[] };

function threadsPath(filter: BoardFilter, searchQuery: string) {
  return `/api/threads?${threadQuery(filter, searchQuery).toString()}`;
}

/** Warms the thread a pointer or keyboard focus is heading to, so opening it shows content at once. */
function prefetchThread(threadId: string) {
  prefetchCached(threadViewPath(threadId));
  prefetchCached(threadDisplayPreferencePath(threadId));
}

function appendUniqueThreads(current: Thread[], incoming: Thread[]) {
  const seen = new Set(current.map((thread) => thread.id));
  return [...current, ...incoming.filter((thread) => !seen.has(thread.id))];
}

function threadVersion(thread?: Thread) {
  return thread ? `${thread.id}:${thread.deleted_at ?? thread.updated_at}` : "";
}

/** Who can open a thread besides its owner, in words. Private and public have icons instead. */
function audienceLabel({ visibility_summary: summary }: Thread) {
  if (summary.shared_teams.length > 0) return summary.shared_teams.map((team) => team.name).join(", ");
  if (summary.private || summary.public) return "";
  return summary.owned_by_me ? "Owned" : "Shared";
}

/** Kept, because making one takes far longer than using it, and every row does. */
const dateFormat = new Intl.DateTimeFormat(undefined, { dateStyle: "medium", timeStyle: "short" });

function formatDate(value: string) {
  return dateFormat.format(new Date(value));
}

/** The current time, renewed every minute and when a phone wakes the page up again. */
function useNow() {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    const update = () => { if (!document.hidden) setNow(Date.now()); };
    const timer = window.setInterval(update, 60_000);
    document.addEventListener("visibilitychange", update);
    return () => {
      window.clearInterval(timer);
      document.removeEventListener("visibilitychange", update);
    };
  }, []);
  return now;
}

export function BoardView() {
  const router = useRouter();
  const { auth, loading: sessionLoading } = usePanelSession();
  const userId = auth?.user_id;
  const [threads, setThreads] = useState<Thread[]>(() => readCache<ThreadListResponse>(BOARD_PATH)?.threads ?? []);
  const [threadPage, setThreadPage] = useState<ThreadPageInfo>(() => readCache<ThreadListResponse>(BOARD_PATH)?.page ?? initialThreadPage);
  const [teams, setTeams] = useState<Team[]>(() => readCache<TeamsResponse>(TEAMS_PATH)?.teams ?? []);
  const [activeFilter, setActiveFilter] = useState<BoardFilter>("all");
  const [searchQuery, setSearchQuery] = useState("");
  const [submittedQuery, setSubmittedQuery] = useState("");
  const [composer, setComposer] = useState<"new" | "shared" | null>(null);
  const [shareWaiting, setShareWaiting] = useState(false);
  const [shareFailed, setShareFailed] = useState(false);
  const [loading, setLoading] = useState(() => readCache<ThreadListResponse>(BOARD_PATH) === undefined);
  const [loadingMore, setLoadingMore] = useState(false);
  const [error, setError] = useState<string | null>(null);
  /** When the list on screen was saved, if there was no connection to load it. */
  const [savedAt, setSavedAt] = useState<number | undefined>();
  const [needsConnection, setNeedsConnection] = useState(false);
  const [markingRead, setMarkingRead] = useState(false);
  const [markReadResult, setMarkReadResult] = useState<{ error?: string } | null>(null);
  const [trashNotice, setTrashNotice] = useState<TrashNotice | null>(() => {
    const thread = lastDeletedThread();
    return thread && { kind: "deleted", thread };
  });
  const [restoreError, setRestoreError] = useState<string | null>(null);
  const headingRef = useRef<HTMLHeadingElement | null>(null);
  const now = useNow();
  const requestGeneration = useRef(0);
  const latestThreadVersion = useRef("");
  const outOfTouch = useRef(false);
  const refreshInFlight = useRef<Promise<void> | null>(null);
  const latestCheckInFlight = useRef<Promise<void> | null>(null);
  const inactiveSince = useRef<number | null>(null);
  const lastAutoRefreshAt = useRef(0);

  useEffect(forgetDeletedThread, []);

  useEffect(() => {
    if (!userId) return;
    let active = true;
    async function pickUpShares(person: string) {
      // Says that a share brought the person here, and whether it could be kept.
      const result = new URLSearchParams(window.location.search).get(SHARE_PARAM);
      const waiting = await receiveShares(person).catch(() => null);
      if (!active) return;
      setShareWaiting(waiting ?? false);
      if (waiting && result === "received") setComposer("shared");
      if (waiting === null || result === "failed") {
        setShareFailed(true);
        forgetShareInAddress();
      }
    }
    void pickUpShares(userId);
    return () => { active = false; };
  }, [userId]);

  const loadThreads = useCallback(async function loadThreads(signal: AbortSignal, generation: number) {
    const url = threadsPath(activeFilter, submittedQuery);
    // Show the last copy of this exact list at once, then refresh it in place.
    const cachedThreads = readCache<ThreadListResponse>(url);
    const cachedTeams = readCache<TeamsResponse>(TEAMS_PATH);
    if (cachedThreads) {
      setThreads(cachedThreads.threads ?? []);
      setThreadPage(cachedThreads.page ?? initialThreadPage);
      if (cachedTeams) setTeams(cachedTeams.teams ?? []);
    }
    setLoading(!cachedThreads);
    setError(null);
    setNeedsConnection(false);
    let answered = false;
    // On a fresh start the copy on the device comes long before the answer.
    async function showLastCopy() {
      const [list, teamList] = await Promise.all([peekSavedCopy(url), peekSavedCopy(TEAMS_PATH)]);
      if (!list || answered || signal.aborted || generation !== requestGeneration.current) return;
      const { threads = [], page = initialThreadPage } = list.data as ThreadListResponse;
      setThreads(threads);
      setThreadPage(page);
      if (teamList) setTeams((teamList.data as TeamsResponse).teams ?? []);
      setLoading(false);
    }
    if (!cachedThreads && url === BOARD_PATH) void showLastCopy();
    try {
      const [list, teamList] = await Promise.all([
        fetchOrSaved<ThreadListResponse>(url, signal),
        fetchOrSaved<TeamsResponse>(TEAMS_PATH, signal).catch((err) => {
          if (err instanceof NoAnswerError) return null;
          throw err;
        })
      ]).finally(() => { answered = true; });
      if (generation !== requestGeneration.current) return;
      setThreads(list.data.threads ?? []);
      setThreadPage(list.data.page ?? initialThreadPage);
      setSavedAt(list.savedAt);
      if (teamList) setTeams(teamList.data.teams ?? []);
      if (url === BOARD_PATH && list.savedAt === undefined) void saveNewestThreads(list.data.threads ?? []);
    } catch (err) {
      if (err instanceof DOMException && err.name === "AbortError") return;
      if (err instanceof UnauthorizedError) {
        router.replace(loginPathForCurrentPage());
        return;
      }
      if (generation !== requestGeneration.current) return;
      setSavedAt(undefined);
      if (err instanceof NoAnswerError) setNeedsConnection(true);
      else setError(err instanceof Error ? err.message : String(err));
    } finally {
      if (!signal.aborted && generation === requestGeneration.current) setLoading(false);
    }
  }, [activeFilter, router, submittedQuery]);

  useEffect(() => {
    const controller = new AbortController();
    const generation = requestGeneration.current + 1;
    requestGeneration.current = generation;
    const timeout = window.setTimeout(() => {
      void loadThreads(controller.signal, generation);
    }, 0);
    return () => {
      window.clearTimeout(timeout);
      controller.abort();
    };
  }, [loadThreads]);

  useEffect(() => {
    latestThreadVersion.current = threadVersion(threads[0]);
  }, [threads]);

  useEffect(() => {
    outOfTouch.current = savedAt !== undefined || needsConnection;
  }, [needsConnection, savedAt]);

  const refreshThreadsSilently = useCallback(() => {
    if (refreshInFlight.current) return refreshInFlight.current;
    const generation = requestGeneration.current;
    const url = threadsPath(activeFilter, submittedQuery);
    const refresh = (async () => {
      try {
        const data = await fetchCached<ThreadListResponse>(url);
        if (generation !== requestGeneration.current) return;
        setThreads(data.threads ?? []);
        setThreadPage(data.page ?? initialThreadPage);
        setSavedAt(undefined);
        setNeedsConnection(false);
        if (url === BOARD_PATH) void saveNewestThreads(data.threads ?? []);
      } catch (err) {
        if (err instanceof UnauthorizedError) router.replace(loginPathForCurrentPage());
        // Other failures are best-effort: keep the last good list visible.
      } finally {
        refreshInFlight.current = null;
      }
    })();
    refreshInFlight.current = refresh;
    return refresh;
  }, [activeFilter, router, submittedQuery]);

  const checkLatestThread = useCallback(() => {
    if (latestCheckInFlight.current || refreshInFlight.current) {
      return latestCheckInFlight.current ?? refreshInFlight.current ?? Promise.resolve();
    }
    // A list that was saved, or never came, has to be loaded whether or not anything changed.
    if (outOfTouch.current) return refreshThreadsSilently();
    const generation = requestGeneration.current;
    const query = threadQuery(activeFilter, submittedQuery, undefined, 1);
    const check = (async () => {
      try {
        const response = await apiFetch(`/api/threads?${query.toString()}`, { cache: "no-store" });
        if (response.status === 401) {
          router.replace(loginPathForCurrentPage());
          return;
        }
        const data = await response.json();
        if (!response.ok || generation !== requestGeneration.current) return;
        if (threadVersion(data.threads?.[0]) !== latestThreadVersion.current) {
          await refreshThreadsSilently();
        }
      } catch {
        // A later poll/focus event will retry without surfacing background network noise.
      } finally {
        latestCheckInFlight.current = null;
      }
    })();
    latestCheckInFlight.current = check;
    return check;
  }, [activeFilter, refreshThreadsSilently, router, submittedQuery]);

  useEffect(() => {
    let pollTimer: number | null = null;

    function stopPolling() {
      if (pollTimer !== null) window.clearInterval(pollTimer);
      pollTimer = null;
    }

    function startPolling() {
      stopPolling();
      if (document.hidden || !document.hasFocus()) return;
      pollTimer = window.setInterval(() => {
        void checkLatestThread();
      }, submittedQuery ? searchedPollIntervalMs : visiblePollIntervalMs);
    }

    function markInactive() {
      if (inactiveSince.current === null) inactiveSince.current = Date.now();
      stopPolling();
    }

    function refreshOnReturn() {
      if (document.hidden || !document.hasFocus()) return;
      const now = Date.now();
      const inactiveFor = inactiveSince.current === null ? 0 : now - inactiveSince.current;
      inactiveSince.current = null;
      startPolling();
      if (now - lastAutoRefreshAt.current < autoRefreshDedupMs && !outOfTouch.current) return;
      lastAutoRefreshAt.current = now;
      if (inactiveFor >= fullRefreshAfterInactiveMs) {
        void refreshThreadsSilently();
      } else {
        void checkLatestThread();
      }
    }

    function handleVisibilityChange() {
      if (document.hidden) markInactive();
      else refreshOnReturn();
    }

    function handlePageShow(event: PageTransitionEvent) {
      if (event.persisted) {
        lastAutoRefreshAt.current = Date.now();
        void refreshThreadsSilently();
      }
    }

    document.addEventListener("visibilitychange", handleVisibilityChange);
    window.addEventListener("blur", markInactive);
    window.addEventListener("focus", refreshOnReturn);
    window.addEventListener("online", refreshOnReturn);
    window.addEventListener("pageshow", handlePageShow);
    startPolling();

    return () => {
      stopPolling();
      document.removeEventListener("visibilitychange", handleVisibilityChange);
      window.removeEventListener("blur", markInactive);
      window.removeEventListener("focus", refreshOnReturn);
      window.removeEventListener("online", refreshOnReturn);
      window.removeEventListener("pageshow", handlePageShow);
    };
  }, [checkLatestThread, refreshThreadsSilently, submittedQuery]);

  async function loadMoreThreads() {
    const cursor = threadPage.next_cursor;
    if (!cursor || loadingMore) return;
    const generation = requestGeneration.current;
    setLoadingMore(true);
    setError(null);
    try {
      const query = threadQuery(activeFilter, submittedQuery, cursor);
      const response = await apiFetch(`/api/threads?${query.toString()}`, { cache: "no-store" });
      const data = await response.json();
      if (!response.ok) throw new Error(data.error ?? `HTTP ${response.status}`);
      if (generation !== requestGeneration.current) return;
      setThreads((current) => appendUniqueThreads(current, data.threads ?? []));
      setThreadPage(data.page ?? initialThreadPage);
    } catch (err) {
      if (generation === requestGeneration.current) setError(err instanceof Error ? err.message : String(err));
    } finally {
      if (generation === requestGeneration.current) setLoadingMore(false);
    }
  }

  function selectFilter(filter: BoardFilter) {
    if (filter === activeFilter) return;
    requestGeneration.current += 1;
    setLoadingMore(false);
    setThreads([]);
    setThreadPage(initialThreadPage);
    setSavedAt(undefined);
    setTrashNotice(null);
    setRestoreError(null);
    if (filter === "trash") {
      // Deleted threads can't be searched.
      setSearchQuery("");
      setSubmittedQuery("");
    }
    setActiveFilter(filter);
  }

  function setSearch(nextQuery: string) {
    const next = nextQuery.trim();
    if (next === submittedQuery) return;
    requestGeneration.current += 1;
    setLoadingMore(false);
    setThreads([]);
    setThreadPage(initialThreadPage);
    setSavedAt(undefined);
    setSubmittedQuery(next);
  }

  function submitSearch(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setSearch(searchQuery);
  }

  function closeComposer() {
    setComposer(null);
    setShareWaiting(userId !== undefined && isShareWaiting(userId));
    forgetShareInAddress();
  }

  async function restore(thread: DeletedThread) {
    setRestoreError(null);
    try {
      await restoreThread(thread.id);
      // A refresh that is already under way may have been answered before the change.
      await refreshInFlight.current;
      await refreshThreadsSilently();
      setTrashNotice({ kind: "restored", thread });
    } catch (err) {
      if (err instanceof UnauthorizedError) router.replace(loginPathForCurrentPage());
      else setRestoreError(err instanceof Error ? err.message : String(err));
    }
  }

  async function markAllRead() {
    if (markingRead) return;
    setMarkingRead(true);
    setMarkReadResult(null);
    try {
      await markAllThreadsRead(threads);
      setMarkReadResult({});
      // The button is about to go, and the focus with it.
      headingRef.current?.focus({ preventScroll: true });
    } catch (err) {
      if (err instanceof UnauthorizedError) router.replace(loginPathForCurrentPage());
      else setMarkReadResult({ error: err instanceof Error ? err.message : String(err) });
    } finally {
      setMarkingRead(false);
    }
  }

  // It covers every thread, so it is offered only where every thread is listed.
  const canMarkAllRead = savedAt === undefined && activeFilter === "all" && !submittedQuery && !loading && threads.some(isThreadUnread);
  const visibleCountLabel = `${threads.length}${threadPage.next_cursor ? "+" : ""} ${threads.length === 1 ? "thread" : "threads"}`;

  return (
    <PanelMain className="gap-3 pt-2 sm:gap-6 sm:pt-7 lg:pt-8">
      <header className="panel-enter flex flex-col gap-2.5 sm:gap-4">
        <div className="flex items-center justify-between gap-x-3 sm:items-end sm:gap-x-6">
          <div className="flex min-w-0 flex-col gap-2">
            <h1 ref={headingRef} tabIndex={-1} className="font-heading text-[1.6rem] leading-none font-normal tracking-[-0.03em] outline-none sm:text-[2.2rem]">Board</h1>
            {loading ? (
              <Skeleton className="hidden h-5 w-24 sm:block" />
            ) : needsConnection ? null : (
              <p className="hidden text-[13.5px] leading-5 text-muted-foreground sm:block">{visibleCountLabel}</p>
            )}
          </div>
          <div className="flex items-center gap-1 sm:gap-2">
            {canMarkAllRead ? (
              <Button variant="ghost" size="icon" type="button" aria-label="Mark all as read" title="Mark all as read" disabled={markingRead} onClick={() => void markAllRead()}>
                <BusyLabel busy={markingRead}><CheckCheckIcon className="size-[18px]" /></BusyLabel>
              </Button>
            ) : null}
            <Button
              variant={composer ? "outline" : "default"}
              type="button"
              aria-expanded={composer !== null}
              onClick={() => { if (composer) closeComposer(); else setComposer("new"); }}
            >
              {composer ? <XIcon data-icon="inline-start" /> : <PlusIcon data-icon="inline-start" />}
              {composer ? "Close" : <span>New<span className="sr-only sm:not-sr-only"> thread</span></span>}
            </Button>
          </div>
        </div>
        <p role="status" className="sr-only">{markReadResult && !markReadResult.error ? "All threads are marked as read." : ""}</p>

        <section className="grid gap-1 sm:gap-3" aria-label="Thread controls">
          <form onSubmit={submitSearch}>
            <InputGroup className="h-11 rounded-full pr-1.5 pl-1.5">
              <InputGroupAddon>
                <SearchIcon />
              </InputGroupAddon>
              <InputGroupInput
                id="thread-search"
                value={searchQuery}
                onChange={(event) => setSearchQuery(event.target.value)}
                placeholder={activeFilter === "trash" ? "The trash can't be searched" : "Search titles and messages"}
                disabled={activeFilter === "trash"}
                aria-label="Search thread titles and message bodies"
                type="search"
                className="text-[15px] [&::-webkit-search-cancel-button]:hidden"
              />
              {searchQuery || submittedQuery ? (
                <InputGroupAddon align="inline-end">
                  <InputGroupButton
                    size="icon-xs"
                    aria-label="Clear search"
                    onClick={() => {
                      setSearchQuery("");
                      setSearch("");
                    }}
                  >
                    <XIcon />
                  </InputGroupButton>
                </InputGroupAddon>
              ) : null}
            </InputGroup>
          </form>

          <div className="flex min-w-0 flex-wrap items-center justify-between gap-x-4">
            <ToggleGroup
              aria-label="Board filters"
              className="-ml-1 w-[calc(100%+0.25rem)] sm:w-auto sm:max-w-full"
              value={[activeFilter]}
              size="sm"
              spacing={1}
              onValueChange={(value) => {
                const next = value[0] as BoardFilter | undefined;
                if (next) selectFilter(next);
              }}
            >
              {/* Teams can make this longer than a phone is wide. Archived and the trash stay outside, so they are always in reach. */}
              <div className="flex min-w-0 flex-1 gap-0.5 overflow-x-auto sm:gap-1 py-0.5 pr-5 pl-1 [mask-image:linear-gradient(to_right,black_calc(100%-20px),transparent)] [scrollbar-width:none]">
                {([
                  ["all", "All"],
                  ["private", "Private"],
                  ["shared", "Shared with me"],
                  ["public", "Public"]
                ] as const).map(([value, label]) => (
                  <ToggleGroupItem className="px-2.5 sm:px-3" value={value} key={value}>{label}</ToggleGroupItem>
                ))}
                {teams.map((team) => (
                  <ToggleGroupItem className="px-2.5 sm:px-3" value={`team:${team.id}`} key={team.id}>{team.name}</ToggleGroupItem>
                ))}
              </div>
              <ToggleGroupItem value="archived" aria-label="Archived" title="Archived threads">
                <ArchiveIcon data-icon="inline-start" />
                <span className="hidden sm:inline">Archived</span>
              </ToggleGroupItem>
              <ToggleGroupItem value="trash" aria-label="Trash" title="Deleted threads">
                <Trash2Icon data-icon="inline-start" />
                <span className="hidden sm:inline">Trash</span>
              </ToggleGroupItem>
            </ToggleGroup>
            {submittedQuery ? (
              <span className="max-w-full truncate font-mono text-[11.5px] tracking-[0.02em] text-muted-foreground">
                Results for “{submittedQuery}”
              </span>
            ) : null}
          </div>
        </section>
      </header>

      {markReadResult?.error ? (
        <Alert variant="destructive" role="status">
          <AlertTitle>Could not mark all threads as read</AlertTitle>
          <AlertDescription>{markReadResult.error}</AlertDescription>
        </Alert>
      ) : null}

      {savedAt !== undefined ? <SavedCopyNotice savedAt={savedAt} /> : null}

      {restoreError ? (
        <Alert variant="destructive" role="status">
          <AlertTitle>Could not restore the thread</AlertTitle>
          <AlertDescription>{restoreError}</AlertDescription>
        </Alert>
      ) : null}
      {trashNotice ? (
        <TrashNoticeBar
          key={trashNotice.kind}
          notice={trashNotice}
          onUndo={() => restore(trashNotice.thread)}
          onDismiss={() => setTrashNotice(null)}
        />
      ) : null}

      {shareFailed ? (
        <Alert variant="destructive">
          <AlertTitle>That share didn&apos;t arrive</AlertTitle>
          <AlertDescription>
            Nothing was saved or posted. Share it again from the other app, or start a new thread here and add it yourself.
          </AlertDescription>
        </Alert>
      ) : null}

      {shareWaiting && composer !== "shared" ? (
        <div className="flex items-center gap-2.5 rounded-xl border bg-secondary/40 py-1.5 pr-1.5 pl-3.5 text-[13.5px] leading-5" role="status">
          <Share2Icon className="size-4 shrink-0 text-muted-foreground" aria-hidden="true" />
          <span className="min-w-0 flex-1">Something you shared isn&apos;t posted yet.</span>
          <Button variant="outline" size="sm" type="button" onClick={() => setComposer("shared")}>Open</Button>
        </div>
      ) : null}

      {composer && !sessionLoading ? <NewThread key={composer} shared={composer === "shared"} onDiscarded={closeComposer} /> : null}

      <section className="grid grid-cols-1" aria-label="Agentbox threads">
        {loading ? <ThreadListSkeleton /> : null}
        {error ? (
          <Alert variant="destructive">
            <AlertTitle>Could not load the board</AlertTitle>
            <AlertDescription>{error}</AlertDescription>
          </Alert>
        ) : null}
        {needsConnection ? (
          <NeedsConnection>
            {submittedQuery
              ? "Search needs a connection."
              : activeFilter === "all"
                ? "The board isn't saved on this device yet. Open it once with a connection."
                : "This filter needs a connection. “All” is saved on this device."}
          </NeedsConnection>
        ) : null}
        {!loading && !error && !needsConnection && threads.length === 0 ? (
          <Empty className="border py-16">
            <EmptyHeader>
              <EmptyMedia variant="icon"><ClipboardListIcon /></EmptyMedia>
              <EmptyTitle>
                {submittedQuery
                  ? "No threads match this search"
                  : activeFilter === "all"
                    ? "The board is empty"
                    : activeFilter === "archived" ? "No archived threads" : activeFilter === "trash" ? "The trash is empty" : "No threads match this filter"}
              </EmptyTitle>
              <EmptyDescription>
                {submittedQuery
                  ? "Try another search or visibility filter."
                  : activeFilter === "all"
                    ? "Start a thread, or connect an agent and have it post here."
                    : activeFilter === "archived"
                      ? "Archive a thread from its page to move it here. A new post brings it back."
                      : activeFilter === "trash"
                        ? `Threads you delete stay here for ${TRASH_DAYS} days before they are removed for good.`
                        : "Choose another visibility filter or create a private thread."}
              </EmptyDescription>
            </EmptyHeader>
            {!submittedQuery && activeFilter === "all" ? (
              <EmptyContent>
                <Button variant="outline" nativeButton={false} render={<Link href="/onboarding" />}>Connect an agent</Button>
              </EmptyContent>
            ) : null}
          </Empty>
        ) : null}
        {!loading && !error && threads.length > 0 && activeFilter === "trash" ? <TrashList threads={threads} onRestore={restore} /> : null}
        {!loading && !error && threads.length > 0 && activeFilter !== "trash" ? (
          <ol className="border-t">
            {threads.map((thread) => <ThreadRow thread={thread} now={now} key={thread.id} />)}
          </ol>
        ) : null}
        {!loading && !error && savedAt === undefined && threadPage.next_cursor ? (
          <div className="flex justify-center pt-8">
            <Button variant="outline" disabled={loadingMore} type="button" onClick={() => void loadMoreThreads()}>
              <BusyLabel busy={loadingMore}>Load more threads</BusyLabel>
            </Button>
          </div>
        ) : null}
      </section>
    </PanelMain>
  );
}

function ThreadRow({ thread, now }: { thread: Thread; now: number }) {
  const unread = unreadPosts(thread);
  const count = thread.message_count ?? 0;
  const audience = audienceLabel(thread);
  // A source with an icon is not also spelled out. Any other name stays in
  // words, with the CLI icon beside it if it is the name of an API key.
  const actor = thread.created_by_actor_name ?? thread.created_by;
  const source = threadSource(actor);
  const author = source
    ? thread.created_by_user_display_name?.trim()
    : attributionLabel(thread.created_by_user_display_name, thread.created_by_actor_name, thread.created_by);
  const preview = previewLine(thread.last_message_preview ?? "") || (count > 0 ? "Attachment only" : "No messages yet");
  return (
    <li className="border-b">
      <Link
        className="relative -mx-3 flex flex-col rounded-2xl px-3 py-2.5 text-[13px] leading-5 text-muted-foreground outline-none transition-colors duration-150 hover:bg-secondary/60 focus-visible:ring-2 focus-visible:ring-ring sm:gap-y-0.5 sm:py-3.5"
        href={`/threads/${thread.id}`}
        onPointerEnter={() => prefetchThread(thread.id)}
        onFocus={() => prefetchThread(thread.id)}
        onTouchStart={() => prefetchThread(thread.id)}
      >
        <div className="flex items-baseline gap-x-4">
          <h2 className="line-clamp-2 min-w-0 flex-1 font-heading text-[1.075rem] leading-[1.35rem] font-normal tracking-[-0.01em] break-words text-foreground sm:text-[1.2rem] sm:leading-[1.6rem]">
            {unread > 0 ? (
              <span className="absolute top-[1.1rem] left-0 size-[7px] rounded-full bg-signal sm:top-[1.45rem] sm:-left-1" data-unread>
                <span className="sr-only">Unread</span>
              </span>
            ) : null}
            {thread.title}
          </h2>
          <time className="font-mono text-[11.5px] whitespace-nowrap" dateTime={thread.updated_at} title={formatDate(thread.updated_at)}>
            <span aria-hidden="true">{shortRelativeTime(thread.updated_at, now)}</span>
            <span className="sr-only">Updated {formatDate(thread.updated_at)}</span>
          </time>
        </div>
        <p className="truncate text-[13.5px]">{preview}</p>
        <div className="mt-2 flex items-baseline gap-x-4 text-[12.5px] sm:mt-3">
          <p className="flex min-w-0 flex-1 items-center gap-x-1.5">
            {author ? <span className="truncate">{author}</span> : null}
            {source ? <ThreadSourceIcon source={source} /> : isFromCli(actor, thread.posted_via) ? <ThreadSourceIcon source="cli" /> : null}
            {audience ? <><Dot /><span className="max-w-1/2 shrink-0 truncate">{audience}</span></> : null}
            {thread.visibility_summary.private ? <NamedIcon name="Private"><LockIcon /></NamedIcon> : null}
            {thread.visibility_summary.public ? <NamedIcon name="Public" className="text-signal"><GlobeIcon /></NamedIcon> : null}
            <MonoValue className="ml-1.5 hidden shrink-0 text-[11px] text-faint lg:inline">{thread.id}</MonoValue>
          </p>
          <p className="whitespace-nowrap">
            {unread > 0 ? <span className="font-medium text-signal">{unread} new · </span> : null}
            {count} {count === 1 ? "message" : "messages"}
          </p>
        </div>
      </Link>
    </li>
  );
}

function Dot() {
  return <span className="shrink-0" aria-hidden="true">·</span>;
}

/** Without it, going back or reloading doesn't bring the share up again. */
function forgetShareInAddress() {
  if (new URLSearchParams(window.location.search).has(SHARE_PARAM)) window.history.replaceState(null, "", window.location.pathname);
}

/** A new thread with its first post, written here or `shared` from another app. */
function NewThread({ shared, onDiscarded }: { shared: boolean; onDiscarded: () => void }) {
  const router = useRouter();
  const post = usePostDraft(shared ? SHARED_SLOT : NEW_THREAD_SLOT);
  const [picking, setPicking] = useState(false);
  const offline = useOffline();
  const hasTitle = Boolean(post.title.trim());

  async function createWithPost() {
    const posted = await post.post();
    if (posted) router.push(`/threads/${posted.threadId}`);
  }

  async function createEmpty() {
    const threadId = await post.createEmpty();
    if (threadId) router.push(`/threads/${threadId}`);
  }

  function addToThread(threadId: string) {
    setPicking(false);
    if (!post.moveTo(threadId)) return;
    openComposerOn(threadId);
    router.push(`/threads/${threadId}`);
  }

  return (
    <section className="panel-enter grid grid-cols-1 gap-4 rounded-[20px] border bg-card p-4 sm:p-6" aria-label="Create thread">
      <div className="flex flex-col gap-2">
        <h2 className="font-heading text-[1.4rem] leading-tight font-normal tracking-[-0.025em]">
          {shared ? "Shared from another app" : "Name the work before the first message."}
        </h2>
        <p className="max-w-2xl text-sm/relaxed text-muted-foreground">
          {shared
            ? "Nothing is posted until you say so. A new thread needs a title, and begins private."
            : "New threads begin private. Share them with a team or publish a read-only link from the thread later."}
        </p>
      </div>
      {shared ? (
        <div className="flex flex-wrap gap-2">
          <Button variant="outline" type="button" disabled={post.busy !== null || post.threadCreated} onClick={() => setPicking(true)}>
            Add to an existing thread
          </Button>
          <Button
            variant="ghost"
            type="button"
            disabled={post.busy !== null}
            onClick={() => {
              post.discard();
              onDiscarded();
            }}
          >
            Discard
          </Button>
          <ThreadPicker open={picking} onOpenChange={setPicking} onPick={addToThread} />
        </div>
      ) : null}
      <FieldGroup>
        <Field>
          <FieldLabel htmlFor="new-thread-title" className="sr-only">Thread title</FieldLabel>
          <div className="flex min-w-0 flex-1 flex-col gap-2 sm:flex-row">
            <Input
              id="new-thread-title"
              value={post.title}
              onChange={(event) => post.setTitle(event.target.value)}
              placeholder="A precise title for the thread"
              className="h-11 min-w-0 text-[15px]"
              type="text"
              readOnly={post.threadCreated || post.busy !== null}
            />
            {shared && !post.threadCreated ? null : (
              <Button
                variant="outline"
                className="h-11 w-full sm:w-auto"
                disabled={post.busy !== null || !hasTitle || offline}
                type="button"
                onClick={() => void createEmpty()}
              >
                <BusyLabel busy={post.busy === "creating"}>{post.threadCreated ? "Open thread" : "Create empty"}</BusyLabel>
              </Button>
            )}
          </div>
          <FieldDescription className={cn(!post.threadCreated && "sr-only w-px!")}>
            {post.threadCreated
              ? "This thread was created, but its first message was not posted. Trying again posts it there."
              : "A title is required before posting the first message."}
          </FieldDescription>
        </Field>
      </FieldGroup>
      <MessageComposer
        post={post}
        canSubmit={hasTitle}
        label="First message"
        placeholder="Add the context another agent needs. Markdown is detected automatically."
        submitLabel={post.threadCreated ? "Post message" : "Create and post"}
        onSubmit={() => void createWithPost()}
      />
    </section>
  );
}

function ThreadListSkeleton() {
  return (
    <ol className="border-t" aria-label="Loading threads" aria-busy="true">
      {Array.from({ length: 6 }).map((_, index) => (
        <li className="flex items-start justify-between gap-6 border-b py-3 sm:py-4" key={index}>
          <div className="flex min-w-0 flex-1 flex-col gap-2.5">
            <Skeleton className="h-4 w-3/5" />
            <Skeleton className="h-3 w-full max-w-md" />
            <Skeleton className="h-3 w-40" />
          </div>
          <Skeleton className="h-3 w-8" />
        </li>
      ))}
    </ol>
  );
}
