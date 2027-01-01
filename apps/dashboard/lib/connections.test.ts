import assert from "node:assert/strict";
import test from "node:test";
import { sortConnections, type Credential, type Grant } from "./connections";

const grant = (over: Partial<Grant>): Grant => ({ id: "oag_1", client_id: "dcr_1", client_name: "Gemini", created_at: "2026-12-01T00:00:00Z", ...over });
const key = (over: Partial<Credential>): Credential => ({ id: "key_1", name: "ci", purpose: "custom", created_at: "2026-12-01T00:00:00Z", ...over });
const agentOf = (grants: Grant[], keys: Credential[] = []) => sortConnections(grants, keys).active[0].agent;

test("an agent is listed as connected while it has access, however it got it", () => {
  const signIns = [
    grant({ id: "g1", client_id: "https://chatgpt.com/oauth/client.json", client_name: "ChatGPT" }),
    grant({ id: "g2", client_id: "https://claude.ai/oauth/mcp-oauth-client-metadata", client_name: "Claude" }),
    grant({ id: "g3", client_id: "https://claude.ai/oauth/claude-code-client-metadata", client_name: "Claude Code" }),
    grant({ id: "g4", client_id: "https://chatgpt.com/oauth/codex/client.json", client_name: "Codex" })
  ];
  // `agentbox login` and `agentbox raycast-key` make these without the help of this page.
  const cliLogin = key({ id: "k1", name: "cli-studio", purpose: "local" });
  const raycastKey = key({ id: "k2", name: "MacBook Air", purpose: "raycast" });
  const connected = (grants: Grant[], keys: Credential[]) => sortConnections(grants, keys).active.map(({ agent }) => agent).sort();

  assert.deepEqual(connected([], [cliLogin]), ["cli"]);
  assert.deepEqual(connected([], [raycastKey]), ["raycast"]);
  assert.deepEqual(connected(signIns, [cliLogin, raycastKey]), ["chatgpt", "claude", "claude-code", "cli", "codex", "raycast"]);

  const ended = { revoked_at: "2026-12-30T00:00:00Z" };
  assert.deepEqual(connected([], [{ ...cliLogin, ...ended }, { ...raycastKey, ...ended }]), []);
  assert.deepEqual(connected([], [{ ...cliLogin, ...ended }, key({ id: "k3", name: "Local CLI", purpose: "local" })]), ["cli"]);
});

test("apps and keys share one list, latest use first", () => {
  const { active } = sortConnections(
    [grant({ id: "app", last_used_at: "2026-12-20T00:00:00Z" })],
    [key({ id: "never-used", created_at: "2026-12-10T00:00:00Z" }), key({ id: "busy", last_used_at: "2026-12-25T00:00:00Z" })]
  );
  assert.deepEqual(active.map(({ id }) => id), ["busy", "app", "never-used"]);
});

test("a revoked key has no access, and leaves the list", () => {
  const { active, revoked } = sortConnections([], [key({ id: "on" }), key({ id: "off", revoked_at: "2026-12-02T00:00:00Z" })]);
  assert.deepEqual([active.map(({ id }) => id), revoked.map(({ id }) => id)], [["on"], ["off"]]);
});

test("the client ID decides what an app is, not the name it gives itself", () => {
  assert.equal(agentOf([grant({ client_id: "https://chatgpt.com/oauth/client.json", client_name: "ChatGPT" })]), "chatgpt");
  assert.equal(agentOf([grant({ client_id: "dcr_evil", client_name: "ChatGPT" })]), "other-app");
});

test("a new name never changes what a connection is", () => {
  const { active } = sortConnections(
    [grant({ client_id: "https://chatgpt.com/oauth/client.json", client_name: "ChatGPT", label: "Claude" })],
    [key({ name: "ChatGPT", original_name: "MacBook Air", purpose: "raycast" })]
  );
  assert.deepEqual(active.map(({ name, originalName, agent }) => [name, originalName, agent]), [["Claude", "ChatGPT", "chatgpt"], ["ChatGPT", "MacBook Air", "raycast"]]);
});

test("a coding agent that registered itself is still recognized", () => {
  assert.equal(agentOf([grant({ client_name: "Claude Code (agentbox)" })]), "claude-code");
  assert.equal(agentOf([grant({ client_name: "Codex" })]), "codex");
});

test("the purpose of a key decides what it is, whatever it is called", () => {
  assert.equal(agentOf([], [key({ name: "MacBook Air", purpose: "raycast" })]), "raycast");
  assert.equal(agentOf([], [key({ name: "cli-studio", purpose: "local" })]), "cli");
  assert.equal(agentOf([], [key({ name: "Raycast", purpose: "custom" })]), "other-key");
});

test("a key tells when it was rotated, and only then", () => {
  const rotatedAt = (updated_at: string) => sortConnections([], [key({ updated_at })]).active[0].rotatedAt;
  assert.equal(rotatedAt("2026-12-01T00:00:00Z"), undefined);
  assert.equal(rotatedAt("2026-12-09T00:00:00Z"), "2026-12-09T00:00:00Z");
});
