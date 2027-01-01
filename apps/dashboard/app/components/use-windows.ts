"use client";

import { useSyncExternalStore } from "react";

const never = () => () => {};

/** Whether this browser runs on Windows, where commands are for PowerShell. False until the page is live. */
export function useWindows() {
  return useSyncExternalStore(never, () => /Windows/.test(navigator.userAgent), () => false);
}
