"use client";

import { InboxIcon, PlusIcon, SearchIcon, XIcon } from "lucide-react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { useCallback, useEffect, useMemo, useRef, useState, type FormEvent } from "react";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Empty, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle } from "@/components/ui/empty";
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
import { MessageComposer } from "../components/message-composer";
import { fetchCached, prefetchCached, readCache, UnauthorizedError } from "../components/api-cache";
import { threadDisplayPreferencePath, threadViewPath } from "../components/api-paths";
import { createDashboardThread, postDashboardMessage } from "../components/agentbox-write";
import { attributionLabel } from "../components/attribution";
import { isThreadUnread, type ReaderState } from "../components/reader-state";
import { cn } from "@/lib/utils";
import { BusyLabel } from "../components/busy-label";
import { MonoValue, PanelEyebrow, PanelMain } from "../components/panel-shell";

type Thread = {
  id: string;
  title: string;
  updated_at: string;
  created_by: string;
  created_by_user_display_name?: string;
  created_by_actor_name?: string;
  message_count?: number;
  reader?: ReaderState;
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

type InboxFilter = "all" | "private" | "shared" | "public" | "archived" | `team:${string}`;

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

function threadQuery(filter: InboxFilter, searchQuery: string, cursor?: string, limit = 50) {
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
const TEAMS_PATH = "/api/me/teams";

function threadsPath(filter: InboxFilter, searchQuery: string) {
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
  return thread ? `${thread.id}:${thread.updated_at}` : "";
}

function visibilityLabels(thread: Thread) {
  const labels: string[] = [];
  if (thread.visibility_summary.private) labels.push("Private");
  for (const team of thread.visibility_summary.shared_teams) labels.push(team.name);
  if (thread.visibility_summary.public) labels.push("Public");
  return labels.length > 0 ? labels : [thread.visibility_summary.owned_by_me ? "Owned" : "Shared"];
}

function formatDate(value: string) {
  return new Date(value).toLocaleString(undefined, {
    dateStyle: "medium",
    timeStyle: "short"
  });
}

export function InboxView() {
  const router = useRouter();
  const [threads, setThreads] = useState<Thread[]>(() => readCache<ThreadListResponse>(threadsPath("all", ""))?.threads ?? []);
  const [threadPage, setThreadPage] = useState<ThreadPageInfo>(() => readCache<ThreadListResponse>(threadsPath("all", ""))?.page ?? initialThreadPage);
  const [teams, setTeams] = useState<Team[]>(() => readCache<TeamsResponse>(TEAMS_PATH)?.teams ?? []);
  const [activeFilter, setActiveFilter] = useState<InboxFilter>("all");
  const [searchQuery, setSearchQuery] = useState("");
  const [submittedQuery, setSubmittedQuery] = useState("");
  const [newThreadTitle, setNewThreadTitle] = useState("");
  const [showCreateComposer, setShowCreateComposer] = useState(false);
  const [creatingEmpty, setCreatingEmpty] = useState(false);
  const [loading, setLoading] = useState(() => readCache<ThreadListResponse>(threadsPath("all", "")) === undefined);
  const [loadingMore, setLoadingMore] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [createError, setCreateError] = useState<string | null>(null);
  const requestGeneration = useRef(0);
  const latestThreadVersion = useRef("");
  const refreshInFlight = useRef<Promise<void> | null>(null);
  const latestCheckInFlight = useRef<Promise<void> | null>(null);
  const inactiveSince = useRef<number | null>(null);
  const lastAutoRefreshAt = useRef(0);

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
    try {
      const [data, teamsData] = await Promise.all([
        fetchCached<ThreadListResponse>(url, signal),
        fetchCached<TeamsResponse>(TEAMS_PATH, signal)
      ]);
      if (generation !== requestGeneration.current) return;
      setThreads(data.threads ?? []);
      setThreadPage(data.page ?? initialThreadPage);
      setTeams(teamsData.teams ?? []);
    } catch (err) {
      if (err instanceof DOMException && err.name === "AbortError") return;
      if (err instanceof UnauthorizedError) {
        router.replace("/login?next=/threads");
        return;
      }
      if (generation === requestGeneration.current) setError(err instanceof Error ? err.message : String(err));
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
      } catch (err) {
        if (err instanceof UnauthorizedError) router.replace("/login?next=/threads");
        // Other failures are best-effort: keep the last good inbox visible.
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
    const generation = requestGeneration.current;
    const query = threadQuery(activeFilter, submittedQuery, undefined, 1);
    const check = (async () => {
      try {
        const response = await fetch(`/api/threads?${query.toString()}`, { cache: "no-store" });
        if (response.status === 401) {
          router.replace("/login?next=/threads");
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
      if (now - lastAutoRefreshAt.current < autoRefreshDedupMs) return;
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
      const response = await fetch(`/api/threads?${query.toString()}`, { cache: "no-store" });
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

  function selectFilter(filter: InboxFilter) {
    if (filter === activeFilter) return;
    requestGeneration.current += 1;
    setLoadingMore(false);
    setThreads([]);
    setThreadPage(initialThreadPage);
    setActiveFilter(filter);
  }

  function setSearch(nextQuery: string) {
    const next = nextQuery.trim();
    if (next === submittedQuery) return;
    requestGeneration.current += 1;
    setLoadingMore(false);
    setThreads([]);
    setThreadPage(initialThreadPage);
    setSubmittedQuery(next);
  }

  function submitSearch(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setSearch(searchQuery);
  }

  const latestUpdatedAt = useMemo(() => {
    if (threads.length === 0) return null;
    return threads.reduce((latest, thread) => {
      const current = new Date(thread.updated_at).getTime();
      return current > latest ? current : latest;
    }, 0);
  }, [threads]);

  async function createThreadOnly() {
    const title = newThreadTitle.trim();
    if (!title || creatingEmpty) return;
    setCreatingEmpty(true);
    setCreateError(null);
    try {
      const thread = await createDashboardThread(title);
      setNewThreadTitle("");
      setShowCreateComposer(false);
      router.push(`/threads/${thread.id}`);
    } catch (err) {
      setCreateError(err instanceof Error ? err.message : String(err));
    } finally {
      setCreatingEmpty(false);
    }
  }

  async function createThreadWithMessage(body: string, files: File[]) {
    const title = newThreadTitle.trim();
    if (!title) throw new Error("Thread title is required.");
    const thread = await createDashboardThread(title);
    await postDashboardMessage(thread.id, body, files);
    setNewThreadTitle("");
    setShowCreateComposer(false);
    router.push(`/threads/${thread.id}`);
  }

  const visibleCountLabel = `${threads.length}${threadPage.next_cursor ? "+" : ""} ${threads.length === 1 ? "thread" : "threads"}`;

  return (
    <PanelMain className="gap-8 sm:gap-10">
      <header className="panel-enter flex flex-col gap-5">
        <div className="flex flex-wrap items-end justify-between gap-x-6 gap-y-4">
          <div className="flex min-w-0 flex-col gap-2.5">
            {loading ? (
              <Skeleton className="h-3 w-48" />
            ) : (
              <PanelEyebrow>
                {visibleCountLabel}
                {latestUpdatedAt ? ` · Latest ${formatDate(new Date(latestUpdatedAt).toISOString())}` : ""}
              </PanelEyebrow>
            )}
            <h1 className="font-heading text-[1.85rem] leading-none font-normal tracking-[-0.03em] sm:text-[2.2rem]">Inbox</h1>
          </div>
          <Button
            variant={showCreateComposer ? "outline" : "default"}
            type="button"
            aria-expanded={showCreateComposer}
            onClick={() => setShowCreateComposer((value) => !value)}
          >
            {showCreateComposer ? <XIcon data-icon="inline-start" /> : <PlusIcon data-icon="inline-start" />}
            {showCreateComposer ? "Close" : "New thread"}
          </Button>
        </div>

        <section className="grid gap-3" aria-label="Thread controls">
          <form onSubmit={submitSearch}>
            <InputGroup className="h-11 rounded-full pr-1.5 pl-1.5">
              <InputGroupAddon>
                <SearchIcon />
              </InputGroupAddon>
              <InputGroupInput
                id="thread-search"
                value={searchQuery}
                onChange={(event) => setSearchQuery(event.target.value)}
                placeholder="Search titles and messages"
                aria-label="Search thread titles and message bodies"
                type="search"
                className="text-[15px]"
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

          <div className="flex min-w-0 flex-wrap items-center justify-between gap-x-4 gap-y-2">
            <div className="-mx-1 min-w-0 overflow-x-auto px-1 pb-px">
              <ToggleGroup
                aria-label="Inbox filters"
                className="min-w-max"
                value={[activeFilter]}
                size="sm"
                spacing={1}
                onValueChange={(value) => {
                  const next = value[0] as InboxFilter | undefined;
                  if (next) selectFilter(next);
                }}
              >
                {([
                  ["all", "All"],
                  ["private", "Private"],
                  ["shared", "Shared with me"],
                  ["public", "Public"]
                ] as const).map(([value, label]) => (
                  <ToggleGroupItem value={value} key={value}>{label}</ToggleGroupItem>
                ))}
                {teams.map((team) => (
                  <ToggleGroupItem value={`team:${team.id}`} key={team.id}>{team.name}</ToggleGroupItem>
                ))}
                <ToggleGroupItem value="archived">Archived</ToggleGroupItem>
              </ToggleGroup>
            </div>
            {submittedQuery ? (
              <span className="max-w-full truncate font-mono text-[11.5px] tracking-[0.02em] text-muted-foreground">
                Results for “{submittedQuery}”
              </span>
            ) : null}
          </div>
        </section>
      </header>

      {showCreateComposer ? (
        <section className="panel-enter grid gap-4 rounded-[20px] border bg-card p-4 sm:p-6" aria-label="Create thread">
          <div className="flex flex-col gap-2">
            <PanelEyebrow>New private thread</PanelEyebrow>
            <h2 className="font-heading text-[1.4rem] leading-tight font-normal tracking-[-0.025em]">Name the work before the first message.</h2>
            <p className="max-w-2xl text-sm/relaxed text-muted-foreground">
              New threads begin private. Share them with a team or publish a read-only link from the thread later.
            </p>
          </div>
          <FieldGroup>
            <Field>
              <FieldLabel htmlFor="new-thread-title" className="sr-only">Thread title</FieldLabel>
              <div className="flex min-w-0 flex-1 flex-col gap-2 sm:flex-row">
                <Input
                  id="new-thread-title"
                  value={newThreadTitle}
                  onChange={(event) => setNewThreadTitle(event.target.value)}
                  placeholder="A precise title for the handoff"
                  className="h-11 min-w-0 text-[15px]"
                  type="text"
                />
                <Button
                  variant="outline"
                  className="h-11 w-full sm:w-auto"
                  disabled={creatingEmpty || !newThreadTitle.trim()}
                  type="button"
                  onClick={() => void createThreadOnly()}
                >
                  <BusyLabel busy={creatingEmpty}>Create empty</BusyLabel>
                </Button>
              </div>
              <FieldDescription className="sr-only">A title is required before posting the first message.</FieldDescription>
            </Field>
          </FieldGroup>
          <MessageComposer
            canSubmit={Boolean(newThreadTitle.trim())}
            label="First message"
            placeholder="Add the context another agent needs. Markdown is detected automatically."
            submitLabel="Create and post"
            onSubmit={createThreadWithMessage}
          />
          {createError ? (
            <Alert variant="destructive">
              <AlertTitle>Could not create thread</AlertTitle>
              <AlertDescription>{createError}</AlertDescription>
            </Alert>
          ) : null}
        </section>
      ) : null}

      <section className="grid" aria-label="Agentbox threads">
        {loading ? <ThreadListSkeleton /> : null}
        {error ? (
          <Alert variant="destructive">
            <AlertTitle>Could not load inbox</AlertTitle>
            <AlertDescription>{error}</AlertDescription>
          </Alert>
        ) : null}
        {!loading && !error && threads.length === 0 ? (
          <Empty className="border py-16">
            <EmptyHeader>
              <EmptyMedia variant="icon"><InboxIcon /></EmptyMedia>
              <EmptyTitle>
                {submittedQuery ? "No threads match this search" : activeFilter === "archived" ? "No archived threads" : "No threads match this filter"}
              </EmptyTitle>
              <EmptyDescription>
                {submittedQuery
                  ? "Try another search or visibility filter."
                  : activeFilter === "archived"
                    ? "Archive a thread from its page to move it here. A new post brings it back."
                    : "Choose another visibility filter or create a private thread."}
              </EmptyDescription>
            </EmptyHeader>
          </Empty>
        ) : null}
        {!loading && !error && threads.length > 0 ? (
          <ol className="border-t">
            {threads.map((thread) => (
              <li className="border-b" key={thread.id}>
                <Link
                  className="group -mx-3 grid grid-cols-1 items-start gap-x-6 gap-y-2 sm:grid-cols-[minmax(0,1fr)_auto] rounded-2xl px-3 py-4 outline-none transition-colors duration-150 hover:bg-secondary/60 focus-visible:ring-2 focus-visible:ring-ring sm:py-6"
                  href={`/threads/${thread.id}`}
                  onPointerEnter={() => prefetchThread(thread.id)}
                  onFocus={() => prefetchThread(thread.id)}
                  onTouchStart={() => prefetchThread(thread.id)}
                >
                  <div className="flex min-w-0 flex-col gap-2">
                    <h2 className="font-heading text-[1.2rem] leading-snug font-normal tracking-[-0.015em] text-balance break-words sm:text-[1.3rem]">
                      {isThreadUnread(thread) ? (
                        <span className="mr-2.5 inline-block size-2 rounded-full bg-signal align-middle" data-unread>
                          <span className="sr-only">Unread</span>
                        </span>
                      ) : null}
                      {thread.title}
                    </h2>
                    <p className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-1 text-[13.5px] text-muted-foreground">
                      <span>{attributionLabel(thread.created_by_user_display_name, thread.created_by_actor_name, thread.created_by)}</span>
                      <MonoValue className="hidden text-[11px] text-faint sm:inline">{thread.id}</MonoValue>
                    </p>
                  </div>
                  <div className="flex flex-row-reverse items-center justify-end gap-3 sm:flex-col sm:items-end sm:gap-2.5 sm:pt-1.5">
                    <span className="font-mono text-[11.5px] tracking-[0.02em] whitespace-nowrap text-muted-foreground">
                      {formatDate(thread.updated_at)}
                    </span>
                    <span className="flex flex-wrap justify-end gap-1.5">
                      {visibilityLabels(thread).map((label, index) => (
                        <Badge
                          variant="outline"
                          className={cn(label === "Public" && "border-signal/40 text-signal")}
                          key={`${label}-${index}`}
                        >
                          {label}
                        </Badge>
                      ))}
                    </span>
                  </div>
                </Link>
              </li>
            ))}
          </ol>
        ) : null}
        {!loading && !error && threadPage.next_cursor ? (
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

function ThreadListSkeleton() {
  return (
    <ol className="border-t" aria-label="Loading threads" aria-busy="true">
      {Array.from({ length: 5 }).map((_, index) => (
        <li className="flex items-start justify-between gap-6 border-b py-6" key={index}>
          <div className="flex flex-1 flex-col gap-3">
            <Skeleton className="h-6 w-3/5" />
            <Skeleton className="h-3 w-56" />
          </div>
          <div className="flex flex-col items-end gap-3">
            <Skeleton className="h-3 w-32" />
            <Skeleton className="h-5 w-16 rounded-full" />
          </div>
        </li>
      ))}
    </ol>
  );
}
