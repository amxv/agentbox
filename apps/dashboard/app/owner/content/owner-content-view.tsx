"use client";

import { FilesIcon, SearchIcon, ShieldAlertIcon, XIcon } from "lucide-react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { FormEvent, useCallback, useEffect, useMemo, useState } from "react";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Empty, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle } from "@/components/ui/empty";
import { Field, FieldGroup, FieldLabel } from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectTrigger,
  SelectValue
} from "@/components/ui/select";
import { Skeleton } from "@/components/ui/skeleton";
import { attributionLabel } from "../../components/attribution";
import { MetricStrip, MonoValue, PanelHeader, PanelMain } from "../../components/panel-shell";

type User = {
  id: string;
  email: string;
  display_name: string;
  disabled_at?: string;
};

type Team = {
  id: string;
  slug: string;
  name: string;
};

type VisibilitySummary = {
  private: boolean;
  public: boolean;
  shared_teams: Team[];
};

type ThreadSummary = {
  id: string;
  title: string;
  owner_user_id: string;
  owner: User;
  created_by: string;
  created_by_user_display_name?: string;
  created_by_actor_name?: string;
  updated_at: string;
  message_count: number;
  last_message_preview: string;
  matched_snippets: string[];
  visibility_summary: VisibilitySummary;
};

type TeamWithMembers = Team & { members: User[] };
type PageInfo = {
  limit: number;
  offset: number;
  has_more: boolean;
  next_cursor?: string;
  previous_cursor?: string;
};

async function responseJSON(response: Response) {
  const data = await response.json().catch(() => ({}));
  if (!response.ok) throw new Error(data.error ?? data.message ?? `HTTP ${response.status}`);
  return data;
}

function formatDate(value: string) {
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? value : date.toLocaleString();
}

function visibilityLabels(summary: VisibilitySummary) {
  const labels: string[] = [];
  if (summary.private) labels.push("Private");
  labels.push(...summary.shared_teams.map((team) => team.name));
  if (summary.public) labels.push("Public");
  return labels.length > 0 ? labels : ["Unshared"];
}

export function OwnerContentView() {
  const router = useRouter();
  const [users, setUsers] = useState<User[]>([]);
  const [teams, setTeams] = useState<TeamWithMembers[]>([]);
  const [threads, setThreads] = useState<ThreadSummary[]>([]);
  const [query, setQuery] = useState("");
  const [submittedQuery, setSubmittedQuery] = useState("");
  const [userID, setUserID] = useState("");
  const [teamRef, setTeamRef] = useState("");
  const [cursor, setCursor] = useState("");
  const [page, setPage] = useState<PageInfo>({ limit: 25, offset: 0, has_more: false });
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);

  const load = useCallback(async (signal: AbortSignal) => {
    setLoading(true);
    setError(null);
    try {
      const params = new URLSearchParams({ limit: "25" });
      if (cursor) params.set("cursor", cursor);
      if (userID) params.set("user_id", userID);
      if (teamRef) params.set("team", teamRef);
      const contentPath = submittedQuery
        ? `/api/owner/content/search?${new URLSearchParams({ ...Object.fromEntries(params), query: submittedQuery }).toString()}`
        : `/api/owner/content/threads?${params.toString()}`;
      const [contentResponse, usersResponse, teamsResponse] = await Promise.all([
        fetch(contentPath, { cache: "no-store", signal }),
        fetch("/api/owner/users?limit=100", { cache: "no-store", signal }),
        fetch("/api/owner/teams?limit=100", { cache: "no-store", signal })
      ]);
      if ([contentResponse, usersResponse, teamsResponse].some((response) => response.status === 401 || response.status === 403)) {
        router.replace("/login?next=/owner/content");
        return;
      }
      const [contentData, usersData, teamsData] = await Promise.all([
        responseJSON(contentResponse),
        responseJSON(usersResponse),
        responseJSON(teamsResponse)
      ]);
      setThreads(contentData.threads ?? []);
      setPage(contentData.page ?? { limit: 25, offset: 0, has_more: false });
      setUsers(usersData.users ?? []);
      setTeams(teamsData.teams ?? []);
    } catch (err) {
      if (err instanceof DOMException && err.name === "AbortError") return;
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      if (!signal.aborted) setLoading(false);
    }
  }, [cursor, router, submittedQuery, teamRef, userID]);

  useEffect(() => {
    const controller = new AbortController();
    const timer = window.setTimeout(() => { void load(controller.signal); }, 0);
    return () => {
      window.clearTimeout(timer);
      controller.abort();
    };
  }, [load]);

  const selectedUser = useMemo(() => users.find((user) => user.id === userID), [userID, users]);
  const selectedTeam = useMemo(() => teams.find((team) => team.id === teamRef || team.slug === teamRef), [teamRef, teams]);
  const userOptions = useMemo(
    () => [
      { label: "All users", value: "all" },
      ...users.map((user) => ({
        label: `${user.display_name}${user.disabled_at ? " · disabled" : ""}`,
        value: user.id
      }))
    ],
    [users]
  );
  const teamOptions = useMemo(
    () => [
      { label: "All teams", value: "all" },
      ...teams.map((team) => ({ label: team.name, value: team.id }))
    ],
    [teams]
  );

  function submitSearch(event: FormEvent) {
    event.preventDefault();
    setCursor("");
    setSubmittedQuery(query.trim());
  }

  function changeUser(value: string) {
    setCursor("");
    setUserID(value);
  }

  function changeTeam(value: string) {
    setCursor("");
    setTeamRef(value);
  }

  return (
      <PanelMain>
        <PanelHeader
          eyebrow="All content · Owner view, read only"
          title="Inspect every thread without changing it."
          description="Search private and shared content, filter by owner or team, and review preserved attribution and attachment tombstones."
          aside={
            <MetricStrip
              items={[
                { label: "Matching threads", value: threads.length, detail: submittedQuery ? `Search: ${submittedQuery}` : "Current filter set" },
                { label: "Page position", value: threads.length ? `${page.offset + 1}–${page.offset + threads.length}` : "0", detail: "read-only audit rows" }
              ]}
            />
          }
        />

        <Alert>
          <ShieldAlertIcon />
          <AlertTitle>Read-only audit surface</AlertTitle>
          <AlertDescription>
            This view bypasses normal thread visibility only for this permanent-owner browser session. It cannot post, upload, or change visibility.
          </AlertDescription>
        </Alert>

        <div>
            <FieldGroup className="lg:grid lg:grid-cols-[minmax(18rem,1fr)_16rem_16rem] lg:items-end">
              <Field>
                <FieldLabel htmlFor="owner-content-search">Search all content</FieldLabel>
                <form className="flex min-w-0 gap-2" onSubmit={submitSearch}>
                  <Input
                    id="owner-content-search"
                    value={query}
                    onChange={(event) => setQuery(event.target.value)}
                    placeholder="Titles and message bodies"
                  />
                  <Button type="submit">
                    <SearchIcon data-icon="inline-start" />
                    Search
                  </Button>
                  {submittedQuery ? (
                    <Button
                      type="button"
                      variant="outline"
                      size="icon"
                      aria-label="Clear search"
                      onClick={() => { setCursor(""); setQuery(""); setSubmittedQuery(""); }}
                    >
                      <XIcon />
                    </Button>
                  ) : null}
                </form>
              </Field>
              <Field>
                <FieldLabel>User</FieldLabel>
                <Select items={userOptions} value={userID || "all"} onValueChange={(value) => { if (value) changeUser(value === "all" ? "" : value); }}>
                  <SelectTrigger className="w-full"><SelectValue /></SelectTrigger>
                  <SelectContent>
                    <SelectGroup>
                      {userOptions.map((option) => (
                        <SelectItem value={option.value} key={option.value}>{option.label}</SelectItem>
                      ))}
                    </SelectGroup>
                  </SelectContent>
                </Select>
              </Field>
              <Field>
                <FieldLabel>Team share</FieldLabel>
                <Select items={teamOptions} value={teamRef || "all"} onValueChange={(value) => { if (value) changeTeam(value === "all" ? "" : value); }}>
                  <SelectTrigger className="w-full"><SelectValue /></SelectTrigger>
                  <SelectContent>
                    <SelectGroup>
                      {teamOptions.map((option) => (
                        <SelectItem value={option.value} key={option.value}>{option.label}</SelectItem>
                      ))}
                    </SelectGroup>
                  </SelectContent>
                </Select>
              </Field>
            </FieldGroup>
        </div>

        {selectedUser || selectedTeam || submittedQuery ? (
          <div className="flex flex-wrap items-center gap-2">
            <span className="font-mono text-[11px] tracking-[0.05em] text-muted-foreground uppercase">Showing</span>
            {submittedQuery ? <Badge variant="secondary">“{submittedQuery}”</Badge> : null}
            {selectedUser ? <Badge variant="outline">{selectedUser.display_name}</Badge> : null}
            {selectedTeam ? <Badge variant="outline">{selectedTeam.name}</Badge> : null}
          </div>
        ) : null}

        {error ? (
          <Alert variant="destructive">
            <AlertTitle>Owner content failed</AlertTitle>
            <AlertDescription>{error}</AlertDescription>
          </Alert>
        ) : null}

        <section className="grid" aria-label="Deployment content">
          {loading ? <OwnerContentSkeleton /> : null}
          {!loading && !error && threads.length === 0 ? (
            <Empty className="border py-16">
              <EmptyHeader>
                <EmptyMedia variant="icon"><FilesIcon /></EmptyMedia>
                <EmptyTitle>No threads match these filters</EmptyTitle>
                <EmptyDescription>Clear the search or choose a different owner or team.</EmptyDescription>
              </EmptyHeader>
            </Empty>
          ) : null}

          {!loading && !error && threads.length > 0 ? (
            <ol className="border-t">
              {threads.map((thread) => (
                <li className="border-b" key={thread.id}>
                  <Link
                    className="group -mx-3 grid grid-cols-1 items-start gap-x-6 gap-y-3 sm:grid-cols-[minmax(0,1fr)_auto] rounded-2xl px-3 py-4 outline-none transition-colors duration-150 hover:bg-secondary/60 focus-visible:ring-2 focus-visible:ring-ring sm:py-6"
                    href={`/owner/content/${thread.id}`}
                  >
                    <div className="flex min-w-0 flex-col gap-2">
                      <h2 className="font-heading text-[1.2rem] leading-snug font-normal tracking-[-0.015em] text-balance break-words sm:text-[1.3rem]">{thread.title}</h2>
                      <p className="line-clamp-2 max-w-3xl text-sm/relaxed text-muted-foreground">
                        {thread.matched_snippets?.[0] || thread.last_message_preview || "No messages yet."}
                      </p>
                      <p className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-1 text-[13px] text-muted-foreground">
                        <span>{thread.owner.display_name}{thread.owner.disabled_at ? " · disabled" : ""}</span>
                        <span>{thread.message_count} message{thread.message_count === 1 ? "" : "s"}</span>
                        <span>Created by {attributionLabel(thread.created_by_user_display_name, thread.created_by_actor_name, thread.created_by)}</span>
                        <MonoValue className="hidden text-[11px] text-faint sm:inline">{thread.id}</MonoValue>
                      </p>
                    </div>
                    <div className="flex flex-row-reverse items-center justify-end gap-3 sm:flex-col sm:items-end sm:gap-2.5 sm:pt-1.5">
                      <time className="font-mono text-[11.5px] tracking-[0.02em] whitespace-nowrap text-muted-foreground" dateTime={thread.updated_at}>
                        {formatDate(thread.updated_at)}
                      </time>
                      <span className="flex flex-wrap justify-end gap-1.5">
                        {visibilityLabels(thread.visibility_summary).map((label, index) => (
                          <Badge variant="outline" className={label === "Public" ? "border-signal/40 text-signal" : undefined} key={`${label}-${index}`}>{label}</Badge>
                        ))}
                      </span>
                    </div>
                  </Link>
                </li>
              ))}
            </ol>
          ) : null}
        </section>

        {!loading && !error && (page.previous_cursor !== undefined || page.next_cursor !== undefined) ? (
          <div className="flex flex-wrap items-center justify-center gap-3 border-t pt-6">
            <Button variant="outline" type="button" disabled={page.previous_cursor === undefined} onClick={() => setCursor(page.previous_cursor ?? "")}>Newer</Button>
            <span className="font-mono text-[11.5px] tracking-[0.02em] text-muted-foreground">Showing {page.offset + 1}–{page.offset + threads.length}</span>
            <Button variant="outline" type="button" disabled={page.next_cursor === undefined} onClick={() => setCursor(page.next_cursor ?? "")}>Older</Button>
          </div>
        ) : null}
      </PanelMain>
  );
}

function OwnerContentSkeleton() {
  return (
    <ol className="border-t" aria-label="Loading deployment-wide content" aria-busy="true">
      {Array.from({ length: 4 }).map((_, index) => (
        <li className="flex items-start justify-between gap-6 border-b py-6" key={index}>
          <div className="flex flex-1 flex-col gap-3">
            <Skeleton className="h-6 w-3/5" />
            <Skeleton className="h-3 w-4/5" />
            <Skeleton className="h-3 w-56" />
          </div>
          <Skeleton className="h-3 w-32" />
        </li>
      ))}
    </ol>
  );
}
