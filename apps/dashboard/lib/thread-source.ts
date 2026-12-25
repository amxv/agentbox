/** The places a post can come from that the board shows as an icon. */
export type ThreadSource = "dashboard" | "claude" | "chatgpt" | "cli";

const SOURCES: Record<string, ThreadSource> = {
  "web dashboard": "dashboard",
  claude: "claude",
  chatgpt: "chatgpt",
  "local cli": "cli",
  cli: "cli"
};

/**
 * Tells the source of a thread from the name of the credential that made it,
 * the only thing the API gives. Only the exact names Agentbox itself hands out
 * count: "Claude Code", or a key someone named "homebox", say more than an icon.
 */
export function threadSource(actorName?: string): ThreadSource | undefined {
  const name = actorName?.trim().toLowerCase() ?? "";
  return Object.hasOwn(SOURCES, name) ? SOURCES[name] : undefined;
}
