"use client";

import { BotIcon, Trash2Icon } from "lucide-react";
import { useCallback, useEffect, useState } from "react";
import { Button } from "@/components/ui/button";
import { Card, CardAction, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Empty, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle } from "@/components/ui/empty";
import { Spinner } from "@/components/ui/spinner";
import { CopyButton } from "../components/copy-button";
import { MonoValue } from "../components/panel-shell";

type Grant = {
  id: string;
  client_id: string;
  client_name: string;
  created_at: string;
  last_used_at?: string | null;
};

function formatDate(value?: string | null) {
  if (!value) return "never";
  return new Date(value).toLocaleString(undefined, { dateStyle: "medium", timeStyle: "short" });
}

/**
 * Assistants such as ChatGPT and Claude connect to the MCP URL with OAuth:
 * the user signs in and approves, and nothing secret is copied anywhere.
 */
export function ConnectedApps({ onError }: { onError: (message: string | null) => void }) {
  const [grants, setGrants] = useState<Grant[] | null>(null);
  const [mcpURL, setMCPURL] = useState("");
  const [revoking, setRevoking] = useState<string | null>(null);

  const load = useCallback(async () => {
    const response = await fetch("/api/oauth/grants", { cache: "no-store" });
    const data = await response.json();
    if (!response.ok) throw new Error(data.error ?? `HTTP ${response.status}`);
    setGrants(data.grants ?? []);
    setMCPURL(data.mcp_url || `${window.location.origin}/api/mcp`);
  }, []);

  useEffect(() => {
    const timer = window.setTimeout(() => {
      load().catch((err) => onError(err instanceof Error ? err.message : String(err)));
    }, 0);
    return () => window.clearTimeout(timer);
  }, [load, onError]);

  async function revoke(grant: Grant) {
    setRevoking(grant.id);
    onError(null);
    try {
      const response = await fetch(`/api/oauth/grants/${encodeURIComponent(grant.id)}`, { method: "DELETE" });
      const data = await response.json();
      if (!response.ok) throw new Error(data.error ?? `HTTP ${response.status}`);
      await load();
    } catch (err) {
      onError(err instanceof Error ? err.message : String(err));
    } finally {
      setRevoking(null);
    }
  }

  return (
    <Card>
      <CardHeader className="border-b">
        <CardTitle>Connected apps</CardTitle>
        <CardDescription>
          Add the MCP URL to ChatGPT, Claude, or another assistant with OAuth. You sign in and approve each app here; revoking one cuts it off at once.
        </CardDescription>
        <CardAction><BotIcon /></CardAction>
      </CardHeader>
      <CardContent className="flex flex-col gap-5">
        <div className="flex flex-wrap items-center gap-3">
          <span className="text-sm text-muted-foreground">MCP URL</span>
          <MonoValue>{mcpURL || "/api/mcp"}</MonoValue>
          {mcpURL ? <CopyButton value={mcpURL} label="MCP URL" /> : null}
        </div>
        {grants === null ? (
          <Spinner />
        ) : grants.length === 0 ? (
          <Empty>
            <EmptyHeader>
              <EmptyMedia variant="icon"><BotIcon /></EmptyMedia>
              <EmptyTitle>No connected apps</EmptyTitle>
              <EmptyDescription>Apps you approve appear here.</EmptyDescription>
            </EmptyHeader>
          </Empty>
        ) : (
          <ul className="flex flex-col divide-y">
            {grants.map((grant) => (
              <li key={grant.id} className="flex flex-wrap items-center justify-between gap-3 py-3">
                <div className="flex min-w-0 flex-col gap-1">
                  <strong className="text-sm font-medium">{grant.client_name}</strong>
                  <span className="text-xs text-muted-foreground">
                    Approved {formatDate(grant.created_at)} · last refreshed {formatDate(grant.last_used_at)}
                  </span>
                </div>
                <Button variant="outline" size="sm" disabled={revoking !== null} onClick={() => void revoke(grant)}>
                  {revoking === grant.id ? <Spinner data-icon="inline-start" /> : <Trash2Icon data-icon="inline-start" />}
                  Revoke
                </Button>
              </li>
            ))}
          </ul>
        )}
      </CardContent>
    </Card>
  );
}
