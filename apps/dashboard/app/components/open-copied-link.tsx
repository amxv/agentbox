"use client";

import { LinkIcon, XIcon } from "lucide-react";
import { useRouter } from "next/navigation";
import { useEffect, useRef, useState } from "react";
import { Button } from "@/components/ui/button";
import { copiedDashboardPath, isIosHomeScreenApp } from "@/lib/copied-link";

const OFFER_MS = 12_000;
const NOTICE_MS = 2_500;

/**
 * Offers to open the agentbox link the iPhone Shortcut copied, each time the
 * Home Screen web app opens or comes back to the foreground. See lib/copied-link.ts.
 */
export function OpenCopiedLink() {
  const router = useRouter();
  const [visible, setVisible] = useState(false);
  const [notice, setNotice] = useState<string | null>(null);
  const hideTimer = useRef<number | undefined>(undefined);

  function hideAfter(ms: number) {
    window.clearTimeout(hideTimer.current);
    hideTimer.current = window.setTimeout(() => setVisible(false), ms);
  }

  useEffect(() => {
    const nav = navigator as Navigator & { standalone?: boolean };
    if (!isIosHomeScreenApp({ userAgent: nav.userAgent, standalone: nav.standalone })) return;

    function offer() {
      if (document.visibilityState !== "visible") return;
      setNotice(null);
      setVisible(true);
      hideAfter(OFFER_MS);
    }

    offer();
    document.addEventListener("visibilitychange", offer);
    return () => {
      document.removeEventListener("visibilitychange", offer);
      window.clearTimeout(hideTimer.current);
    };
  }, []);

  async function openCopiedLink() {
    let path: string | null = null;
    try {
      path = copiedDashboardPath(await navigator.clipboard.readText(), window.location.origin);
    } catch {
      path = null;
    }
    if (!path) {
      setNotice("No Agentbox link copied");
      hideAfter(NOTICE_MS);
      return;
    }
    window.clearTimeout(hideTimer.current);
    setVisible(false);
    router.push(path);
  }

  if (!visible) return null;

  return (
    <div className="pointer-events-none fixed inset-x-0 bottom-[calc(env(safe-area-inset-bottom)+16px)] z-50 flex justify-center">
      <div className="pointer-events-auto flex items-center gap-0.5 rounded-full border bg-popover p-1 text-popover-foreground shadow-lg">
        <Button type="button" variant="ghost" size="sm" className="rounded-full" onClick={() => void openCopiedLink()}>
          <LinkIcon data-icon="inline-start" />
          {notice ?? "Open copied link"}
        </Button>
        <Button
          type="button"
          variant="ghost"
          size="icon-sm"
          className="rounded-full"
          aria-label="Dismiss"
          onClick={() => {
            window.clearTimeout(hideTimer.current);
            setVisible(false);
          }}
        >
          <XIcon />
        </Button>
      </div>
    </div>
  );
}
