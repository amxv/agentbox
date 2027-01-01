"use client";

import { ChevronDownIcon, PencilIcon } from "lucide-react";
import { useEffect, useRef, useState, type FormEvent, type ReactNode } from "react";
import { Button } from "@/components/ui/button";
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from "@/components/ui/collapsible";
import { Input } from "@/components/ui/input";
import { Skeleton } from "@/components/ui/skeleton";
import type { Connection } from "@/lib/connections";
import { shortRelativeTime } from "@/lib/relative-time";
import { cn } from "@/lib/utils";
import { BusyLabel } from "../components/busy-label";
import { MonoValue } from "../components/panel-shell";
import { AGENT_KINDS, AgentIcon } from "./agents";

export type ConnectionAction = "disconnect" | "rotate" | "setup";

function formatDate(value: string) {
  return new Date(value).toLocaleString(undefined, { dateStyle: "medium", timeStyle: "short" });
}

function formatDay(value: string) {
  return new Date(value).toLocaleDateString(undefined, { month: "short", day: "numeric", year: "numeric" });
}

/** "just now", "3h ago", or the date once it is more than a week back. */
function ago(value: string, now: number) {
  const short = shortRelativeTime(value, now);
  if (short === "now") return "just now";
  return /^\d+[mhd]$/.test(short) ? `${short} ago` : short;
}

type RowHandlers = {
  onAction: (action: ConnectionAction, connection: Connection) => void;
  /** Resolves once the list has the new name, and rejects with the reason it can't have it. */
  onRename: (connection: Connection, name: string) => Promise<void>;
};

export function ConnectionList({ connections, now, label, onAction, onRename }: { connections: Connection[]; now: number; label: string } & RowHandlers) {
  return (
    <ul className="border-t" aria-label={label}>
      {connections.map((connection) => (
        <ConnectionRow
          key={connection.id}
          connection={connection}
          now={now}
          onAction={(action) => onAction(action, connection)}
          onRename={(name) => onRename(connection, name)}
        />
      ))}
    </ul>
  );
}

function ConnectionRow({ connection, now, onAction, onRename }: {
  connection: Connection;
  now: number;
  onAction: (action: ConnectionAction) => void;
  onRename: (name: string) => Promise<void>;
}) {
  const [renaming, setRenaming] = useState(false);
  const row = useRef<HTMLButtonElement | null>(null);
  const revoked = connection.revokedAt;

  function stopRenaming() {
    setRenaming(false);
    // The form is gone by then, and the keyboard would start over at the top of the page.
    window.requestAnimationFrame(() => row.current?.focus());
  }

  const use = revoked
    ? `Ended ${ago(revoked, now)}`
    : connection.lastUsedAt ? `Used ${ago(connection.lastUsedAt, now)}` : "Never used";
  return (
    <li className="border-b">
      <Collapsible>
        {renaming ? <RenameForm connection={connection} onRename={onRename} onClose={stopRenaming} /> : (
        <div className="flex items-center gap-1 py-1.5">
          <CollapsibleTrigger ref={row} className="group/row -ml-2 flex min-w-0 flex-1 items-center gap-3 rounded-xl px-2 py-2 text-left outline-none transition-colors duration-150 hover:bg-secondary/60 focus-visible:ring-2 focus-visible:ring-ring">
            <AgentIcon agent={connection.agent} className={cn(revoked && "opacity-50")} />
            <span className="flex min-w-0 flex-1 flex-col">
              <span className={cn("flex min-w-0 items-center gap-1.5 text-[15px] leading-6 font-medium tracking-[-0.01em]", revoked && "text-muted-foreground")}>
                <span className="truncate">{connection.name}</span>
                <ChevronDownIcon className="size-3.5 shrink-0 text-faint transition-transform duration-200 group-hover/row:text-foreground group-data-panel-open/row:rotate-180" aria-hidden="true" />
              </span>
              <span className="truncate text-[13px] leading-5 text-muted-foreground">
                {whatItIs(connection)}
                <span className="sm:hidden"> · {use}</span>
              </span>
            </span>
            <span className="hidden w-44 shrink-0 text-[13px] whitespace-nowrap text-muted-foreground xl:block">Connected {shortRelativeTime(connection.connectedAt, now) === "now" ? "just now" : formatDay(connection.connectedAt)}</span>
            <span className={cn("hidden w-32 shrink-0 text-[13px] sm:block", connection.lastUsedAt && !revoked ? "text-foreground" : "text-muted-foreground")}>{use}</span>
          </CollapsibleTrigger>
          {!revoked ? (
            <div className="hidden items-center sm:flex">
              <Button variant="ghost" size="icon-sm" aria-label={`Rename ${connection.name}`} title="Rename" onClick={() => setRenaming(true)}><PencilIcon /></Button>
              <Button variant="ghost" size="sm" aria-label={`Disconnect ${connection.name}`} onClick={() => onAction("disconnect")}>Disconnect</Button>
            </div>
          ) : null}
        </div>
        )}
        <CollapsibleContent>
          <div className="flex flex-col gap-4 pt-1 pb-5 sm:pl-12">
            <dl className="grid gap-x-6 gap-y-3 text-sm sm:grid-cols-2">
              {connection.via === "key" && connection.originalName ? <Detail label="First name">{connection.originalName}</Detail> : null}
              <Detail label="Connected">{formatDate(connection.connectedAt)}</Detail>
              <Detail label="Last used">{connection.lastUsedAt ? formatDate(connection.lastUsedAt) : "Never"}</Detail>
              {connection.expiresAt ? <Detail label="Needs approval again">{formatDate(connection.expiresAt)}, unless used before then</Detail> : null}
              {revoked ? <Detail label="Disconnected">{formatDate(revoked)}</Detail> : null}
              {connection.keyMasked ? <Detail label="Key"><MonoValue>{connection.keyMasked}</MonoValue></Detail> : null}
              {connection.rotatedAt ? <Detail label="Key replaced">{formatDate(connection.rotatedAt)}</Detail> : null}
              <Detail label="Can use"><MonoValue className="break-normal">{connection.scopes.length > 0 ? connection.scopes.join(", ") : "Legacy default"}</MonoValue></Detail>
              {connection.clientId ? <Detail label="App ID"><MonoValue>{connection.clientId}</MonoValue></Detail> : null}
              <Detail label="Connection ID"><MonoValue>{connection.id}</MonoValue></Detail>
            </dl>
            {!revoked || connection.agent === "raycast" ? (
              <div className="flex flex-wrap gap-2 max-sm:order-first">
                {!revoked ? <Button className="sm:hidden" variant="outline" size="sm" onClick={() => setRenaming(true)}>Rename</Button> : null}
                {connection.via === "key" && !revoked ? <Button variant="outline" size="sm" onClick={() => onAction("rotate")}>Replace key</Button> : null}
                {connection.agent === "raycast" ? <Button variant="outline" size="sm" onClick={() => onAction("setup")}>Setup steps</Button> : null}
                {!revoked ? <Button className="sm:hidden" variant="destructive" size="sm" onClick={() => onAction("disconnect")}>Disconnect</Button> : null}
              </div>
            ) : null}
          </div>
        </CollapsibleContent>
      </Collapsible>
    </li>
  );
}

/** A renamed app is still shown with its real name, so that no name can hide it. */
function whatItIs({ agent, via, originalName }: Connection) {
  return via === "sign-in" && originalName ? `${originalName} · ${AGENT_KINDS[agent]}` : AGENT_KINDS[agent];
}

/** Takes the place of the row while its name is edited. */
function RenameForm({ connection, onRename, onClose }: { connection: Connection; onRename: (name: string) => Promise<void>; onClose: () => void }) {
  const [name, setName] = useState(connection.name);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const field = useRef<HTMLInputElement | null>(null);
  const { id, originalName } = connection;

  useEffect(() => field.current?.select(), []);

  async function save(next: string) {
    const problem = nameProblem(next);
    if (problem) {
      setError(problem);
      field.current?.focus();
      return;
    }
    if (next.trim() === connection.name) return onClose();
    setBusy(true);
    setError(null);
    try {
      await onRename(next.trim());
      onClose();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
      setBusy(false);
      field.current?.focus();
    }
  }

  return (
    <form
      className="flex flex-col gap-2 py-3"
      onSubmit={(event: FormEvent) => { event.preventDefault(); if (!busy) void save(name); }}
      onKeyDown={(event) => { if (event.key === "Escape" && !busy) onClose(); }}
    >
      <div className="flex flex-wrap items-center gap-2 sm:flex-nowrap">
        <AgentIcon agent={connection.agent} />
        <Input
          ref={field}
          className="min-w-0 flex-1 basis-48"
          value={name}
          onChange={(event) => { setName(event.target.value); setError(null); }}
          aria-label={`New name for ${connection.name}`}
          aria-invalid={error ? true : undefined}
          aria-describedby={`rename-note-${id}`}
          autoComplete="off"
          autoFocus
        />
        <div className="flex gap-2 max-sm:ml-11">
          <Button type="submit" disabled={busy}><BusyLabel busy={busy}>Save</BusyLabel></Button>
          <Button type="button" variant="ghost" disabled={busy} onClick={onClose}>Cancel</Button>
        </div>
      </div>
      <div className="flex flex-wrap items-center gap-x-3 pl-11 text-[13px] text-muted-foreground" id={`rename-note-${id}`}>
        {error ? <span className="text-destructive" role="alert">{error}</span> : <span>{whatItIs({ ...connection, originalName: originalName ?? connection.name })}</span>}
        {originalName ? <Button type="button" variant="link" size="xs" disabled={busy} onClick={() => void save(originalName)}>Go back to “{originalName}”</Button> : null}
      </div>
    </form>
  );
}

/** The server checks the same, and that no other active key has the name. */
function nameProblem(name: string) {
  if (!name.trim()) return "Enter a name.";
  return [...name.trim()].length > 120 ? "A name can have at most 120 characters." : null;
}

function Detail({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="flex min-w-0 flex-col gap-0.5">
      <dt className="text-[13px] text-muted-foreground">{label}</dt>
      <dd className="min-w-0 break-words">{children}</dd>
    </div>
  );
}

export function ConnectionListSkeleton() {
  return (
    <div className="border-t" role="status" aria-label="Loading connections">
      {Array.from({ length: 4 }).map((_, index) => (
        <div className="flex items-center gap-3 border-b py-3.5" key={index}>
          <Skeleton className="size-9 rounded-[10px]" />
          <div className="flex flex-1 flex-col gap-2">
            <Skeleton className="h-4 w-36" />
            <Skeleton className="h-3 w-24" />
          </div>
        </div>
      ))}
    </div>
  );
}
