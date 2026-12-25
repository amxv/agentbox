"use client";

import { takeEarlyRequest } from "./early-requests";
import { wipeSavedCopies } from "./saved-copies";

/** The request got no answer at all, as opposed to one that says no. */
export class NoAnswerError extends Error {
  constructor() {
    // The browser's own text for this is "Failed to fetch" or "Load failed".
    super("Agentbox could not be reached. Check your connection and try again.");
  }
}

/**
 * `fetch` for a signed-in person's requests. Tells a missing connection apart
 * from other failures, and removes what is saved on the device when the
 * server says that nobody is signed in.
 */
export async function apiFetch(url: string, init?: RequestInit) {
  let response: Response;
  try {
    const early = (init?.method ?? "GET") === "GET" ? takeEarlyRequest(url) : undefined;
    response = await (early ?? fetch(url, init));
  } catch (err) {
    if (err instanceof DOMException && err.name === "AbortError") throw err;
    throw new NoAnswerError();
  }
  if (response.status === 401) void wipeSavedCopies();
  return response;
}
