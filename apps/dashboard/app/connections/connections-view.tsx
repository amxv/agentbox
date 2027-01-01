"use client";

import { ArrowRightIcon, ChevronDownIcon, PlusIcon, RotateCwIcon, ShieldAlertIcon, UnplugIcon } from "lucide-react";
import Link from "next/link";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useRouter } from "next/navigation";
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle
} from "@/components/ui/alert-dialog";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from "@/components/ui/collapsible";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { pollWhileAttended } from "@/lib/attended-polling";
import { sortConnections, type Connection, type Credential, type Grant } from "@/lib/connections";
import { apiFetch } from "../components/api-fetch";
import { loginPathForCurrentPage } from "../components/api-paths";
import { BusyLabel } from "../components/busy-label";
import { PanelHeader, PanelMain } from "../components/panel-shell";
import { CliDialogBody, KeyDialogBody, McpDialogBody, type KeyUse } from "./add-dialog";
import { AddPanel, type Way } from "./add-panel";
import { ConnectionList, ConnectionListSkeleton, type ConnectionAction } from "./connection-list";
import { CopyField } from "./copy-field";
import { RaycastSteps, SecretReveal, type RaycastSetup, type Secret } from "./secret-reveal";

/** A new connection shows up by itself this soon while someone is waiting for it. */
const REFRESH_MS = 30_000;

type Loaded = { grants: Grant[]; credentials: Credential[] };

type Open =
  /** `known` holds what was connected before, to notice what comes in. It is null if that wasn't loaded yet. */
  | { kind: "add"; way: Way; use: KeyUse; known: Set<string> | null }
  | { kind: "secret"; secret: Secret }
  | { kind: "setup"; setup: RaycastSetup };

class SignedOutError extends Error {}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const response = await apiFetch(path, { cache: "no-store", ...init });
  if (response.status === 401) throw new SignedOutError();
  const data = await response.json().catch(() => ({})) as T & { error?: string };
  if (!response.ok) throw new Error(data.error ?? `HTTP ${response.status}`);
  return data;
}

function send<T>(method: string, path: string, body?: unknown) {
  return request<T>(path, { method, ...(body === undefined ? {} : { headers: { "content-type": "application/json" }, body: JSON.stringify(body) }) });
}

async function fetchCredentials() {
  const credentials: Credential[] = [];
  let cursor: string | null | undefined = "";
  do {
    const query: string = `limit=100${cursor ? `&cursor=${encodeURIComponent(cursor)}` : ""}`;
    const data: { credentials?: Credential[]; page?: { next_cursor?: string | null } } = await request(`/api/keys?${query}`);
    credentials.push(...(data.credentials ?? []));
    cursor = data.page?.next_cursor;
  } while (cursor);
  return credentials;
}

const reason = (err: unknown) => err instanceof Error ? err.message : String(err);

export function ConnectionsView() {
  const router = useRouter();
  const [loaded, setLoaded] = useState<Loaded | null>(null);
  const [mcpURL, setMCPURL] = useState("");
  const [now, setNow] = useState(0);
  const [error, setError] = useState<string | null>(null);
  const [open, setOpen] = useState<Open | null>(null);
  const [confirming, setConfirming] = useState<{ action: "disconnect" | "rotate"; connection: Connection } | null>(null);
  const latestLoad = useRef(0);

  /** Sends someone whose session is over to sign in, and tells whether that was it. */
  const signedOut = useCallback((err: unknown) => {
    if (!(err instanceof SignedOutError)) return false;
    router.replace(loginPathForCurrentPage());
    return true;
  }, [router]);

  const load = useCallback(async () => {
    const turn = ++latestLoad.current;
    try {
      // All or nothing: a list that lacks some of what has access would be wrong, not just short.
      const [apps, credentials] = await Promise.all([
        request<{ grants?: Grant[]; mcp_url?: string }>("/api/oauth/grants"),
        fetchCredentials()
      ]);
      if (turn !== latestLoad.current) return;
      setLoaded({ grants: apps.grants ?? [], credentials });
      setMCPURL(apps.mcp_url || `${window.location.origin}/api/mcp`);
      setNow(Date.now());
      setError(null);
    } catch (err) {
      if (turn === latestLoad.current && !signedOut(err)) setError(reason(err));
    }
  }, [signedOut]);

  useEffect(() => {
    const timer = window.setTimeout(() => {
      void load();
      // Guides link straight to one of these, such as /connections?add=raycast.
      const add = new URLSearchParams(window.location.search).get("add");
      if (add === "mcp" || add === "cli" || add === "key") setOpen({ kind: "add", way: add, use: "script", known: null });
      else if (add === "raycast") setOpen({ kind: "add", way: "key", use: "raycast", known: null });
    }, 0);
    const stop = pollWhileAttended({ intervalMs: REFRESH_MS, check: () => void load() });
    return () => {
      window.clearTimeout(timer);
      stop();
    };
  }, [load]);

  const { active, revoked } = useMemo(() => sortConnections(loaded?.grants ?? [], loaded?.credentials ?? []), [loaded]);
  const baseURL = mcpURL.replace(/\/api\/mcp$/, "");
  const first = loaded !== null && active.length === 0;

  function add(way: Way) {
    setOpen({ kind: "add", way, use: "script", known: new Set(active.map(({ id }) => id)) });
  }

  function close() {
    setOpen(null);
    if (window.location.search) window.history.replaceState(null, "", window.location.pathname);
  }

  function reveal(secret: Secret) {
    setOpen({ kind: "secret", secret });
    void load();
  }

  const cliCommand = (key: string) => `agentbox profiles add local --base-url ${baseURL} --api-key ${key} --activate`;

  async function create(use: KeyUse, name: string) {
    try {
      if (use === "raycast") {
        const made = await send<{ credential: Credential & { key: string }; raycast_setup: RaycastSetup }>("POST", "/api/raycast-installations", { label: name });
        return reveal({ name: made.credential.name, key: made.credential.key, raycastSetup: made.raycast_setup });
      }
      const made = await send<{ key: Credential & { key: string } }>("POST", "/api/keys", { name, purpose: "custom" });
      reveal({ name: made.key.name, key: made.key.key, cliCommand: cliCommand(made.key.key) });
    } catch (err) {
      if (!signedOut(err)) throw err;
    }
  }

  async function rotate(connection: Connection) {
    const made = await send<{ credential: Credential & { key: string }; raycast_setup?: RaycastSetup | null }>("PATCH", `/api/keys/${encodeURIComponent(connection.id)}`);
    reveal({ name: made.credential.name, key: made.credential.key, raycastSetup: made.raycast_setup, cliCommand: cliCommand(made.credential.key) });
  }

  const pathOf = (connection: Connection) => `${connection.via === "key" ? "/api/keys" : "/api/oauth/grants"}/${encodeURIComponent(connection.id)}`;

  async function confirm() {
    if (!confirming) return;
    const { action, connection } = confirming;
    try {
      if (action === "rotate") await rotate(connection);
      else {
        await send("DELETE", pathOf(connection));
        await load();
      }
      setConfirming(null);
    } catch (err) {
      if (!signedOut(err)) throw err;
    }
  }

  async function rename(connection: Connection, name: string) {
    try {
      await send("PUT", `${pathOf(connection)}/name`, { name });
      await load();
    } catch (err) {
      if (!signedOut(err)) throw err;
    }
  }

  async function act(action: ConnectionAction, connection: Connection) {
    if (action !== "setup") return setConfirming({ action, connection });
    try {
      const { raycast_setup: setup } = await request<{ raycast_setup: RaycastSetup }>(`/api/keys/${encodeURIComponent(connection.id)}/setup`);
      setOpen({ kind: "setup", setup: { ...setup, label: connection.name } });
    } catch (err) {
      if (!signedOut(err)) setError(reason(err));
    }
  }

  const adding = open?.kind === "add" ? open : null;
  const arrived = adding?.known ? active.find(({ id, via, agent }) => (adding.way === "mcp" ? via === "sign-in" : agent === "cli") && !adding.known!.has(id)) : undefined;

  return (
    <>
      <PanelMain>
        <PanelHeader
          className="lg:grid-cols-[minmax(0,1fr)_22rem]"
          title="Connections"
          description={first ? "Connect an agent, and it can read and post to your board as you." : "Everything that can read and post to your board as you."}
          aside={mcpURL ? <CopyField value={mcpURL} label="MCP URL" caption="MCP URL" /> : <div className="h-[62px]" />}
        />

        {error ? (
          <Alert variant="destructive">
            <ShieldAlertIcon />
            <AlertTitle>{loaded ? "Something went wrong" : "Could not load your connections"}</AlertTitle>
            <AlertDescription>{error}</AlertDescription>
          </Alert>
        ) : null}

        {first ? (
          <section className="flex flex-col gap-4" aria-labelledby="add-heading">
            <h2 className="font-heading text-[1.35rem] leading-tight tracking-[-0.025em]" id="add-heading">Connect your first agent</h2>
            <AddPanel wide onChoose={add} />
            <p className="pt-2 text-sm text-muted-foreground">
              Your board works without one. <Link className="inline-flex items-center gap-1 text-foreground underline underline-offset-4 hover:text-signal" href="/threads">Open your board<ArrowRightIcon className="size-3.5" /></Link>
            </p>
          </section>
        ) : (
          <div className="grid gap-x-10 gap-y-10 lg:grid-cols-[minmax(0,1fr)_22rem]">
            <section className="flex min-w-0 flex-col gap-3" aria-labelledby="connected-heading" aria-busy={!loaded}>
              <div className="flex min-h-9 items-center justify-between gap-3">
                <h2 className="text-[15px] font-medium" id="connected-heading">Connected{loaded ? <span className="ml-2 font-normal text-muted-foreground">{active.length}</span> : null}</h2>
                <Button className="lg:hidden" size="sm" nativeButton={false} render={<a href="#add" />}><PlusIcon data-icon="inline-start" />Connect another</Button>
              </div>
              {loaded ? <ConnectionList connections={active} now={now} label="Connected" onAction={(...args) => void act(...args)} onRename={rename} /> : error ? null : <ConnectionListSkeleton />}
              <PastAccess connections={revoked} now={now} onAction={(...args) => void act(...args)} />
            </section>
            <section className="flex min-w-0 scroll-mt-20 flex-col gap-3" id="add" aria-labelledby="add-heading">
              <h2 className="flex min-h-9 items-center text-[15px] font-medium" id="add-heading">Connect another</h2>
              <AddPanel onChoose={add} />
            </section>
          </div>
        )}
        {first ? <PastAccess connections={revoked} now={now} onAction={(...args) => void act(...args)} /> : null}
      </PanelMain>

      <Dialog
        open={open !== null}
        // A stray click or key press must not take away a secret that can't be shown again.
        onOpenChange={(next) => { if (!next && open?.kind !== "secret") close(); }}
      >
        <DialogContent className="max-h-[calc(100svh-2rem)] grid-cols-[minmax(0,1fr)] overflow-y-auto" showCloseButton={open?.kind !== "secret"}>
          {adding?.way === "mcp" ? (
            <McpDialogBody mcpURL={mcpURL} arrived={arrived?.name} />
          ) : adding?.way === "cli" ? (
            <CliDialogBody baseURL={baseURL} arrived={arrived?.name} />
          ) : adding ? (
            <KeyDialogBody initialUse={adding.use} onCreate={create} />
          ) : open?.kind === "secret" ? (
            <SecretReveal secret={open.secret} onDone={close} />
          ) : open?.kind === "setup" ? (
            <>
              <DialogHeader>
                <DialogTitle>Set up {open.setup.label}</DialogTitle>
                <DialogDescription>The steps again, without the key.</DialogDescription>
              </DialogHeader>
              <RaycastSteps setup={open.setup} />
            </>
          ) : null}
        </DialogContent>
      </Dialog>

      {confirming ? <ConfirmDialog key={confirming.connection.id + confirming.action} {...confirming} onConfirm={confirm} onClose={() => setConfirming(null)} /> : null}
    </>
  );
}

function PastAccess({ connections, now, onAction }: { connections: Connection[]; now: number; onAction: (action: ConnectionAction, connection: Connection) => void }) {
  if (connections.length === 0) return null;
  return (
    <Collapsible>
      <CollapsibleTrigger render={<Button className="group/past -ml-3" variant="ghost" size="sm" />}>
        Disconnected keys <span className="text-faint">{connections.length}</span>
        <ChevronDownIcon data-icon="inline-end" className="transition-transform duration-200 group-data-panel-open/past:rotate-180" />
      </CollapsibleTrigger>
      <CollapsibleContent className="pt-2">
        <ConnectionList connections={connections} now={now} label="Disconnected keys" onAction={onAction} onRename={async () => {}} />
      </CollapsibleContent>
    </Collapsible>
  );
}

function ConfirmDialog({ action, connection, onConfirm, onClose }: {
  action: "disconnect" | "rotate";
  connection: Connection;
  onConfirm: () => Promise<void>;
  onClose: () => void;
}) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  async function run() {
    setBusy(true);
    setError(null);
    try {
      await onConfirm();
    } catch (err) {
      setError(reason(err));
      setBusy(false);
    }
  }

  const rotating = action === "rotate";
  return (
    <AlertDialog open onOpenChange={(next) => { if (!next && !busy) onClose(); }}>
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>{rotating ? "Replace the key of" : "Disconnect"} {connection.name}?</AlertDialogTitle>
          <AlertDialogDescription>
            {rotating
              ? "The key it has now stops working immediately. You get a new one, which is shown once."
              : connection.via === "key"
                ? "Its key stops working immediately, and can't be turned on again. What it posted stays."
                : "It loses access to your board immediately. What it posted stays. To use it again, connect it again and approve it."}
          </AlertDialogDescription>
        </AlertDialogHeader>
        {error ? <p className="text-sm text-destructive" role="alert">{error}</p> : null}
        <AlertDialogFooter>
          <AlertDialogCancel disabled={busy}>Cancel</AlertDialogCancel>
          <AlertDialogAction variant={rotating ? "default" : "destructive"} disabled={busy} onClick={() => void run()}>
            <BusyLabel busy={busy}>{rotating ? <RotateCwIcon data-icon="inline-start" /> : <UnplugIcon data-icon="inline-start" />}{rotating ? "Replace key" : "Disconnect"}</BusyLabel>
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}
