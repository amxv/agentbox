import { proxyToGoBackend } from "../../_proxy/proxy";

export const runtime = "nodejs";

type Params = { params: Promise<{ threadId: string }> };

async function proxy(request: Request, { params }: Params) {
  const { threadId } = await params;
  return proxyToGoBackend({ path: `/api/threads/${encodeURIComponent(threadId)}`, request });
}

export async function GET(request: Request, context: Params) {
  return proxy(request, context);
}

export async function PATCH(request: Request, context: Params) {
  return proxy(request, context);
}

export async function DELETE(request: Request, context: Params) {
  return proxy(request, context);
}
