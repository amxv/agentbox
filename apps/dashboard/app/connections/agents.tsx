import type { LucideIcon } from "lucide-react";
import { BotIcon, KeyRoundIcon, SquareTerminalIcon } from "lucide-react";
import { ConnectorLogo, type ConnectorBrand } from "../components/connector-logo";
import type { ConnectionAgent } from "@/lib/connections";
import { cn } from "@/lib/utils";

const ICONS: Record<ConnectionAgent, { brand: ConnectorBrand } | { icon: LucideIcon }> = {
  chatgpt: { brand: "chatgpt" },
  claude: { brand: "claude" },
  "claude-code": { brand: "claude" },
  codex: { brand: "chatgpt" },
  cli: { icon: SquareTerminalIcon },
  raycast: { brand: "raycast" },
  "other-app": { icon: BotIcon },
  "other-key": { icon: KeyRoundIcon }
};

/** What a connection is, in words, for the row below its name. */
export const AGENT_KINDS: Record<ConnectionAgent, string> = {
  chatgpt: "Assistant",
  claude: "Assistant",
  "claude-code": "Coding agent",
  codex: "Coding agent",
  cli: "Agentbox CLI",
  raycast: "Raycast",
  "other-app": "Assistant",
  "other-key": "API key"
};

export function AgentIcon({ agent, className }: { agent: ConnectionAgent; className?: string }) {
  const shown = ICONS[agent];
  return (
    <span className={cn("flex size-9 shrink-0 items-center justify-center rounded-[10px] bg-secondary", className)} aria-hidden="true">
      {"brand" in shown ? <ConnectorLogo brand={shown.brand} className="size-[1.15rem]" /> : <shown.icon className="size-[1.15rem]" />}
    </span>
  );
}
