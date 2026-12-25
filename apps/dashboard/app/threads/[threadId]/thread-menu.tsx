"use client";

import {
  ArchiveIcon,
  ArchiveRestoreIcon,
  BellIcon,
  BellOffIcon,
  CheckIcon,
  EllipsisIcon,
  LinkIcon,
  PencilIcon,
  SmartphoneIcon,
  Trash2Icon,
  XIcon
} from "lucide-react";
import { useRouter } from "next/navigation";
import { useEffect, useRef, useState, type FormEvent, type RefObject } from "react";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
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
import { Button } from "@/components/ui/button";
import { Dialog, DialogClose, DialogContent, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger
} from "@/components/ui/dropdown-menu";
import { Input } from "@/components/ui/input";
import { Skeleton } from "@/components/ui/skeleton";
import { experimentalIosPwaThreadUrl, threadWebUrl } from "@/lib/thread-links";
import { deletionWarning, type Audience } from "@/lib/trash";
import { UnauthorizedError } from "../../components/api-cache";
import { loginPathForCurrentPage } from "../../components/api-paths";
import { BusyLabel } from "../../components/busy-label";
import { deleteThread, loadAudience, renameThread } from "../../components/thread-changes";

type MenuThread = { id: string; title: string };
type DialogProps = {
  thread: MenuThread;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  /** The menu's button, which gets the focus back. */
  menuButton: RefObject<HTMLButtonElement | null>;
};

/** Everything that can be done with a thread as a whole. Only its owner can rename or delete it. */
export function ThreadMenu({ thread, owned, archived, muted, offline, busy, onToggleArchived, onToggleMuted, onRenamed }: {
  thread: MenuThread;
  owned: boolean;
  archived: boolean;
  muted: boolean;
  offline: boolean;
  /** The archive or the notifications are being changed. */
  busy: boolean;
  onToggleArchived: () => void;
  onToggleMuted: () => void;
  onRenamed: (title: string) => void;
}) {
  const buttonRef = useRef<HTMLButtonElement | null>(null);
  const [dialog, setDialog] = useState<"rename" | "delete" | null>(null);
  const [copyResult, setCopyResult] = useState<"Copied" | "Could not copy" | null>(null);

  async function copy(link: string) {
    try {
      await navigator.clipboard.writeText(link);
      setCopyResult("Copied");
    } catch {
      setCopyResult("Could not copy");
    }
    window.setTimeout(() => setCopyResult(null), 1600);
  }

  return (
    <>
      <DropdownMenu>
        <DropdownMenuTrigger
          render={<Button ref={buttonRef} type="button" size="icon-sm" variant="outline" aria-label="Thread options" title="Thread options" />}
        >
          <BusyLabel busy={busy}>
            {copyResult === "Copied" ? <CheckIcon /> : copyResult ? <XIcon /> : <EllipsisIcon />}
          </BusyLabel>
        </DropdownMenuTrigger>
        <span className="sr-only" role="status">{copyResult}</span>
        <DropdownMenuContent align="end" className="w-64">
          {owned ? (
            <DropdownMenuItem disabled={offline} onClick={() => setDialog("rename")}><PencilIcon />Rename</DropdownMenuItem>
          ) : null}
          <DropdownMenuItem disabled={offline || busy} onClick={onToggleArchived}>
            {archived ? <ArchiveRestoreIcon /> : <ArchiveIcon />}
            {archived ? "Unarchive" : "Archive"}
          </DropdownMenuItem>
          <DropdownMenuItem disabled={offline || busy} onClick={onToggleMuted}>
            {muted ? <BellIcon /> : <BellOffIcon />}
            {muted ? "Unmute notifications" : "Mute notifications"}
          </DropdownMenuItem>
          <DropdownMenuItem onClick={() => void copy(threadWebUrl(window.location.origin, thread.id))}><LinkIcon />Copy link</DropdownMenuItem>
          <DropdownMenuItem onClick={() => void copy(experimentalIosPwaThreadUrl(window.location.origin, thread.id))}>
            <SmartphoneIcon />
            <span className="flex flex-col">
              Copy iPhone app link
              <span className="text-xs leading-snug text-muted-foreground">Experimental. It may open the app without the thread.</span>
            </span>
          </DropdownMenuItem>
          {owned ? (
            <>
              <DropdownMenuSeparator className="my-1" />
              <DropdownMenuItem variant="destructive" disabled={offline} onClick={() => setDialog("delete")}><Trash2Icon />Delete</DropdownMenuItem>
            </>
          ) : null}
        </DropdownMenuContent>
      </DropdownMenu>
      <RenameDialog thread={thread} open={dialog === "rename"} onOpenChange={(open) => setDialog(open ? "rename" : null)} menuButton={buttonRef} onRenamed={onRenamed} />
      <DeleteDialog thread={thread} open={dialog === "delete"} onOpenChange={(open) => setDialog(open ? "delete" : null)} menuButton={buttonRef} />
    </>
  );
}

/** Runs a change. A session that has ended leads to the sign-in page, and any other failure is kept to be shown. */
function useChange() {
  const router = useRouter();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  async function run(work: () => Promise<void>) {
    if (busy) return;
    setBusy(true);
    setError(null);
    try {
      await work();
    } catch (err) {
      if (err instanceof UnauthorizedError) router.replace(loginPathForCurrentPage());
      else setError(err instanceof Error ? err.message : String(err));
    } finally {
      setBusy(false);
    }
  }

  return { busy, error, run };
}

function RenameDialog({ thread, open, onOpenChange, menuButton, onRenamed }: DialogProps & { onRenamed: (title: string) => void }) {
  const inputRef = useRef<HTMLInputElement | null>(null);
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent initialFocus={inputRef} finalFocus={menuButton}>
        <DialogHeader>
          <DialogTitle>Rename thread</DialogTitle>
        </DialogHeader>
        <RenameForm thread={thread} inputRef={inputRef} onRenamed={(title) => { onRenamed(title); onOpenChange(false); }} />
      </DialogContent>
    </Dialog>
  );
}

function RenameForm({ thread, inputRef, onRenamed }: { thread: MenuThread; inputRef: RefObject<HTMLInputElement | null>; onRenamed: (title: string) => void }) {
  const [title, setTitle] = useState(thread.title);
  const { busy, error, run } = useChange();
  const next = title.trim();

  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (next && next !== thread.title) void run(async () => onRenamed(await renameThread(thread.id, next)));
  }

  return (
    <form className="grid gap-5" onSubmit={submit}>
      {error ? (
        <Alert variant="destructive">
          <AlertTitle>Could not rename the thread</AlertTitle>
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      ) : null}
      <Input ref={inputRef} aria-label="Thread title" className="h-11 text-[15px]" value={title} readOnly={busy} onChange={(event) => setTitle(event.target.value)} />
      <DialogFooter>
        <DialogClose render={<Button type="button" variant="outline" disabled={busy} />}>Cancel</DialogClose>
        <Button type="submit" disabled={busy || !next || next === thread.title}><BusyLabel busy={busy}>Rename</BusyLabel></Button>
      </DialogFooter>
    </form>
  );
}

function DeleteDialog({ thread, open, onOpenChange, menuButton }: DialogProps) {
  return (
    <AlertDialog open={open} onOpenChange={onOpenChange}>
      <AlertDialogContent finalFocus={menuButton}>
        <DeleteQuestion thread={thread} />
      </AlertDialogContent>
    </AlertDialog>
  );
}

/** Asks once. Afterwards the board offers to undo it. */
function DeleteQuestion({ thread }: { thread: MenuThread }) {
  const router = useRouter();
  const [audience, setAudience] = useState<Audience | "unknown" | null>(null);
  const { busy, error, run } = useChange();

  useEffect(() => {
    let active = true;
    loadAudience(thread.id)
      .catch(() => "unknown" as const)
      .then((loaded) => { if (active) setAudience(loaded); });
    return () => { active = false; };
  }, [thread.id]);

  const warning = audience && deletionWarning(audience);

  function confirm() {
    void run(async () => {
      await deleteThread({ id: thread.id, title: thread.title, hadPublicLink: audience !== null && audience !== "unknown" && audience.public });
      router.replace("/threads");
    });
  }

  return (
    <>
      <AlertDialogHeader className="place-items-start text-left">
        <AlertDialogTitle>Delete this thread?</AlertDialogTitle>
        <AlertDialogDescription render={<div />} className="w-full min-w-0 text-pretty">
          <p className="mb-2 line-clamp-3 font-medium break-words text-foreground">{thread.title}</p>
          {warning ? <p>{warning.access} {warning.restore}</p> : (
            <span className="flex flex-col gap-2 py-1" aria-label="Checking who has access" aria-busy="true">
              <Skeleton className="h-3.5 w-full" />
              <Skeleton className="h-3.5 w-3/4" />
            </span>
          )}
        </AlertDialogDescription>
      </AlertDialogHeader>
      {error ? (
        <Alert variant="destructive">
          <AlertTitle>Could not delete the thread</AlertTitle>
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      ) : null}
      <AlertDialogFooter>
        <AlertDialogCancel disabled={busy}>Cancel</AlertDialogCancel>
        <AlertDialogAction variant="destructive" disabled={busy || !warning} onClick={confirm}><BusyLabel busy={busy}>Delete</BusyLabel></AlertDialogAction>
      </AlertDialogFooter>
    </>
  );
}
