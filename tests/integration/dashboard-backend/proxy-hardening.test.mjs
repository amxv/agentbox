import { afterAll, beforeAll, describe, expect, test } from "bun:test";
import { createServer } from "node:http";
import { once } from "node:events";

let server;
let proxy;
const seen = [];

beforeAll(async () => {
  server = createServer((req, res) => {
    let body = "";
    req.on("data", (chunk) => { body += chunk; });
    req.on("end", () => {
      seen.push({ url: req.url, headers: req.headers, body });
      if (req.url.startsWith("/api/slow")) return; // never answers
      res.writeHead(200, { "content-type": "application/json", connection: "keep-alive", "keep-alive": "timeout=5" });
      res.end(JSON.stringify({ ok: true, body }));
    });
  });
  server.listen(0, "127.0.0.1");
  await once(server, "listening");
  process.env.AGENTBOX_BACKEND_URL = `http://127.0.0.1:${server.address().port}`;
  proxy = await import("../../../apps/dashboard/app/api/_proxy/proxy.ts");
});

afterAll(() => {
  server.closeAllConnections();
  server.close();
});

function request(path, init = {}) {
  return new Request(`https://dashboard.example${path}`, init);
}

describe("dashboard proxy hardening", () => {
  test("drops hop-by-hop headers in both directions and marks the hop", async () => {
    const incoming = request("/api/echo", {
      method: "POST",
      headers: {
        "content-type": "application/json",
        connection: "keep-alive, x-hop-only",
        "keep-alive": "timeout=5",
        "x-hop-only": "1",
        te: "trailers",
        upgrade: "websocket",
        "x-kept": "yes"
      },
      body: JSON.stringify({ hello: "world" })
    });
    const response = await proxy.proxyToGoBackend({ path: "/api/echo", request: incoming });
    expect(response.status).toBe(200);
    expect(await response.json()).toEqual({ ok: true, body: JSON.stringify({ hello: "world" }) });
    expect(response.headers.get("connection")).toBeNull();
    expect(response.headers.get("keep-alive")).toBeNull();

    const upstream = seen.at(-1).headers;
    for (const name of ["keep-alive", "x-hop-only", "te", "upgrade"]) expect(upstream[name]).toBeUndefined();
    expect(upstream.connection === undefined || upstream.connection === "keep-alive" || upstream.connection === "close").toBe(true);
    expect(upstream["x-kept"]).toBe("yes");
    expect(upstream[proxy.PROXY_HOP_HEADER]).toBe("1");
    expect(upstream["x-forwarded-host"]).toBe("dashboard.example");
  });

  test("forwards a streamed request body without a transfer-encoding error", async () => {
    const body = new ReadableStream({
      start(controller) {
        controller.enqueue(new TextEncoder().encode('{"chunked":'));
        controller.enqueue(new TextEncoder().encode("true}"));
        controller.close();
      }
    });
    const incoming = request("/api/echo", {
      method: "POST",
      headers: { "content-type": "application/json", "transfer-encoding": "chunked" },
      body,
      duplex: "half"
    });
    const response = await proxy.proxyToGoBackend({ path: "/api/echo", request: incoming });
    expect(response.status).toBe(200);
    expect((await response.json()).body).toBe('{"chunked":true}');
  });

  test("refuses a request that already passed through a dashboard proxy", async () => {
    const before = seen.length;
    const response = await proxy.proxyToGoBackend({
      path: "/api/echo",
      request: request("/api/echo", { headers: { [proxy.PROXY_HOP_HEADER]: "1" } })
    });
    expect(response.status).toBe(508);
    expect((await response.json()).error).toContain("Go backend");
    expect(seen.length).toBe(before);
  });

  test("answers 504 when the backend does not start responding in time", async () => {
    const started = performance.now();
    const response = await proxy.proxyToGoBackend({ path: "/api/slow", request: request("/api/slow"), headersTimeoutMs: 200 });
    expect(response.status).toBe(504);
    expect(performance.now() - started).toBeLessThan(5_000);
  });
});
