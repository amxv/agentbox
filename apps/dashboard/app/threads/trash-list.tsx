"use client";

import { RotateCcwIcon, Trash2Icon, XIcon } from "lucide-react";
import Link from "next/link";
import { useState } from "react";
import { Button } from "@/components/ui/button";
import { previewLine } from "@/lib/preview-line";
import { removalTime, TRASH_DAYS } from "@/lib/trash";
import { BusyLabel } from "../components/busy-label";
import type { DeletedThread } from "../components/thread-changes";
import { useOffline } from "../components/use-offline";

/** A thread that was just deleted, or brought back. */
export type TrashNotice = { kind: "deleted" | "restored"; thread: DeletedThread };

type TrashedThread = { id: string; title: string; message_count?: number; last_message_preview?: string; deleted_at?: string };

function formatDay(date: Date) {
  return date.toLocaleDateString(undefined, { month: "long", day: "numeric" });
}

/** The person's own deleted threads. They can't be opened, only restored. */
export function TrashList({ threads, onRestore }: { threads: TrashedThread[]; onRestore: (thread: DeletedThread) => Promise<void> }) {
  return (
    <>
      <p className="pb-4 text-[13.5px]/relaxed text-muted-foreground">
        Restoring a thread brings back its posts and the teams it was shared with. A public link has to be created again.
      </p>
      <ol className="border-t">
        {threads.map((thread) => <TrashRow thread={thread} onRestore={onRestore} key={thread.id} />)}
      </ol>
    </>
  );
}

function TrashRow({ thread, onRestore }: { thread: TrashedThread; onRestore: (thread: DeletedThread) => Promise<void> }) {
  const [busy, setBusy] = useState(false);
  const offline = useOffline();
  const count = thread.message_count ?? 0;
  const removed = thread.deleted_at ? removalTime(thread.deleted_at) : null;

  async function restore() {
    setBusy(true);
    await onRestore({ id: thread.id, title: thread.title, hadPublicLink: false });
    setBusy(false);
  }

  return (
    <li className="flex items-center gap-4 border-b py-2.5 text-[13px] leading-5 text-muted-foreground sm:py-3.5">
      <div className="flex min-w-0 flex-1 flex-col sm:gap-y-0.5">
        <h2 className="line-clamp-2 font-heading text-[1.075rem] leading-[1.35rem] font-normal tracking-[-0.01em] break-words text-foreground sm:text-[1.2rem] sm:leading-[1.6rem]">{thread.title}</h2>
        <p className="truncate text-[13.5px]">{previewLine(thread.last_message_preview ?? "") || (count > 0 ? "Attachment only" : "No messages yet")}</p>
        {removed ? <p className="mt-1 text-[12.5px] sm:mt-1.5">Removed for good on <time dateTime={removed.toISOString()}>{formatDay(removed)}</time></p> : null}
      </div>
      <Button type="button" size="sm" variant="outline" disabled={busy || offline} aria-label={`Restore ${thread.title}`} onClick={() => void restore()}>
        <BusyLabel busy={busy}><RotateCcwIcon data-icon="inline-start" />Restore</BusyLabel>
      </Button>
    </li>
  );
}

/** Says what happened to a thread that has just left the board or come back to it, and offers the way back. */
export function TrashNoticeBar({ notice, onUndo, onDismiss }: { notice: TrashNotice; onUndo: () => Promise<void>; onDismiss: () => void }) {
  const [busy, setBusy] = useState(false);
  const { kind, thread } = notice;
  const Icon = kind === "deleted" ? Trash2Icon : RotateCcwIcon;

  async function undo() {
    setBusy(true);
    await onUndo();
    setBusy(false);
  }

  return (
    <div className="flex items-center gap-2.5 rounded-xl border bg-secondary/40 py-1.5 pr-1.5 pl-3.5 text-[13.5px] leading-5" data-trash-notice={kind}>
      <Icon className="size-4 shrink-0 text-muted-foreground" aria-hidden="true" />
      <p className="min-w-0 flex-1" role="status">
        <span className="line-clamp-1 font-medium break-all">{thread.title}</span>
        <span className="text-muted-foreground">
          {kind === "deleted"
            ? `In the trash for ${TRASH_DAYS} days.`
            : `Restored.${thread.hadPublicLink ? " Its public link has to be created again." : ""}`}
        </span>
      </p>
      {kind === "deleted" ? (
        <Button variant="outline" size="sm" type="button" disabled={busy} onClick={() => void undo()}><BusyLabel busy={busy}>Undo</BusyLabel></Button>
      ) : (
        <Button variant="outline" size="sm" nativeButton={false} render={<Link href={`/threads/${thread.id}`} />}>Open</Button>
      )}
      <Button variant="ghost" size="icon-sm" type="button" aria-label="Dismiss" title="Dismiss" onClick={onDismiss}><XIcon /></Button>
    </div>
  );
}
