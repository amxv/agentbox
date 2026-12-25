/** The places a post can come from that are shown as an icon. */
export type ThreadSource = "dashboard" | "claude" | "chatgpt" | "cli";

/** How a post was made, as the API tells it. It is left out for some old ones. */
export type PostedVia = "dashboard" | "raycast" | "api_key" | "assistant";

const SOURCES: Record<string, ThreadSource> = {
  "web dashboard": "dashboard",
  claude: "claude",
  chatgpt: "chatgpt",
  "local cli": "cli",
  cli: "cli"
};

/**
 * Tells the source of a thread from the name it was made under. Only the exact
 * names Agentbox itself hands out count: "Claude Code", or a key someone named
 * "homebox", say more than an icon.
 */
export function threadSource(actorName?: string): ThreadSource | undefined {
  const name = actorName?.trim().toLowerCase() ?? "";
  return Object.hasOwn(SOURCES, name) ? SOURCES[name] : undefined;
}

/**
 * Whether the CLI icon belongs beside a name, because an API key was used.
 * A key that is named after one of the other apps is taken to be that app's.
 */
export function isFromCli(actorName?: string, postedVia?: PostedVia) {
  if (postedVia !== "api_key" || actorName?.trim().toLowerCase() === "raycast") return false;
  const source = threadSource(actorName);
  return source === undefined || source === "cli";
}
