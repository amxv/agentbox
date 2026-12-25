import type { ReactNode } from "react";
import { AppWindowIcon, SquareTerminalIcon } from "lucide-react";
import type { ThreadSource } from "@/lib/thread-source";
import { cn } from "@/lib/utils";

/** A small icon that stands in for a word. The word is still announced, and shown on hover. */
export function NamedIcon({ name, className, children }: { name: string; className?: string; children: ReactNode }) {
  return (
    <span role="img" aria-label={name} title={name} className={cn("inline-flex shrink-0 [&>svg]:size-3.5", className)}>
      {children}
    </span>
  );
}

/** A brand mark in the color of the text around it. */
function BrandMark({ src }: { src: string }) {
  return <span className="size-3.5 bg-current [mask-position:center] [mask-repeat:no-repeat] [mask-size:contain]" style={{ maskImage: `url(${src})` }} />;
}

export function ThreadSourceIcon({ source }: { source: ThreadSource }) {
  switch (source) {
    case "dashboard": return <NamedIcon name="Web dashboard"><AppWindowIcon /></NamedIcon>;
    case "claude": return <NamedIcon name="Claude"><BrandMark src="/brands/claude.svg" /></NamedIcon>;
    case "chatgpt": return <NamedIcon name="ChatGPT"><BrandMark src="/brands/openai.svg" /></NamedIcon>;
    case "cli": return <NamedIcon name="CLI"><SquareTerminalIcon /></NamedIcon>;
  }
}
