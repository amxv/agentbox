/** One thing that can act for the signed-in user: an app they approved, or an API key. */
export type Connection = {
  id: string;
  /** Apps sign in through the browser and hold no secret. Everything else holds a key. */
  via: "sign-in" | "key";
  /** What the user calls it. */
  name: string;
  /** What it was called before the user renamed it. For an app this is its real name. */
  originalName?: string;
  agent: ConnectionAgent;
  connectedAt: string;
  lastUsedAt: string | null;
  /** When an app has to be approved again, unless it is used before then. */
  expiresAt?: string;
  revokedAt?: string;
  /** What the secret of a key starts with, and when it was last replaced. */
  keyMasked?: string;
  rotatedAt?: string;
  scopes: string[];
  clientId?: string;
};

/** What a connection is, as far as Agentbox can tell. It decides the icon and the words beside the name. */
export type ConnectionAgent = "chatgpt" | "claude" | "claude-code" | "codex" | "cli" | "raycast" | "other-app" | "other-key";

/** A row of GET /api/oauth/grants. */
export type Grant = {
  id: string;
  client_id: string;
  client_name: string;
  label?: string;
  scopes?: string[] | null;
  created_at: string;
  expires_at?: string;
  last_used_at?: string | null;
};

/** A row of GET /api/keys. */
export type Credential = {
  id: string;
  name: string;
  original_name?: string;
  purpose: string;
  key_masked?: string;
  token_prefix?: string;
  scopes?: string[] | null;
  created_at: string;
  updated_at?: string;
  last_used_at?: string | null;
  revoked_at?: string | null;
};

/** Client IDs the backend pins, in internal/agentbox/oauth/clients.go. */
const PINNED_CLIENTS: Record<string, ConnectionAgent> = {
  "https://chatgpt.com/oauth/client.json": "chatgpt",
  "https://claude.ai/oauth/mcp-oauth-client-metadata": "claude",
  "https://claude.ai/oauth/claude-code-client-metadata": "claude-code",
  "https://chatgpt.com/oauth/codex/client.json": "codex"
};

/**
 * Coding agents that register themselves get a client ID of their own, so only
 * their name tells what they are. ChatGPT and Claude never do that here, so an
 * app that only calls itself by their name does not get their icon.
 */
function grantAgent(grant: Grant): ConnectionAgent {
  if (Object.hasOwn(PINNED_CLIENTS, grant.client_id)) return PINNED_CLIENTS[grant.client_id];
  if (/^claude code\b/i.test(grant.client_name)) return "claude-code";
  if (/^codex\b/i.test(grant.client_name)) return "codex";
  return "other-app";
}

function credentialAgent(credential: Credential): ConnectionAgent {
  switch (credential.purpose) {
    case "raycast":
    case "chatgpt":
    case "claude": return credential.purpose;
    // `agentbox login` makes these.
    case "local": return "cli";
    default: return "other-key";
  }
}

function fromGrant(grant: Grant): Connection {
  return {
    id: grant.id,
    via: "sign-in",
    name: grant.label ?? grant.client_name,
    originalName: grant.label ? grant.client_name : undefined,
    agent: grantAgent(grant),
    connectedAt: grant.created_at,
    lastUsedAt: grant.last_used_at ?? null,
    expiresAt: grant.expires_at,
    scopes: grant.scopes ?? [],
    clientId: grant.client_id
  };
}

function fromCredential(credential: Credential): Connection {
  return {
    id: credential.id,
    via: "key",
    name: credential.name,
    originalName: credential.original_name,
    agent: credentialAgent(credential),
    connectedAt: credential.created_at,
    lastUsedAt: credential.last_used_at ?? null,
    revokedAt: credential.revoked_at ?? undefined,
    keyMasked: credential.key_masked || credential.token_prefix,
    rotatedAt: !credential.revoked_at && credential.updated_at && Date.parse(credential.updated_at) - Date.parse(credential.created_at) > 1000
      ? credential.updated_at
      : undefined,
    scopes: credential.scopes ?? []
  };
}

/** Puts everything with access in one list, latest use first, and what lost it in another. */
export function sortConnections(grants: Grant[], credentials: Credential[]) {
  const all = [...grants.map(fromGrant), ...credentials.map(fromCredential)];
  const latest = (connection: Connection) => Math.max(Date.parse(connection.connectedAt), connection.lastUsedAt ? Date.parse(connection.lastUsedAt) : 0);
  return {
    active: all.filter((connection) => !connection.revokedAt).sort((a, b) => latest(b) - latest(a)),
    revoked: all.filter((connection) => connection.revokedAt).sort((a, b) => Date.parse(b.revokedAt!) - Date.parse(a.revokedAt!))
  };
}
