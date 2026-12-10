"use client";

import { CheckIcon, CopyIcon } from "lucide-react";
import { useState, type ReactNode } from "react";
import { Button } from "@/components/ui/button";

export function CopyButton({
  value,
  label = "Copy",
  size = "icon-sm",
  icon
}: {
  value: string;
  label?: string;
  size?: "icon-xs" | "icon-sm" | "icon";
  /** Shown instead of the copy glyph, for example to tell an ID apart from body text. */
  icon?: ReactNode;
}) {
  const [copied, setCopied] = useState(false);

  async function handleClick() {
    try {
      await navigator.clipboard.writeText(value);
      setCopied(true);
      window.setTimeout(() => setCopied(false), 1400);
    } catch {
      setCopied(false);
    }
  }

  return (
    <Button
      aria-label={copied ? "Copied" : label}
      title={copied ? "Copied" : label}
      type="button"
      variant="ghost"
      size={size}
      onClick={handleClick}
    >
      {copied ? <CheckIcon /> : icon ?? <CopyIcon />}
    </Button>
  );
}
