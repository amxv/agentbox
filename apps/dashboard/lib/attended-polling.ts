/** How long a page may go without any input before nobody is taken to be reading it. */
export const IDLE_AFTER_MS = 5 * 60_000;

/** Input that only comes from a person using this page, even while another window has the focus. */
const USE_EVENTS = ["pointerdown", "keydown", "wheel", "touchstart"] as const;
const LISTEN = { capture: true, passive: true } as const;

export type AttendedCheck = {
  /** Aborted when polling stops for good. */
  signal: AbortSignal;
  /** How long nobody was there before this check. 0 for a check in between. */
  awayMs: number;
};

export type AttendedPollingOptions = {
  intervalMs: number;
  check: (check: AttendedCheck) => void;
};

/**
 * Calls `check` on a timer while someone is at the page, and at once when they
 * come back to it. Every check runs a query, and a query keeps the serverless
 * database awake for minutes, so a page that nobody looks at must not poll.
 *
 * A browser can't tell who is looking. Someone counts as being there while the
 * page is visible, its window has the focus or was used since it lost it, and
 * the last input is less than IDLE_AFTER_MS ago.
 */
export function pollWhileAttended({ intervalMs, check }: AttendedPollingOptions, view: Window = window) {
  const page = view.document;
  const controller = new AbortController();
  let lastInputAt = Date.now();
  let usedWithoutFocus = false;
  let awaySince: number | null = Date.now();
  let timer: number | undefined;
  let pointer = "";

  function attended() {
    return !page.hidden && (page.hasFocus() || usedWithoutFocus) && Date.now() - lastInputAt < IDLE_AFTER_MS;
  }

  function start() {
    awaySince = null;
    timer = view.setInterval(() => {
      if (attended()) check({ signal: controller.signal, awayMs: 0 });
      else leave();
    }, intervalMs);
  }

  function leave() {
    view.clearInterval(timer);
    awaySince ??= Date.now();
  }

  function noteInput() {
    lastInputAt = Date.now();
    if (awaySince === null || !attended()) return;
    const awayMs = lastInputAt - awaySince;
    start();
    check({ signal: controller.signal, awayMs });
  }

  function handleUse() {
    usedWithoutFocus = !page.hasFocus();
    noteInput();
  }

  function handlePointerMove(event: PointerEvent) {
    // Browsers also report a move when the page shifts under a resting pointer.
    const position = `${event.screenX},${event.screenY}`;
    if (position === pointer) return;
    pointer = position;
    // Crossing the page on the way to another window is not using it.
    if (page.hasFocus()) noteInput();
  }

  function handleBlur() {
    usedWithoutFocus = false;
    // The focus also leaves the window for a frame inside the page.
    if (!page.hasFocus()) leave();
  }

  function handleVisibility() {
    if (page.hidden) leave();
    else noteInput();
  }

  function handleOnline() {
    // What could not be loaded is loaded now, also for someone who sat waiting for it.
    if (!page.hidden) check({ signal: controller.signal, awayMs: 0 });
  }

  function handlePageShow(event: PageTransitionEvent) {
    // The browser brought back an old page as it was, however long ago that is.
    if (event.persisted) check({ signal: controller.signal, awayMs: Infinity });
  }

  const { signal } = controller;
  for (const type of USE_EVENTS) view.addEventListener(type, handleUse, { ...LISTEN, signal });
  view.addEventListener("pointermove", handlePointerMove, { ...LISTEN, signal });
  view.addEventListener("focus", noteInput, { signal });
  view.addEventListener("blur", handleBlur, { signal });
  view.addEventListener("online", handleOnline, { signal });
  view.addEventListener("pageshow", handlePageShow, { signal });
  page.addEventListener("visibilitychange", handleVisibility, { signal });
  if (attended()) start();

  return () => {
    view.clearInterval(timer);
    controller.abort();
  };
}
