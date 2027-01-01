import { ChevronRightIcon, KeyRoundIcon, PlugZapIcon, SquareTerminalIcon } from "lucide-react";
import { cn } from "@/lib/utils";

/** The ways in. The first two sign in through the browser, and the last one holds a key. */
export type Way = "mcp" | "cli" | "key";

const WAYS = [
  { way: "mcp", icon: PlugZapIcon, name: "MCP", hint: "ChatGPT, Claude, Grok, Gemini, Codex and other assistants" },
  { way: "cli", icon: SquareTerminalIcon, name: "Agentbox CLI", hint: "Coding agents in your terminal" },
  { way: "key", icon: KeyRoundIcon, name: "API key", hint: "Raycast and scripts" }
] as const;

export function AddPanel({ wide = false, onChoose }: {
  /** Side by side, for when there is no list beside it yet. */
  wide?: boolean;
  onChoose: (way: Way) => void;
}) {
  return (
    <ul className={cn("grid grid-cols-[minmax(0,1fr)] gap-2.5", wide && "sm:grid-cols-3")}>
      {WAYS.map(({ way, icon: Icon, name, hint }) => (
        <li key={way}>
          <button
            type="button"
            className={cn(
              "flex h-full w-full items-center gap-3.5 rounded-[14px] bg-card p-4 text-left ring-1 ring-border outline-none transition-[box-shadow] duration-150 hover:ring-line-strong focus-visible:ring-2 focus-visible:ring-ring",
              wide && "sm:p-5"
            )}
            onClick={() => onChoose(way)}
          >
            <span className="flex size-9 shrink-0 items-center justify-center rounded-[10px] bg-secondary" aria-hidden="true"><Icon className="size-[1.15rem]" /></span>
            <span className="flex min-w-0 flex-1 flex-col gap-0.5">
              <span className="text-[15px] leading-5 font-medium">{name}</span>
              <span className="text-[13px] leading-5 text-muted-foreground">{hint}</span>
            </span>
            <ChevronRightIcon className="size-4 shrink-0 text-faint" aria-hidden="true" />
          </button>
        </li>
      ))}
    </ul>
  );
}
