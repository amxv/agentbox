"use client";

import { AlignLeftIcon, CheckIcon, Code2Icon, CopyIcon, EllipsisIcon, EyeIcon, HashIcon, WandSparklesIcon, XIcon } from "lucide-react";
import { useState } from "react";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger
} from "@/components/ui/dropdown-menu";

/** Everything that can be done with one post, apart from its attachments. */
export function MessageMenu({
  position,
  messageId,
  body,
  asMarkdown,
  onAsMarkdownChange,
  showRaw,
  onShowRawChange
}: {
  position: number;
  messageId: string;
  body: string;
  /** Whether a plain-text post is shown as Markdown. Left out for posts that are Markdown already. */
  asMarkdown?: boolean;
  onAsMarkdownChange: (enabled: boolean) => void;
  /** Whether the source is shown. Left out for posts with no rendered form. */
  showRaw?: boolean;
  onShowRawChange: (enabled: boolean) => void;
}) {
  const [result, setResult] = useState<"Copied" | "Could not copy" | null>(null);

  async function copy(value: string) {
    try {
      await navigator.clipboard.writeText(value);
      setResult("Copied");
    } catch {
      setResult("Could not copy");
    }
    window.setTimeout(() => setResult(null), 1600);
  }

  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        render={<Button type="button" size="icon-sm" variant="ghost" aria-label={`Post ${position} options`} title="Post options" />}
      >
        {result === "Copied" ? <CheckIcon /> : result ? <XIcon /> : <EllipsisIcon />}
      </DropdownMenuTrigger>
      <span className="sr-only" role="status">{result}</span>
      <DropdownMenuContent align="end" className="w-60">
        {body.trim() ? (
          <DropdownMenuItem onClick={() => void copy(body)}><CopyIcon />Copy text</DropdownMenuItem>
        ) : null}
        {showRaw !== undefined ? (
          <DropdownMenuItem onClick={() => onShowRawChange(!showRaw)}>
            {showRaw ? <EyeIcon /> : <Code2Icon />}
            {showRaw ? "Show formatted" : "Show raw Markdown"}
          </DropdownMenuItem>
        ) : null}
        {asMarkdown !== undefined ? (
          <DropdownMenuItem onClick={() => onAsMarkdownChange(!asMarkdown)}>
            {asMarkdown ? <AlignLeftIcon /> : <WandSparklesIcon />}
            {asMarkdown ? "Show original plain text" : "View as Markdown"}
          </DropdownMenuItem>
        ) : null}
        <DropdownMenuItem onClick={() => void copy(messageId)}><HashIcon />Copy message ID</DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
