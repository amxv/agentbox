"use client";

import { CloudOffIcon } from "lucide-react";
import type { ReactNode } from "react";
import { Empty, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle } from "@/components/ui/empty";

function formatDate(value: number) {
  return new Date(value).toLocaleString(undefined, {
    dateStyle: "medium",
    timeStyle: "short"
  });
}

/** Says that what is on screen was saved earlier, and when. */
export function SavedCopyNotice({ savedAt }: { savedAt: number }) {
  return (
    <p className="flex items-center gap-2.5 rounded-xl border bg-secondary/40 px-3.5 py-2.5 text-[13.5px] leading-5" role="status" data-saved-copy>
      <CloudOffIcon className="size-4 shrink-0 text-muted-foreground" aria-hidden="true" />
      <span>No connection. This copy was saved <time dateTime={new Date(savedAt).toISOString()}>{formatDate(savedAt)}</time>.</span>
    </p>
  );
}

/** Stands in for a screen that has no saved copy. */
export function NeedsConnection({ children }: { children: ReactNode }) {
  return (
    <Empty className="border py-16" role="status">
      <EmptyHeader>
        <EmptyMedia variant="icon"><CloudOffIcon /></EmptyMedia>
        <EmptyTitle>No connection</EmptyTitle>
        <EmptyDescription>{children}</EmptyDescription>
      </EmptyHeader>
    </Empty>
  );
}
