"use client";

import { ArrowRightIcon, BellIcon, XIcon } from "lucide-react";
import Link from "next/link";
import { usePathname } from "next/navigation";
import { useEffect, useState } from "react";
import { Button } from "@/components/ui/button";
import { opensWithoutTarget } from "@/lib/push";
import { cn } from "@/lib/utils";
import { threadIdFromPath } from "./api-paths";
import { hasNotifications } from "./notifications";
import { usePanelSession } from "./panel-session";
import { onPendingPosts, refreshPendingPosts, type PendingPost } from "./pending-posts";

/** A tapped notification that does say where it leads loads its page before this. */
const RETURN_DELAY_MS = 700;
const DISMISSED_KEY = "agentbox:dismissed-post";

/**
 * Leads to the newest unread post when the app comes to the front. Tapping a
 * notification sometimes only opens the app on an iPhone, without saying which
 * one it was. https://bugs.webkit.org/show_bug.cgi?id=268797
 */
export function PendingPostBar() {
  const { auth } = usePanelSession();
  const userId = auth?.user_id;
  const openThreadId = threadIdFromPath(usePathname());
  const [post, setPost] = useState<PendingPost | null>(null);

  useEffect(() => {
    if (!userId) return;
    let timer: number | undefined;
    // Set while the app has just come to the front and hasn't been answered.
    let offering = false;
    function look(delay: number, offer: boolean) {
      if (!hasNotifications(userId)) return;
      offering = offer;
      window.clearTimeout(timer);
      timer = window.setTimeout(() => { void refreshPendingPosts(); }, delay);
    }
    const stopListening = onPendingPosts(({ newest }) => {
      const offered = offering;
      offering = false;
      // A bar that is on screen follows what is read. One that was closed stays closed.
      setPost((current) => {
        if (!newest || (!offered && !current)) return null;
        return window.localStorage.getItem(DISMISSED_KEY) === newest.message_id ? null : newest;
      });
    });
    function handleVisibility() {
      if (!document.hidden) look(RETURN_DELAY_MS, true);
    }
    look(0, opensWithoutTarget(window.location));
    document.addEventListener("visibilitychange", handleVisibility);
    return () => {
      window.clearTimeout(timer);
      stopListening();
      document.removeEventListener("visibilitychange", handleVisibility);
    };
  }, [userId]);

  // Once its thread has been opened, the bar has done its work.
  if (post && post.thread_id === openThreadId) setPost(null);
  if (!post || !userId || post.thread_id === openThreadId) return null;

  function dismiss(messageId: string) {
    window.localStorage.setItem(DISMISSED_KEY, messageId);
    setPost(null);
  }

  return (
    <div
      className={cn(
        "pointer-events-none fixed inset-x-0 z-30 flex justify-center px-3",
        // A thread has the button for adding a post at the bottom.
        openThreadId ? "bottom-[calc(4.5rem+env(safe-area-inset-bottom))] sm:bottom-20" : "bottom-[max(0.75rem,env(safe-area-inset-bottom))]"
      )}
      role="status"
      data-pending-post
    >
      <div className="panel-enter pointer-events-auto flex w-full max-w-md min-w-0 items-center rounded-2xl bg-popover pr-1.5 text-popover-foreground shadow-[0_18px_50px_-20px_rgb(0_0_0/0.35)] ring-1 ring-border">
        <Link
          className="flex min-h-14 min-w-0 flex-1 items-center gap-3 rounded-2xl py-2 pl-4 outline-none focus-visible:ring-2 focus-visible:ring-ring/60"
          href={`/threads/${encodeURIComponent(post.thread_id)}?message=${encodeURIComponent(post.message_id)}`}
        >
          <BellIcon className="size-4 shrink-0 text-signal" aria-hidden="true" />
          <span className="min-w-0 flex-1 leading-5">
            <span className="block text-[13px] text-muted-foreground">Newest unread post</span>
            <span className="block truncate text-[14.5px] font-medium">{post.thread_title}</span>
          </span>
          <ArrowRightIcon className="size-4 shrink-0 text-muted-foreground" aria-hidden="true" />
        </Link>
        <Button type="button" variant="ghost" size="icon" aria-label="Dismiss" title="Dismiss" onClick={() => dismiss(post.message_id)}>
          <XIcon />
        </Button>
      </div>
    </div>
  );
}
