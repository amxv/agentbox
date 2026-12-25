"use client";

import { SearchIcon } from "lucide-react";
import { useEffect, useState } from "react";
import { Dialog, DialogContent, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { InputGroup, InputGroupAddon, InputGroupInput } from "@/components/ui/input-group";
import { Spinner } from "@/components/ui/spinner";
import { BOARD_PATH } from "@/lib/offline-store";
import { shortRelativeTime } from "@/lib/relative-time";
import { fetchOrSaved, readCache } from "../components/api-cache";
import { NoAnswerError } from "../components/api-fetch";

type Thread = { id: string; title: string; updated_at: string };
type ThreadList = { threads?: Thread[] };

const SEARCH_DELAY_MS = 250;

function listPath(query: string) {
  return query ? `/api/threads?${new URLSearchParams({ limit: "50", query })}` : BOARD_PATH;
}

/** Asks which thread something should be added to. */
export function ThreadPicker({ open, onOpenChange, onPick }: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  onPick: (threadId: string) => void;
}) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="gap-4 px-3 pb-3 touch:top-[max(1rem,env(safe-area-inset-top))] touch:translate-y-0">
        <DialogHeader className="px-3 pr-10">
          <DialogTitle className="text-[1.4rem]">Add to a thread</DialogTitle>
        </DialogHeader>
        <PickerList onPick={onPick} />
      </DialogContent>
    </Dialog>
  );
}

function PickerList({ onPick }: { onPick: (threadId: string) => void }) {
  const [search, setSearch] = useState("");
  const [threads, setThreads] = useState<Thread[] | null>(() => readCache<ThreadList>(BOARD_PATH)?.threads ?? null);
  const [problem, setProblem] = useState<string | null>(null);
  const [now] = useState(() => Date.now());
  const query = search.trim();

  useEffect(() => {
    const controller = new AbortController();
    const timer = window.setTimeout(async () => {
      try {
        const { data } = await fetchOrSaved<ThreadList>(listPath(query), controller.signal);
        setThreads(data.threads ?? []);
        setProblem(null);
      } catch (err) {
        if (controller.signal.aborted) return;
        setThreads([]);
        setProblem(err instanceof NoAnswerError && query ? "Search needs a connection." : err instanceof Error ? err.message : String(err));
      }
    }, query ? SEARCH_DELAY_MS : 0);
    return () => {
      window.clearTimeout(timer);
      controller.abort();
    };
  }, [query]);

  return (
    <>
      <InputGroup className="mx-3 h-11 w-auto rounded-full pl-1.5">
        <InputGroupAddon><SearchIcon /></InputGroupAddon>
        <InputGroupInput
          type="search"
          aria-label="Search threads"
          placeholder="Search threads"
          className="text-[15px]"
          value={search}
          onChange={(event) => setSearch(event.target.value)}
        />
      </InputGroup>
      <div className="h-[min(24rem,45dvh)] overflow-y-auto overscroll-contain" aria-live="polite">
        {threads === null ? <p className="flex items-center gap-2 px-3 py-3 text-muted-foreground"><Spinner /> Loading threads</p> : null}
        {problem ? <p className="px-3 py-3 text-destructive">{problem}</p> : null}
        {threads?.length === 0 && !problem ? <p className="px-3 py-3 text-muted-foreground">{query ? "No threads match this search." : "There are no threads yet."}</p> : null}
        <ul>
          {threads?.map((thread) => (
            <li key={thread.id}>
              <button
                type="button"
                className="flex min-h-11 w-full items-baseline gap-4 rounded-xl px-3 py-2.5 text-left outline-none hover:bg-secondary/60 focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-inset"
                onClick={() => onPick(thread.id)}
              >
                <span className="line-clamp-2 min-w-0 flex-1 text-[15px] leading-5 break-words">{thread.title}</span>
                <span className="font-mono text-[11.5px] whitespace-nowrap text-muted-foreground">{shortRelativeTime(thread.updated_at, now)}</span>
              </button>
            </li>
          ))}
        </ul>
      </div>
    </>
  );
}
