import { proxyToGoBackend } from "../../../api/_proxy/proxy";

export const runtime = "nodejs";

/** Text previews are read whole into the reader; larger files are for download. */
const MAX_PREVIEW_BYTES = 4 * 1024 * 1024;
const STORAGE_TIMEOUT_MS = 20_000;

type Params = { params: Promise<{ assetId: string }> };

function previewError(status: number, error: string) {
  return Response.json({ error }, { status, headers: { "cache-control": "no-store" } });
}

/**
 * Returns a text attachment's contents from the dashboard's own origin.
 *
 * The browser cannot read signed storage URLs cross-origin unless the bucket's
 * CORS rules list the exact dashboard origin, which breaks previews on
 * localhost, preview deployments, and self-hosted domains. The backend still
 * authorizes the request and issues the signed URL; only the read happens here.
 *
 * It lives outside /api because the deployment rewrites /api/* to the Go
 * backend before dynamic dashboard routes are matched.
 */
export async function GET(request: Request, { params }: Params) {
  const { assetId } = await params;
  const signed = await proxyToGoBackend({ path: `/api/assets/${encodeURIComponent(assetId)}/preview-url`, request });
  if (!signed.ok) return signed;

  const data = await signed.json().catch(() => null) as { available?: boolean; preview_url?: string; unavailable_reason?: string } | null;
  if (data?.available === false) return previewError(410, data.unavailable_reason || "Attachment unavailable");
  let storageURL: URL;
  try {
    storageURL = new URL(data?.preview_url ?? "");
  } catch {
    return previewError(502, "The attachment preview URL was not returned.");
  }
  if (storageURL.protocol !== "https:" && storageURL.protocol !== "http:") {
    return previewError(502, "The attachment preview URL is not an HTTP URL.");
  }

  let upstream: Response;
  try {
    upstream = await fetch(storageURL, { cache: "no-store", signal: AbortSignal.any([request.signal, AbortSignal.timeout(STORAGE_TIMEOUT_MS)]) });
  } catch {
    return previewError(504, "Attachment storage did not respond in time.");
  }
  if (!upstream.ok || !upstream.body) return previewError(502, `Attachment storage answered HTTP ${upstream.status}.`);
  if (Number(upstream.headers.get("content-length") ?? 0) > MAX_PREVIEW_BYTES) {
    await upstream.body.cancel();
    return previewError(413, "This attachment is too large to preview. Download it instead.");
  }

  const reader = upstream.body.getReader();
  const chunks: Uint8Array[] = [];
  let size = 0;
  for (;;) {
    const { done, value } = await reader.read();
    if (done) break;
    size += value.byteLength;
    if (size > MAX_PREVIEW_BYTES) {
      await reader.cancel();
      return previewError(413, "This attachment is too large to preview. Download it instead.");
    }
    chunks.push(value);
  }

  return new Response(Buffer.concat(chunks), {
    headers: {
      "content-type": "text/plain; charset=utf-8",
      "cache-control": "private, no-store",
      "x-content-type-options": "nosniff"
    }
  });
}
