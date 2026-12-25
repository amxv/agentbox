"use client";

import { CheckIcon, XIcon } from "lucide-react";
import { useCallback, useEffect, useState, type ReactNode, type RefObject } from "react";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Skeleton } from "@/components/ui/skeleton";
import { isAppleMobile } from "@/lib/push";
import { BusyLabel } from "./busy-label";
import { pendingPostsChanged } from "./pending-posts";
import {
  notificationState,
  notifiesEveryPost,
  saveNotifiesEveryPost,
  sendTestNotification,
  thisDevice,
  turnOffNotifications,
  turnOnNotifications,
  type NotificationState,
  type TestResult
} from "./notifications";

const WHAT_ARRIVES = "new posts in threads you own or have posted in, and about threads newly shared with you. What you post yourself here or in Raycast stays quiet.";

/** Turns notifications on and off for this device, and says what is in the way when that isn't possible. */
export function NotificationSettings({ userId, open, onOpenChange, menuButton }: {
  userId: string;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  /** Gets the focus back. */
  menuButton: RefObject<HTMLButtonElement | null>;
}) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent finalFocus={menuButton}>
        <DialogHeader>
          <DialogTitle>Notifications</DialogTitle>
        </DialogHeader>
        <Settings userId={userId} />
      </DialogContent>
    </Dialog>
  );
}

function Settings({ userId }: { userId: string }) {
  const [state, setState] = useState<NotificationState | null>(null);
  const [busy, setBusy] = useState<"on" | "off" | "test" | null>(null);
  const [error, setError] = useState<{ title: string; text: string } | null>(null);
  const [results, setResults] = useState<TestResult[] | null>(null);

  const refresh = useCallback(async () => setState(await notificationState(userId).catch(() => "unsupported" as const)), [userId]);

  useEffect(() => {
    const timer = window.setTimeout(() => void refresh(), 0);
    // The person may have been to the settings of the browser or the phone.
    const look = () => { if (!document.hidden) void refresh(); };
    document.addEventListener("visibilitychange", look);
    window.addEventListener("focus", look);
    return () => {
      window.clearTimeout(timer);
      document.removeEventListener("visibilitychange", look);
      window.removeEventListener("focus", look);
    };
  }, [refresh]);

  async function run(action: "on" | "off" | "test", failure: string, work: () => Promise<TestResult[] | void>) {
    setBusy(action);
    setError(null);
    setResults(null);
    try {
      setResults(await work() ?? null);
    } catch (err) {
      setError({ title: failure, text: err instanceof Error ? err.message : String(err) });
    }
    await refresh();
    setBusy(null);
  }

  return (
    <>
      {state === null ? <Skeleton className="h-12 w-full" /> : <Explanation state={state} />}
      {error ? (
        <Alert variant="destructive">
          <AlertTitle>{error.title}</AlertTitle>
          <AlertDescription>{error.text}</AlertDescription>
        </Alert>
      ) : null}
      {state === "on" ? <HowOften /> : null}
      {results ? <TestResults results={results} /> : null}
      {state === "off" ? (
        <DialogFooter>
          <Button type="button" disabled={busy !== null} onClick={() => void run("on", "Could not turn on notifications", async () => {
            await turnOnNotifications(userId);
            pendingPostsChanged();
          })}>
            <BusyLabel busy={busy === "on"}>Turn on notifications</BusyLabel>
          </Button>
        </DialogFooter>
      ) : null}
      {state === "on" ? (
        <DialogFooter>
          <Button type="button" variant="outline" disabled={busy !== null} onClick={() => void run("off", "Could not turn off notifications", turnOffNotifications)}>
            <BusyLabel busy={busy === "off"}>Turn off</BusyLabel>
          </Button>
          <Button type="button" disabled={busy !== null} onClick={() => void run("test", "Could not send a test", sendTestNotification)}>
            <BusyLabel busy={busy === "test"}>Send a test notification</BusyLabel>
          </Button>
        </DialogFooter>
      ) : null}
    </>
  );
}

const FREQUENCIES = [
  { everyPost: false, name: "Once a minute per thread", text: "More posts in the same minute stay quiet." },
  { everyPost: true, name: "Every post", text: "Each post notifies you, also when several come at once." }
];

/** Saves each choice at once. It belongs to the person and not to this device. */
function HowOften() {
  const [everyPost, setEveryPost] = useState<boolean | null>(null);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    let active = true;
    notifiesEveryPost().then(
      (value) => { if (active) setEveryPost(value); },
      (err) => { if (active) setError(err instanceof Error ? err.message : String(err)); }
    );
    return () => { active = false; };
  }, []);

  async function choose(value: boolean) {
    const before = everyPost;
    setEveryPost(value);
    setError(null);
    try {
      await saveNotifiesEveryPost(value);
    } catch (err) {
      setEveryPost(before);
      setError(err instanceof Error ? err.message : String(err));
    }
  }

  return (
    <fieldset className="flex flex-col gap-2" disabled={everyPost === null}>
      <legend className="mb-2 font-medium">How often, on all your devices</legend>
      <div className="flex flex-col divide-y rounded-xl border">
        {FREQUENCIES.map((option) => (
          <label className="flex min-h-11 cursor-pointer items-start gap-3 px-3.5 py-2.5 has-disabled:cursor-default has-disabled:opacity-60" key={option.name}>
            <input
              type="radio"
              name="notification-frequency"
              className="mt-1 size-4 shrink-0 accent-foreground"
              checked={everyPost === option.everyPost}
              onChange={() => void choose(option.everyPost)}
            />
            <span>
              {option.name}
              <span className="block text-[13px]/relaxed text-muted-foreground">{option.text}</span>
            </span>
          </label>
        ))}
      </div>
      {error ? <p className="text-[13px]/relaxed text-destructive" role="alert">{error}</p> : null}
    </fieldset>
  );
}

function Explanation({ state }: { state: NotificationState }) {
  switch (state) {
    case "on":
      return <Text>On for this device. It hears about {WHAT_ARRIVES} You can mute a thread in its menu.</Text>;
    case "off":
      return <Text>Off for this device. Turn them on to hear about {WHAT_ARRIVES}</Text>;
    case "blocked":
      return isAppleMobile(thisDevice())
        ? <Text>Notifications from Agentbox are blocked on this device. To allow them, open the Settings app, then Notifications, then Agentbox.</Text>
        : <Text>Notifications from Agentbox are blocked in this browser. To allow them, open the site settings beside the address, then come back here.</Text>;
    case "needs-install":
      return (
        <div className="flex flex-col gap-3">
          <Text>On an iPhone or iPad, notifications work once Agentbox is on the Home Screen.</Text>
          <ol className="flex list-decimal flex-col gap-1.5 pl-5 marker:text-muted-foreground">
            <li>Tap Share. In newer versions of Safari it is behind the ⋯ button.</li>
            <li>Choose Add to Home Screen.</li>
            <li>Open Agentbox from the Home Screen, sign in, and choose Notifications in the menu there.</li>
          </ol>
        </div>
      );
    case "needs-update":
      return <Text>Notifications need iOS or iPadOS 16.4 or later. You can update this device in the Settings app, under General.</Text>;
    case "unsupported":
      return <Text>This browser can&apos;t show notifications from Agentbox. Try a current version of Chrome, Edge, Firefox or Safari, outside of a private window.</Text>;
  }
}

function Text({ children }: { children: ReactNode }) {
  return <DialogDescription>{children}</DialogDescription>;
}

function TestResults({ results }: { results: TestResult[] }) {
  return (
    <div className="flex flex-col gap-2" role="status">
      <ul className="flex max-h-[40dvh] flex-col divide-y overflow-y-auto rounded-xl border">
        {results.map((result, index) => (
          <li className="flex items-start gap-2.5 px-3.5 py-2.5" key={index}>
            {result.error ? <XIcon className="mt-0.5 size-4 shrink-0 text-destructive" /> : <CheckIcon className="mt-0.5 size-4 shrink-0" />}
            <span className="min-w-0 flex-1 break-words">
              <span className="font-medium">{result.label}{result.this_device ? " (this device)" : ""}</span>
              <span className="block text-muted-foreground">{result.error ? result.error : "Sent"}{result.removed ? " Turn them on again there." : ""}</span>
            </span>
          </li>
        ))}
      </ul>
      <p className="text-[13px]/relaxed text-muted-foreground">If a device got it but showed nothing, check its notification settings and whether Focus or Do Not Disturb is on.</p>
    </div>
  );
}
