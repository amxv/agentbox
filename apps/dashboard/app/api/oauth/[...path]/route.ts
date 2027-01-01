import { proxyToGoBackend } from "../../_proxy/proxy";

export const runtime = "nodejs";

type Params = { params: Promise<{ path: string[] }> };

/**
 * The built-in OAuth server (consent page, token, registration, discovery and
 * connected apps) lives in the Go backend. Discovery URLs under /.well-known
 * are rewritten here by next.config.ts.
 */
async function proxy(request: Request, { params }: Params) {
  const { path } = await params;
  return proxyToGoBackend({ path: `/api/oauth/${path.map(encodeURIComponent).join("/")}`, request });
}

export const GET = proxy;
export const HEAD = proxy;
export const POST = proxy;
export const PUT = proxy;
export const DELETE = proxy;
