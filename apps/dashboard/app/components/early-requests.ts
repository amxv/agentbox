import { BOARD_PATH, TEAMS_PATH } from "@/lib/offline-store";

/**
 * What the board needs from the server, asked for while the page's scripts are
 * still loading. `apiFetch` picks up each answer in place of its first request
 * for the same address.
 */
export const SESSION_PATH = "/api/auth/me";

declare global {
  interface Window {
    agentboxEarlyRequests?: Record<string, Promise<Response> | undefined>;
  }
}

/** Runs in the head of every page, before the scripts. A failure is reported to whoever picks the request up. */
export const EARLY_REQUESTS_SCRIPT = `if (location.pathname === "/threads") {
  window.agentboxEarlyRequests = {};
  for (const path of ${JSON.stringify([SESSION_PATH, BOARD_PATH, TEAMS_PATH])}) {
    const request = fetch(path, { cache: "no-store" });
    request.catch(() => undefined);
    window.agentboxEarlyRequests[path] = request;
  }
}`;

/** Gives each request away once, because an answer can be read only once and is soon out of date. */
export function takeEarlyRequest(path: string) {
  const request = window.agentboxEarlyRequests?.[path];
  if (request) delete window.agentboxEarlyRequests![path];
  return request;
}

/** Another person is about to use this tab, or nobody is. */
export function dropEarlyRequests() {
  delete window.agentboxEarlyRequests;
}
