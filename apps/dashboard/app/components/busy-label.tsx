import type { ReactNode } from "react";
import { Spinner } from "@/components/ui/spinner";
import { cn } from "@/lib/utils";

/**
 * A control's label that turns into a spinner while work is in progress.
 * The label keeps its space (hidden, not removed) so the control never
 * changes size, and the spinner announces the busy state to screen readers.
 */
export function BusyLabel({ busy, children, className }: { busy: boolean; children: ReactNode; className?: string }) {
  return (
    <span className={cn("relative inline-grid place-items-center gap-[inherit]", className)}>
      <span className={cn("col-start-1 row-start-1 inline-flex items-center gap-[inherit]", busy && "invisible")} aria-hidden={busy || undefined}>
        {children}
      </span>
      {busy ? <Spinner className="col-start-1 row-start-1" /> : null}
    </span>
  );
}
