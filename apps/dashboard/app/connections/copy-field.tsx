import { Fragment } from "react";
import { CopyButton } from "../components/copy-button";
import { MonoValue } from "../components/panel-shell";
import { cn } from "@/lib/utils";

/** Breaks a command between its words only. Browsers would also break "--flag" after a hyphen. */
function words(value: string) {
  return value.split(" ").map((word, index) => <Fragment key={index}>{index > 0 ? " " : null}<span className="inline-block max-w-full">{word}</span></Fragment>);
}

/** A value to copy, in full, with its button beside it. */
export function CopyField({ value, label, caption, multiline = false, className }: {
  value: string;
  /** Names the value for the copy button. */
  label: string;
  /** Shown above the value. */
  caption?: string;
  multiline?: boolean;
  className?: string;
}) {
  return (
    <div className={cn("flex min-w-0 flex-col gap-1.5", className)}>
      {caption ? <span className="text-[13px] text-muted-foreground">{caption}</span> : null}
      <div className={cn("flex min-w-0 gap-2 rounded-xl border bg-secondary/50 py-1 pr-1 pl-3", multiline ? "items-start" : "items-center")}>
        {multiline ? (
          <pre className="max-h-56 min-w-0 flex-1 overflow-auto py-2 font-mono text-xs leading-relaxed break-words whitespace-pre-wrap" tabIndex={0}>{value}</pre>
        ) : (
          <MonoValue className="flex-1 py-1 break-normal wrap-anywhere text-foreground">{words(value)}</MonoValue>
        )}
        <CopyButton value={value} label={`Copy ${label}`} />
      </div>
    </div>
  );
}
