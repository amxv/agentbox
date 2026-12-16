"use client";

import { useEffect } from "react";

/** Names the browser tab after the loaded thread. Until it loads, the page's own metadata title stays. */
export function useThreadTitle(thread: { title: string } | null) {
  const title = thread ? thread.title.trim() || "Untitled thread" : null;

  useEffect(() => {
    if (title) document.title = `${title} · Agentbox`;
  }, [title]);
}
