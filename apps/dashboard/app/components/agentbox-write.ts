type UploadIntent = {
  upload_id: string;
  sha256: string;
  upload_url: string;
  required_headers?: Record<string, string>;
};

type UploadIntentResponse = {
  uploads?: UploadIntent[];
};

/** A finished upload, ready to be attached to a post. */
export type UploadedAsset = { upload_id: string };

/** A write that Agentbox refused. The code tells apart the failures that a retry has to treat differently. */
export class WriteError extends Error {
  constructor(message: string, readonly code?: string) {
    super(message);
  }
}

async function send(url: string, init: RequestInit) {
  try {
    return await fetch(url, init);
  } catch {
    // The browser's own text for this is "Failed to fetch" or "Load failed".
    throw new WriteError("Agentbox could not be reached. Check your connection and try again.");
  }
}

async function postJSON<T>(url: string, body: unknown, idempotencyKey?: string): Promise<T> {
  const response = await send(url, {
    method: "POST",
    headers: { "content-type": "application/json", ...(idempotencyKey ? { "idempotency-key": idempotencyKey } : {}) },
    body: JSON.stringify(body)
  });
  const data = await response.json().catch(() => null) as (T & { error?: string; code?: string }) | null;
  if (!response.ok || !data) throw new WriteError(data?.error ?? `HTTP ${response.status}`, data?.code);
  return data;
}

export async function createDashboardThread(title: string, idempotencyKey: string) {
  const { thread } = await postJSON<{ thread?: { id: string } }>("/api/threads", { title }, idempotencyKey);
  if (!thread?.id) throw new WriteError("Agentbox did not return the new thread.");
  return thread;
}

export async function uploadDashboardFiles(threadId: string, files: File[]): Promise<UploadedAsset[]> {
  if (files.length === 0) return [];
  const fileMetadata = await Promise.all(files.map(async (file) => ({
    file_name: file.name,
    mime_type: file.type || null,
    size_bytes: file.size,
    sha256: await sha256Hex(file)
  })));
  const { uploads = [] } = await postJSON<UploadIntentResponse>(`/api/threads/${encodeURIComponent(threadId)}/uploads`, { files: fileMetadata });
  if (uploads.length !== files.length) throw new WriteError("Upload preparation returned the wrong number of files.");
  uploads.forEach((upload, index) => {
    if (upload.sha256 !== fileMetadata[index].sha256) throw new WriteError("Upload preparation changed the file checksum.");
  });

  for (const [index, upload] of uploads.entries()) {
    const response = await send(upload.upload_url, {
      method: "PUT",
      headers: upload.required_headers ?? {},
      body: files[index]
    });
    if (!response.ok) throw new WriteError(`${files[index].name} could not be uploaded (HTTP ${response.status}).`);
  }

  return uploads.map((upload) => ({ upload_id: upload.upload_id }));
}

async function sha256Hex(file: File) {
  const digest = await crypto.subtle.digest("SHA-256", await file.arrayBuffer());
  return Array.from(new Uint8Array(digest), (value) => value.toString(16).padStart(2, "0")).join("");
}

export async function postDashboardMessage(threadId: string, body: string, uploadedAssets: UploadedAsset[], idempotencyKey: string) {
  const { message } = await postJSON<{ message?: { id: string } }>(
    `/api/threads/${encodeURIComponent(threadId)}/messages`,
    { body, uploaded_assets: uploadedAssets },
    idempotencyKey
  );
  if (!message?.id) throw new WriteError("Agentbox did not return the new post.");
  return message;
}
