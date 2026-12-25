import { afterAll, beforeAll, describe, expect, test } from "bun:test";
import { execFileSync, spawn } from "node:child_process";
import { mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { once } from "node:events";

let backend;
let fixture;
let route;
let restoreRoute;
let threadRoute;
let temporaryDirectory;

async function readFixture(stream) {
  return new Promise((resolve, reject) => {
    let buffered = "";
    const onError = (error) => {
      stream.off("data", onData);
      reject(error);
    };
    const onData = (chunk) => {
      buffered += chunk.toString();
      const newline = buffered.indexOf("\n");
      if (newline === -1) return;
      stream.off("data", onData);
      stream.off("error", onError);
      const line = buffered.slice(0, newline).trim();
      if (!line) {
        reject(new Error("Visibility backend published an empty fixture."));
        return;
      }
      try {
        resolve(JSON.parse(line));
      } catch (error) {
        reject(error);
      }
    };
    stream.on("data", onData);
    stream.once("error", onError);
  });
}

function request(method, body, threadID = fixture.thread_id, extraHeaders = {}) {
  return new Request(`https://dashboard.example/api/threads/${encodeURIComponent(threadID)}/visibility`, {
    method,
    headers: {
      authorization: `Bearer ${fixture.api_key}`,
      ...(body === undefined ? {} : { "content-type": "application/json" }),
      ...extraHeaders
    },
    body: body === undefined ? undefined : JSON.stringify(body)
  });
}

async function patch(body, threadID) {
  return route.PATCH(request("PATCH", body, threadID), {
    params: Promise.resolve({ threadId: threadID ?? fixture.thread_id })
  });
}

beforeAll(async () => {
  temporaryDirectory = mkdtempSync(join(tmpdir(), "agentbox-visibility-proxy-"));
  const executable = join(temporaryDirectory, "visibility-backend");
  execFileSync("go", ["build", "-o", executable, "./tests/integration/dashboard-backend/fixture"], {
    cwd: process.cwd(),
    stdio: "inherit"
  });
  backend = spawn(executable, [], { cwd: process.cwd(), stdio: ["ignore", "pipe", "inherit"] });
  fixture = await readFixture(backend.stdout);
  process.env.AGENTBOX_BACKEND_URL = fixture.backend_url;
  route = await import("../../../apps/dashboard/app/api/threads/[threadId]/visibility/route.ts");
  threadRoute = await import("../../../apps/dashboard/app/api/threads/[threadId]/route.ts");
  restoreRoute = await import("../../../apps/dashboard/app/api/threads/[threadId]/restore/route.ts");
}, 60_000);

afterAll(async () => {
  if (backend && backend.exitCode === null) {
    backend.kill("SIGTERM");
    await once(backend, "close");
  }
  if (temporaryDirectory) rmSync(temporaryDirectory, { recursive: true, force: true });
}, 10_000);

describe("dashboard-origin visibility proxy", () => {
  test("exports GET and PATCH, but no obsolete PUT", () => {
    expect(typeof route.GET).toBe("function");
    expect(typeof route.PATCH).toBe("function");
    expect(route.PUT).toBeUndefined();
  });

  test("overwrites client-supplied forwarding headers", async () => {
    const read = await route.GET(request("GET", undefined, fixture.thread_id, {
      forwarded: "host=evil.example;proto=http",
      "x-forwarded-host": "evil.example",
      "x-forwarded-proto": "http",
      "x-forwarded-port": "80"
    }), { params: Promise.resolve({ threadId: fixture.thread_id }) });
    expect(read.status).toBe(200);
  });

  test("PATCH reaches the canonical Go visibility handler", async () => {
    const publish = await patch({ add_teams: [fixture.team_a], public: true });
    expect(publish.status).toBe(200);
    const published = await publish.json();
    expect(published.visibility.shared_teams.map((team) => team.id)).toEqual([fixture.team_a]);
    expect(published.visibility.public).toBe(true);
    expect(published.visibility.public_url).toStartWith("https://dashboard.example/share/");
    expect(published.visibility.public_markdown_url).toBe(`${published.visibility.public_url}.md`);
    const firstPublicURL = published.visibility.public_url;

    const replaceTeam = await patch({ add_teams: [fixture.team_b], remove_teams: [fixture.team_a] });
    expect(replaceTeam.status).toBe(200);
    const replaced = await replaceTeam.json();
    expect(replaced.visibility.shared_teams.map((team) => team.id)).toEqual([fixture.team_b]);
    expect(replaced.visibility.public_url).toBe(firstPublicURL);

    const regenerate = await patch({ regenerate_public_link: true });
    expect(regenerate.status).toBe(200);
    const regenerated = await regenerate.json();
    expect(regenerated.visibility.public).toBe(true);
    expect(regenerated.visibility.public_url).not.toBe(firstPublicURL);

    const makePrivate = await patch({ remove_teams: [fixture.team_b], public: false });
    expect(makePrivate.status).toBe(200);
    const privateState = await makePrivate.json();
    expect(privateState.visibility.shared_teams).toEqual([]);
    expect(privateState.visibility.public).toBe(false);
    expect(privateState.visibility.public_url).toBeUndefined();
  });

  test("normal Go errors propagate without a second contract", async () => {
    const unavailableTeam = await patch({ add_teams: ["team_not_available"] });
    expect(unavailableTeam.status).toBe(400);
    expect(await unavailableTeam.json()).toMatchObject({ code: "TEAM_NOT_AVAILABLE" });

    const missingThread = await patch({ public: true }, "thr_missing");
    expect(missingThread.status).toBe(404);
    expect(await missingThread.json()).toMatchObject({ code: "THREAD_NOT_FOUND" });

    const read = await route.GET(request("GET"), { params: Promise.resolve({ threadId: fixture.thread_id }) });
    expect(read.status).toBe(200);
    expect(await read.json()).toMatchObject({ visibility: { public: false, shared_teams: [] } });
  });
});

test("the thread route passes on renaming, deleting and restoring", async () => {
  const context = { params: Promise.resolve({ threadId: fixture.thread_id }) };

  const renamed = await threadRoute.PATCH(request("PATCH", { title: "Renamed" }), context);
  expect(renamed.status).toBe(200);
  expect(await renamed.json()).toMatchObject({ thread: { id: fixture.thread_id, title: "Renamed" } });

  expect((await threadRoute.DELETE(request("DELETE"), context)).status).toBe(200);
  expect((await threadRoute.GET(request("GET"), context)).status).toBe(404);

  expect((await restoreRoute.POST(request("POST"), context)).status).toBe(200);
  const read = await threadRoute.GET(request("GET"), context);
  expect(await read.json()).toMatchObject({ thread: { title: "Renamed" } });
});
