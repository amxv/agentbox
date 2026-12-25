"use client";

import { useSyncExternalStore } from "react";

function subscribe(notify: () => void) {
  window.addEventListener("online", notify);
  window.addEventListener("offline", notify);
  return () => {
    window.removeEventListener("online", notify);
    window.removeEventListener("offline", notify);
  };
}

/**
 * Whether the device says that it has no connection. It can be wrong the
 * other way: a phone on a network that leads nowhere counts as online.
 */
export function useOffline() {
  return useSyncExternalStore(subscribe, () => !navigator.onLine, () => false);
}
