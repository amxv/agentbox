const backendUrl = process.env.AGENTBOX_BACKEND_URL ?? process.env.AGENTBOX_GO_BACKEND_URL;

/**
 * Connection-level headers describe one hop only and must never be forwarded
 * (RFC 9110 section 7.6.1). Forwarding `transfer-encoding` in particular makes
 * Node's fetch reject the request outright.
 */
const HOP_BY_HOP_HEADERS = [
  "connection",
  "keep-alive",
  "proxy-connection",
  "proxy-authenticate",
  "proxy-authorization",
  "te",
  "trailer",
  "transfer-encoding",
  "upgrade"
];

/** Marks a request that already passed through a dashboard proxy. */
export const PROXY_HOP_HEADER = "x-agentbox-dashboard-proxy";

/**
 * How long the backend may take to start responding. Once headers arrive the
 * body streams without a limit, so long-lived responses (MCP streams,
 * downloads) are unaffected. Without this, a stuck upstream holds the
 * function open until the platform kills it.
 */
export const UPSTREAM_HEADERS_TIMEOUT_MS = 25_000;

type ProxyContext = {
  path: string;
  request: Request;
  /** Overrides the header timeout; for tests. */
  headersTimeoutMs?: number;
};

function stripHopByHop(headers: Headers) {
  const named = headers.get("connection")?.split(",").map((name) => name.trim().toLowerCase()).filter(Boolean) ?? [];
  for (const name of [...HOP_BY_HOP_HEADERS, ...named]) headers.delete(name);
}

function proxyError(status: number, error: string) {
  return Response.json({ error }, { status, headers: { "cache-control": "no-store" } });
}

export async function proxyToGoBackend({ path, request, headersTimeoutMs = UPSTREAM_HEADERS_TIMEOUT_MS }: ProxyContext) {
  if (!backendUrl) {
    return proxyError(502, "AGENTBOX_BACKEND_URL or AGENTBOX_GO_BACKEND_URL must be set to route API requests to the Go backend.");
  }

  // A dashboard must proxy straight to the Go backend. Chaining one dashboard
  // into another (for example a local dev server pointed at a deployed
  // dashboard) doubles every hop and has taken production down before.
  if (request.headers.has(PROXY_HOP_HEADER)) {
    return proxyError(508, "AGENTBOX_BACKEND_URL points at an Agentbox dashboard. Point it at the Go backend instead.");
  }

  const incoming = new URL(request.url);
  const target = new URL(path, `${backendUrl.replace(/\/+$/, "")}/`);
  target.search = incoming.search;

  const headers = new Headers(request.headers);
  stripHopByHop(headers);
  headers.delete("host");
  headers.delete("content-length");
  headers.delete("forwarded");
  headers.delete("x-forwarded-host");
  headers.delete("x-forwarded-proto");
  headers.delete("x-forwarded-port");
  headers.set("x-forwarded-host", incoming.host);
  headers.set("x-forwarded-proto", incoming.protocol.replace(/:$/, ""));
  headers.set(PROXY_HOP_HEADER, "1");

  const headersDeadline = new AbortController();
  const timer = setTimeout(() => headersDeadline.abort(), headersTimeoutMs);
  const init: RequestInit & { duplex?: "half" } = {
    method: request.method,
    headers,
    redirect: "manual",
    // A client that disconnects cancels the upstream request too.
    signal: AbortSignal.any([request.signal, headersDeadline.signal])
  };

  if (request.method !== "GET" && request.method !== "HEAD") {
    init.body = request.body;
    init.duplex = "half";
  }

  let response: Response;
  try {
    response = await fetch(target, init);
  } catch (error) {
    if (headersDeadline.signal.aborted) return proxyError(504, "The Agentbox backend did not respond in time.");
    if (request.signal.aborted) return proxyError(499, "The client closed the request.");
    console.error("Agentbox backend request failed", error);
    return proxyError(502, "The Agentbox backend could not be reached.");
  } finally {
    clearTimeout(timer);
  }

  const responseHeaders = new Headers(response.headers);
  stripHopByHop(responseHeaders);
  responseHeaders.delete("content-encoding");
  responseHeaders.delete("content-length");

  return new Response(response.body, {
    status: response.status,
    statusText: response.statusText,
    headers: responseHeaders
  });
}
