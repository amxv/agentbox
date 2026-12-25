"use client";

import { ArrowLeftIcon, DownloadIcon, EyeIcon, FileWarningIcon, ShieldAlertIcon } from "lucide-react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { useCallback, useEffect, useState } from "react";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Empty, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle } from "@/components/ui/empty";
import { Skeleton } from "@/components/ui/skeleton";
import { cn } from "@/lib/utils";
import { BusyLabel } from "../../../components/busy-label";
import { attributionLabel } from "../../../components/attribution";
import { useThreadTitle } from "../../../components/use-thread-title";
import { MonoValue, PanelHeader, PanelMain } from "../../../components/panel-shell";
import { MessageContent } from "../../../threads/[threadId]/message-content";
import { isPlainTextMessage } from "../../../threads/[threadId]/markdown-utils";
import { ThreadMarkdownPreviewButton, useThreadMarkdownPreview } from "../../../components/thread-markdown-preview";

type Asset = {
  id: string;
  file_name: string;
  mime_type?: string;
  size_bytes: number;
  download_path?: string;
  preview_path?: string;
  purged_at?: string;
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
  body_content_type?: string;
  created_at: string;
  created_by_user_display_name?: string;
  created_by_actor_name?: string;
  assets: Asset[];
};

type Team = { id: string; slug: string; name: string };

type ThreadDetail = {
  id: string;
  title: string;
  created_by: string;
  created_by_user_display_name?: string;
  created_by_actor_name?: string;
  created_at: string;
  updated_at: string;
  owner: { id: string; email: string; display_name: string; disabled_at?: string };
  visibility: { shared_teams: Team[] };
  visibility_summary: { private: boolean; public: boolean; shared_teams: Team[] };
  messages: Message[];
};

function formatDate(value: string) {
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? value : date.toLocaleString();
}

function formatBytes(value: number) {
  if (value < 1024) return `${value} B`;
  if (value < 1024 * 1024) return `${(value / 1024).toFixed(1)} KB`;
  return `${(value / (1024 * 1024)).toFixed(1)} MB`;
}

function isPreviewableImage(asset: Asset) {
  return Boolean(asset.preview_path && asset.mime_type?.toLowerCase().startsWith("image/") && !asset.purged_at);
}

export function OwnerContentThreadView({ threadId }: { threadId: string }) {
  const router = useRouter();
  const [thread, setThread] = useState<ThreadDetail | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [assetResolutions, setAssetResolutions] = useState<Record<string, AssetResolution>>({});
  const [assetBusy, setAssetBusy] = useState<string | null>(null);
  const markdownPreview = useThreadMarkdownPreview(threadId, "local");
  useThreadTitle(thread);

  const plainTextCount = thread?.messages.filter((message) => isPlainTextMessage(message.body, message.body_content_type)).length ?? 0;

  const load = useCallback(async () => {
    setLoading(true);
    setError(null);
    try {
      const response = await fetch(`/api/owner/content/threads/${encodeURIComponent(threadId)}`, { cache: "no-store" });
      if (response.status === 401 || response.status === 403) {
        router.replace(`/login?next=${encodeURIComponent(`/owner/content/${threadId}`)}`);
        return;
      }
      if (response.status === 404) {
        router.replace("/owner/content");
        return;
      }
      const data = await response.json();
      if (!response.ok) throw new Error(data.error ?? `HTTP ${response.status}`);
      setThread(data.thread);
      setAssetResolutions({});
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setLoading(false);
    }
  }, [router, threadId]);

  useEffect(() => {
    const timer = window.setTimeout(() => { void load(); }, 0);
    return () => window.clearTimeout(timer);
  }, [load]);

  useEffect(() => {
    const assets = thread?.messages.flatMap((message) => message.assets).filter(isPreviewableImage) ?? [];
    if (assets.length === 0) return;

    const controller = new AbortController();
    for (const asset of assets) {
      if (!asset.preview_path) continue;
      void fetch(asset.preview_path, { cache: "no-store", signal: controller.signal })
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
          setAssetResolutions((current) => ({
            ...current,
            [asset.id]: { ...current[asset.id], available: true, preview_failed: true }
          }));
        });
    }
    return () => controller.abort();
  }, [thread]);

  async function resolveAsset(asset: Asset, kind: "download" | "preview") {
    const path = kind === "preview" ? asset.preview_path : asset.download_path;
    if (!path || asset.purged_at) return;
    const busyKey = `${kind}:${asset.id}`;
    setAssetBusy(busyKey);
    setError(null);
    try {
      const response = await fetch(path, { cache: "no-store" });
      const data = await response.json().catch(() => ({}));
      if (!response.ok) throw new Error(data.error ?? `HTTP ${response.status}`);
      if (data.available === false) {
        setAssetResolutions((current) => ({
          ...current,
          [asset.id]: { available: false, unavailable_reason: data.unavailable_reason || "Attachment unavailable" }
        }));
        return;
      }
      const field = kind === "preview" ? "preview_url" : "download_url";
      const signedURL = data[field];
      if (typeof signedURL !== "string" || signedURL === "") throw new Error(`The attachment ${kind} URL was not returned.`);
      setAssetResolutions((current) => ({
        ...current,
        [asset.id]: { ...current[asset.id], available: true, [field]: signedURL }
      }));
      if (kind === "download") window.location.assign(signedURL);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setAssetBusy((current) => current === busyKey ? null : current);
    }
  }

  return (
      <PanelMain className="gap-6 sm:gap-8">
        <div>
          <Button className="-ml-3" variant="ghost" size="sm" nativeButton={false} render={<Link href="/owner/content" />}>
            <ArrowLeftIcon data-icon="inline-start" />
            Deployment content
          </Button>
        </div>

        <Alert>
          <ShieldAlertIcon />
          <AlertTitle>Read-only owner inspection</AlertTitle>
          <AlertDescription>
            This thread may be private to another user. Posting, upload, and visibility controls are intentionally unavailable here.
          </AlertDescription>
        </Alert>

        {loading ? <OwnerThreadSkeleton /> : null}
        {error ? (
          <Alert variant="destructive">
            <AlertTitle>Could not load owner content</AlertTitle>
            <AlertDescription>{error}</AlertDescription>
          </Alert>
        ) : null}

        {thread ? (
          <>
            <PanelHeader
              eyebrow={`Owner inspection · ${thread.messages.length} ${thread.messages.length === 1 ? "message" : "messages"}`}
              title={thread.title}
              description={
                <span className="flex flex-wrap items-center gap-x-5 gap-y-1.5 text-[13.5px]">
                  <span>Owned by {thread.owner.display_name}{thread.owner.disabled_at ? " · disabled" : ""} · {thread.owner.email}</span>
                  <span>Created by {attributionLabel(thread.created_by_user_display_name, thread.created_by_actor_name, thread.created_by)} · {formatDate(thread.created_at)}</span>
                  <span>Updated {formatDate(thread.updated_at)}</span>
                  <MonoValue className="text-[11.5px]">{thread.id}</MonoValue>
                </span>
              }
              actions={
                <>
                  <ThreadMarkdownPreviewButton
                    active={markdownPreview.allPlainAsMarkdown}
                    count={plainTextCount}
                    onToggle={markdownPreview.toggleAll}
                  />
                  {thread.visibility_summary.private ? <Badge variant="outline">Private</Badge> : null}
                  {thread.visibility.shared_teams.map((team) => <Badge variant="outline" key={team.id}>{team.name}</Badge>)}
                  {thread.visibility_summary.public ? <Badge variant="outline" className="border-signal/40 text-signal">Public</Badge> : null}
                </>
              }
            />

            <section className="flex min-w-0 flex-col" aria-label="Thread messages">
              {thread.messages.length === 0 ? (
                <Empty className="border py-16">
                  <EmptyHeader>
                    <EmptyMedia variant="icon"><FileWarningIcon /></EmptyMedia>
                    <EmptyTitle>No messages</EmptyTitle>
                    <EmptyDescription>This thread exists but has no message content.</EmptyDescription>
                  </EmptyHeader>
                </Empty>
              ) : null}

              {thread.messages.map((message, index) => (
                <article
                  key={message.id}
                  className={cn(
                    "relative min-w-0 pb-10 pl-7 sm:pb-14 sm:pl-9",
                    "before:absolute before:top-[12px] before:-bottom-[8px] before:left-[3px] before:w-px before:bg-line-strong last:pb-0 last:before:hidden",
                    "after:absolute after:top-[9px] after:left-0 after:size-[7px] after:rounded-full after:shadow-[0_0_0_5px_var(--background)]",
                    index === thread.messages.length - 1 ? "after:bg-signal" : "after:bg-foreground"
                  )}
                >
                  <header className="mb-4 flex min-w-0 flex-wrap items-baseline gap-x-2.5 gap-y-1">
                    <h2 className="text-[15px] font-[560] break-words">
                      {attributionLabel(message.created_by_user_display_name, message.created_by_actor_name, message.author)}
                    </h2>
                    <span className="font-mono text-[11.5px] tracking-[0.02em] text-faint">{String(index + 1).padStart(2, "0")}</span>
                    <MonoValue className="hidden text-[11px] text-faint sm:inline">{message.id}</MonoValue>
                    <time className="ml-auto font-mono text-[11.5px] tracking-[0.02em] text-muted-foreground" dateTime={message.created_at}>
                      {formatDate(message.created_at)}
                    </time>
                  </header>
                  <div className="grid min-w-0 gap-5">
                    <MessageContent
                      body={message.body}
                      contentType={message.body_content_type}
                      forceMarkdown={markdownPreview.isMessageMarkdown(message.id)}
                      onForceMarkdownChange={(enabled) => markdownPreview.setMessageMarkdown(message.id, enabled)}
                    />
                    {message.assets.length > 0 ? (
                      <div className="grid gap-4">
                        <span className="font-mono text-[11px] tracking-[0.05em] text-muted-foreground uppercase">Attachments</span>
                        {message.assets.map((asset) => {
                          const resolution = assetResolutions[asset.id];
                          const unavailable = asset.unavailable || resolution?.available === false;
                          return (
                            <div className="grid gap-3 rounded-[14px] border bg-card p-3" key={asset.id}>
                              {!asset.purged_at && !unavailable && resolution?.preview_url ? (
                                // eslint-disable-next-line @next/next/no-img-element
                                <img className="max-h-[36rem] w-full rounded-lg bg-secondary object-contain" src={resolution.preview_url} alt={asset.file_name} loading="lazy" />
                              ) : null}
                              {isPreviewableImage(asset) && !resolution?.preview_url && !resolution?.preview_failed && !unavailable ? (
                                <Skeleton className="h-64 w-full" />
                              ) : null}
                              <div className="flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between">
                                <span className="min-w-0">
                                  <strong className="block truncate text-sm font-medium">{asset.file_name}</strong>
                                  <span className="font-mono text-[11px] text-muted-foreground">{asset.mime_type || "File"} · {formatBytes(asset.size_bytes)}</span>
                                </span>
                                {asset.purged_at ? (
                                  <Badge variant="destructive">Deleted by owner</Badge>
                                ) : unavailable ? (
                                  <Badge variant="destructive">{resolution?.unavailable_reason || asset.unavailable_reason || "Attachment unavailable"}</Badge>
                                ) : (
                                  <span className="flex shrink-0 flex-wrap gap-2">
                                    {asset.preview_path && !resolution?.preview_url && (!isPreviewableImage(asset) || resolution?.preview_failed) ? (
                                      <Button variant="outline" size="sm" type="button" disabled={assetBusy === `preview:${asset.id}`} onClick={() => void resolveAsset(asset, "preview")}>
                                        <BusyLabel busy={assetBusy === `preview:${asset.id}`}>
                                          <EyeIcon data-icon="inline-start" />
                                          {resolution?.preview_failed ? "Retry preview" : "Preview"}
                                        </BusyLabel>
                                      </Button>
                                    ) : null}
                                    {asset.download_path ? (
                                      <Button variant="outline" size="sm" type="button" disabled={assetBusy === `download:${asset.id}`} onClick={() => void resolveAsset(asset, "download")}>
                                        <BusyLabel busy={assetBusy === `download:${asset.id}`}>
                                          <DownloadIcon data-icon="inline-start" />
                                          Open
                                        </BusyLabel>
                                      </Button>
                                    ) : null}
                                  </span>
                                )}
                              </div>
                            </div>
                          );
                        })}
                      </div>
                    ) : null}
                  </div>
                </article>
              ))}
            </section>
          </>
        ) : null}
      </PanelMain>
  );
}

function OwnerThreadSkeleton() {
  return (
    <div className="grid gap-10" aria-label="Loading owner content" aria-busy="true">
      <div className="grid gap-4 border-b pb-10">
        <Skeleton className="h-3 w-40" />
        <Skeleton className="h-12 w-3/4" />
        <Skeleton className="h-3 w-1/2" />
      </div>
      {Array.from({ length: 2 }).map((_, index) => (
        <div className="grid gap-3 pl-7 sm:pl-9" key={index}>
          <Skeleton className="h-4 w-48" />
          <Skeleton className="h-3 w-full" />
          <Skeleton className="h-3 w-5/6" />
        </div>
      ))}
    </div>
  );
}
