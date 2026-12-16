"use client";

import Link from "next/link";
import { useCallback, useEffect, useState } from "react";
import { PublicFooter, PublicHeader, PublicPage, publicStyles } from "../../components/public-shell";
import { ThreadMarkdownPreviewButton, useThreadMarkdownPreview } from "../../components/thread-markdown-preview";
import { MessageContent } from "../../threads/[threadId]/message-content";
import { isPlainTextMessage } from "../../threads/[threadId]/markdown-utils";
import { attributionLabel } from "../../components/attribution";
import { useThreadTitle } from "../../components/use-thread-title";
import { cn } from "@/lib/utils";
import { Spinner } from "@/components/ui/spinner";
import { BusyLabel } from "../../components/busy-label";
import styles from "./public-thread.module.css";

type PublicAsset = {
  id: string;
  file_name: string;
  mime_type?: string;
  size_bytes: number;
  created_at: string;
  created_by: string;
  created_by_user_display_name?: string;
  created_by_actor_name?: string;
  purged_at?: string;
  unavailable?: boolean;
  unavailable_reason?: string;
  download_path?: string;
  preview_path?: string;
};

type AssetResolution = {
  available: boolean;
  download_url?: string;
  preview_url?: string;
  unavailable_reason?: string;
};

type PublicMessage = {
  id: string;
  author: string;
  body: string;
  body_content_type?: string;
  created_at: string;
  created_by_user_display_name?: string;
  created_by_actor_name?: string;
  assets: PublicAsset[];
};

type PublicThread = {
  id: string;
  title: string;
  created_at: string;
  updated_at: string;
  created_by: string;
  created_by_user_display_name?: string;
  created_by_actor_name?: string;
  messages: PublicMessage[];
};

async function responseJSON(response: Response) {
  const data = await response.json().catch(() => ({}));
  if (!response.ok) throw new Error(data.error ?? `HTTP ${response.status}`);
  return data;
}

function formatDate(value: string) {
  return new Date(value).toLocaleString(undefined, { dateStyle: "medium", timeStyle: "short" });
}

function formatBytes(value: number) {
  if (value < 1024) return `${value} B`;
  if (value < 1024 * 1024) return `${(value / 1024).toFixed(1)} KB`;
  if (value < 1024 * 1024 * 1024) return `${(value / (1024 * 1024)).toFixed(1)} MB`;
  return `${(value / (1024 * 1024 * 1024)).toFixed(1)} GB`;
}

function isImageAsset(asset: PublicAsset) {
  return Boolean(asset.preview_path && asset.mime_type?.toLowerCase().startsWith("image/"));
}

export function PublicThreadView({ token }: { token: string }) {
  const [thread, setThread] = useState<PublicThread | null>(null);
  const [loading, setLoading] = useState(true);
  const [unavailable, setUnavailable] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [downloadBusy, setDownloadBusy] = useState<string | null>(null);
  const [previewBusy, setPreviewBusy] = useState<string | null>(null);
  const [assetResolutions, setAssetResolutions] = useState<Record<string, AssetResolution>>({});
  const markdownPreview = useThreadMarkdownPreview(thread?.id ?? `public:${token}`, "local");
  useThreadTitle(thread);

  const plainTextCount = thread?.messages.filter((message) => isPlainTextMessage(message.body, message.body_content_type)).length ?? 0;

  const load = useCallback(async () => {
    setLoading(true);
    setError(null);
    try {
      const response = await fetch(`/api/public/threads/${encodeURIComponent(token)}`, { cache: "no-store" });
      if (response.status === 404) {
        setUnavailable(true);
        setThread(null);
        return;
      }
      const data = await responseJSON(response);
      setThread(data.thread);
      setAssetResolutions({});
      setUnavailable(false);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setLoading(false);
    }
  }, [token]);

  useEffect(() => {
    const timer = window.setTimeout(() => { void load(); }, 0);
    return () => window.clearTimeout(timer);
  }, [load]);

  useEffect(() => {
    if (!thread) return;
    const controller = new AbortController();
    const images = thread.messages.flatMap((message) => message.assets).filter((asset) => (
      isImageAsset(asset) && !asset.purged_at && !asset.unavailable
    ));

    void Promise.all(images.map(async (asset) => {
      if (!asset.preview_path) return;
      try {
        const response = await fetch(asset.preview_path, { cache: "no-store", signal: controller.signal });
        const data = await response.json().catch(() => ({}));
        if (!response.ok || data.available === false || typeof data.preview_url !== "string" || data.preview_url === "") {
          setAssetResolutions((current) => ({
            ...current,
            [asset.id]: {
              available: false,
              unavailable_reason: data.unavailable_reason || "Attachment preview unavailable"
            }
          }));
          return;
        }
        setAssetResolutions((current) => ({
          ...current,
          [asset.id]: { ...current[asset.id], available: true, preview_url: data.preview_url }
        }));
      } catch (err) {
        if (err instanceof DOMException && err.name === "AbortError") return;
        setAssetResolutions((current) => ({
          ...current,
          [asset.id]: { available: false, unavailable_reason: "Attachment preview unavailable" }
        }));
      }
    }));

    return () => controller.abort();
  }, [thread]);

  async function download(asset: PublicAsset) {
    if (!asset.download_path || asset.purged_at) return;
    setDownloadBusy(asset.id);
    setError(null);
    try {
      const response = await fetch(asset.download_path, { cache: "no-store" });
      const data = await responseJSON(response);
      if (data.available === false) {
        setAssetResolutions((current) => ({
          ...current,
          [asset.id]: { available: false, unavailable_reason: data.unavailable_reason || "Attachment unavailable" }
        }));
        return;
      }
      if (typeof data.download_url !== "string" || data.download_url === "") {
        throw new Error("The attachment download URL was not returned.");
      }
      setAssetResolutions((current) => ({
        ...current,
        [asset.id]: { ...current[asset.id], available: true, download_url: data.download_url }
      }));
      window.location.assign(data.download_url);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setDownloadBusy(null);
    }
  }

  async function preview(asset: PublicAsset) {
    if (!asset.preview_path || asset.purged_at) return;
    setPreviewBusy(asset.id);
    setError(null);
    try {
      const response = await fetch(asset.preview_path, { cache: "no-store" });
      const data = await responseJSON(response);
      if (data.available === false) {
        setAssetResolutions((current) => ({
          ...current,
          [asset.id]: { available: false, unavailable_reason: data.unavailable_reason || "Attachment unavailable" }
        }));
        return;
      }
      if (typeof data.preview_url !== "string" || data.preview_url === "") {
        throw new Error("The attachment preview URL was not returned.");
      }
      setAssetResolutions((current) => ({
        ...current,
        [asset.id]: { ...current[asset.id], available: true, preview_url: data.preview_url }
      }));
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setPreviewBusy(null);
    }
  }

  return (
    <PublicPage>
      <PublicHeader label="Shared thread">
        <span className={styles.readOnly}>Read only</span>
      </PublicHeader>

      <main className={cn(publicStyles.container, styles.main)}>
        {loading && <LoadingState/>}
        {!loading && unavailable && <UnavailableState/>}
        {!loading && !unavailable && !thread && error && <FailedState message={error} onRetry={() => void load()}/>}
        {!loading && !unavailable && thread && (
          <>
            <section className={styles.hero}>
              <p className={publicStyles.label}>Public thread · {thread.messages.length} {thread.messages.length === 1 ? "message" : "messages"}</p>
              <h1>{thread.title || "Untitled thread"}</h1>
              <div className={styles.threadMeta}><span>Created by {attributionLabel(thread.created_by_user_display_name, thread.created_by_actor_name, thread.created_by)}</span><span>Updated {formatDate(thread.updated_at)}</span></div>
              <p>This live URL provides read-only access. Posting, uploads, and visibility changes require an authenticated Agentbox user. <a href={`/share/${encodeURIComponent(token)}.md`}>Markdown for agents</a>.</p>
              <div className={styles.tools}>
                <ThreadMarkdownPreviewButton
                  active={markdownPreview.allPlainAsMarkdown}
                  count={plainTextCount}
                  onToggle={markdownPreview.toggleAll}
                />
                {plainTextCount > 0 ? <span>Preview only · original text is unchanged</span> : null}
              </div>
            </section>

            {error && <div className={styles.error}><strong>Attachment action failed.</strong><span>{error}</span></div>}

            <section className={styles.timeline} aria-label="Thread messages">
              {thread.messages.length === 0 && <div className={styles.empty}>This thread has no messages yet.</div>}
              {thread.messages.map((message, index) => (
                <article className={styles.message} key={message.id}>
                  <div className={styles.messageContent}>
                    <header><strong>{attributionLabel(message.created_by_user_display_name, message.created_by_actor_name, message.author)}</strong><span>{String(index + 1).padStart(2, "0")}</span><time dateTime={message.created_at}>{formatDate(message.created_at)}</time></header>
                    {message.body && <MessageContent
                      body={message.body}
                      contentType={message.body_content_type}
                      forceMarkdown={markdownPreview.isMessageMarkdown(message.id)}
                      onForceMarkdownChange={(enabled) => markdownPreview.setMessageMarkdown(message.id, enabled)}
                    />}
                    {message.assets.length > 0 && (
                      <div className={styles.attachments}>
                        {message.assets.map((asset) => {
                          const resolution = assetResolutions[asset.id];
                          const unavailableAsset = asset.unavailable || resolution?.available === false;
                          return (
                            <div className={styles.attachmentGroup} key={asset.id}>
                              {!asset.purged_at && !unavailableAsset && resolution?.preview_url && (
                                // eslint-disable-next-line @next/next/no-img-element
                                <img className={styles.attachmentPreview} src={resolution.preview_url} alt={asset.file_name} loading="lazy" />
                              )}
                              {asset.purged_at ? <div className={`${styles.attachment} ${styles.attachmentPurged}`}>
                                <span className={styles.fileIcon}>×</span>
                                <span><strong>{asset.file_name}</strong><small>{asset.mime_type || "File"} · {formatBytes(asset.size_bytes)}</small></span>
                                <em>Attachment deleted by deployment owner</em>
                              </div> : unavailableAsset ? <div className={`${styles.attachment} ${styles.attachmentPurged}`}>
                                <span className={styles.fileIcon}>!</span>
                                <span><strong>{asset.file_name}</strong><small>{asset.mime_type || "File"} · {formatBytes(asset.size_bytes)}</small></span>
                                <em>{resolution?.unavailable_reason || asset.unavailable_reason || "Attachment unavailable"}</em>
                              </div> : <>
                                {asset.preview_path && !isImageAsset(asset) && !resolution?.preview_url && <button type="button" className={styles.attachment} onClick={() => void preview(asset)} disabled={previewBusy === asset.id}>
                                  <span className={styles.fileIcon}>◫</span>
                                  <span><strong>{asset.file_name}</strong><small>{asset.mime_type || "File"} · {formatBytes(asset.size_bytes)}</small></span>
                                  <em><BusyLabel busy={previewBusy === asset.id}>Load preview</BusyLabel></em>
                                </button>}
                                {isImageAsset(asset) && !resolution && <div className={styles.attachment}>
                                  <span className={styles.fileIcon}>◫</span>
                                  <span><strong>{asset.file_name}</strong><small>{asset.mime_type || "Image"} · {formatBytes(asset.size_bytes)}</small></span>
                                  <em><Spinner aria-label="Loading preview" /></em>
                                </div>}
                                <button type="button" className={styles.attachment} onClick={() => void download(asset)} disabled={downloadBusy === asset.id}>
                                  <span className={styles.fileIcon}>↧</span>
                                  <span><strong>{asset.file_name}</strong><small>{asset.mime_type || "File"} · {formatBytes(asset.size_bytes)}</small></span>
                                  <em><BusyLabel busy={downloadBusy === asset.id}>Download</BusyLabel></em>
                                </button>
                              </>}
                            </div>
                          );
                        })}
                      </div>
                    )}
                  </div>
                </article>
              ))}
            </section>
          </>
        )}
      </main>

      <PublicFooter note="Shared from Agentbox. One thread, separate people and agents, preserved attribution.">
        <Link href="/">What is Agentbox?</Link>
      </PublicFooter>
    </PublicPage>
  );
}

function LoadingState() {
  return <div className={styles.state}><span className={styles.stateDot} aria-hidden="true" /><h1>Opening shared thread</h1><p>Checking the live public link.</p></div>;
}

function UnavailableState() {
  return <div className={styles.state}><h1>This shared thread is unavailable.</h1><p>The link may have been revoked or rotated by a thread participant.</p><Link className={publicStyles.pill} href="/">Go to Agentbox</Link></div>;
}

function FailedState({ message, onRetry }: { message: string; onRetry: () => void }) {
  return <div className={styles.state}><h1>This thread could not be loaded.</h1><p>{message}</p><button className={publicStyles.pill} type="button" onClick={onRetry}>Try again</button></div>;
}
