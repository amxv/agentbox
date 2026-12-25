"use client";

import { Dialog as DialogPrimitive } from "@base-ui/react/dialog";
import { PlusIcon, XIcon } from "lucide-react";
import { useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";
import { flushSync } from "react-dom";
import { Button } from "@/components/ui/button";
import { DialogPortal } from "@/components/ui/dialog";
import { Spinner } from "@/components/ui/spinner";
import { cn } from "@/lib/utils";
import { PostFields, PostForm, PostSubmitButton } from "./message-composer";
import { usePostDraft } from "./use-post-draft";

/**
 * Fits the sheet to what the on-screen keyboard leaves visible. iPhones lay
 * the keyboard over the page without resizing it, and only the visual
 * viewport tells how much of the page can still be seen.
 */
function followVisibleArea(target: HTMLElement) {
  const viewport = window.visualViewport;
  if (!viewport) return;
  const visible = viewport;
  function fit() {
    // Zooming in with two fingers also shrinks the visual viewport.
    if (visible.scale > 1.01) return;
    // The keyboard goes away while the sheet shrinks. Its size has to stay as it was measured.
    if (target.hasAttribute("data-closed")) return;
    target.style.setProperty("--visible-top", `${visible.offsetTop}px`);
    target.style.setProperty("--visible-height", `${visible.height}px`);
    target.toggleAttribute("data-keyboard", window.innerHeight - visible.height > 120);
  }
  fit();
  visible.addEventListener("resize", fit);
  visible.addEventListener("scroll", fit);
  return () => {
    visible.removeEventListener("resize", fit);
    visible.removeEventListener("scroll", fit);
  };
}

/**
 * Tells the sheet how to lie over the button, for it to grow out of and shrink
 * back into. The offsets leave out a transform that is under way.
 */
function measureButton(sheet: HTMLElement, button: HTMLElement) {
  const { left, top, width, height } = button.getBoundingClientRect();
  const scaleX = width / sheet.offsetWidth;
  const scaleY = height / sheet.offsetHeight;
  sheet.style.setProperty("--at-button", `translate(${left - sheet.offsetLeft}px, ${top - sheet.offsetTop}px) scale(${scaleX}, ${scaleY})`);
  // Half the height of the button once it is scaled, which makes the ends round.
  sheet.style.setProperty("--button-radius", `${height / 2 / scaleX}px / ${height / 2 / scaleY}px`);
}

let openOnArrival: string | null = null;

/** Opens the composer of a thread as soon as that thread is on screen. */
export function openComposerOn(threadId: string) {
  openOnArrival = threadId;
}

/**
 * The button that floats over the end of a thread, and the composer it grows
 * into. It is a button and not a text field, because a field fixed above the
 * iPhone keyboard makes the page jump. Closing the composer keeps what was
 * written.
 */
export function AddPost({ threadId, onPosted }: { threadId: string; onPosted: (messageId: string) => void }) {
  const post = usePostDraft(threadId);
  const [open, setOpen] = useState(() => openOnArrival === threadId);
  useEffect(() => { openOnArrival = null; }, []);
  const buttonRef = useRef<HTMLButtonElement | null>(null);
  const sheetRef = useRef<HTMLElement | null>(null);
  const textRef = useRef<HTMLTextAreaElement | null>(null);

  const attachSheet = useCallback((sheet: HTMLElement | null) => {
    sheetRef.current = sheet;
    if (!sheet) return;
    const stopFollowing = followVisibleArea(sheet);
    if (buttonRef.current) measureButton(sheet, buttonRef.current);
    return () => {
      sheetRef.current = null;
      stopFollowing?.();
    };
  }, []);

  // The button may have moved or changed its width while the sheet was open.
  useLayoutEffect(() => {
    if (open || !sheetRef.current || !buttonRef.current) return;
    measureButton(sheetRef.current, buttonRef.current);
    // Lets the on-screen keyboard go down together with the sheet.
    textRef.current?.blur();
  }, [open]);

  function openComposer() {
    // An iPhone only shows its keyboard if the field gets focus during the tap.
    flushSync(() => setOpen(true));
    // The field is still down at the button, and the page must not scroll to it there.
    textRef.current?.focus({ preventScroll: true });
  }

  async function submit() {
    const posted = await post.post();
    if (!posted) return;
    setOpen(false);
    onPosted(posted.messageId);
  }

  const posting = post.busy === "posting";
  const status = posting ? "Posting…" : post.error ? "Not posted" : post.hasDraft ? "Draft" : null;

  return (
    <>
      <div className="pointer-events-none sticky bottom-0 z-30 flex justify-center pb-[max(1rem,env(safe-area-inset-bottom))] sm:pb-6" data-add-post>
        <Button
          ref={buttonRef}
          type="button"
          variant="outline"
          size="lg"
          className="pointer-events-auto bg-popover shadow-[0_12px_32px_-12px_rgb(0_0_0/0.35)] transition-none aria-expanded:border-line-strong touch:h-12"
          aria-haspopup="dialog"
          aria-expanded={open}
          onClick={openComposer}
        >
          <PlusIcon data-icon="inline-start" />
          Add a post
          {status ? (
            <span className={cn("flex items-center gap-2 text-[13px]", post.error && !posting ? "text-destructive" : "text-signal")}>
              {posting ? <Spinner /> : null}
              {status}
            </span>
          ) : null}
        </Button>
      </div>

      <DialogPrimitive.Root open={open} onOpenChange={setOpen}>
        <DialogPortal>
          <DialogPrimitive.Backdrop className="composer-shade fixed inset-0 z-50 bg-black/15 dark:bg-black/50" />
          <DialogPrimitive.Popup
            ref={attachSheet}
            initialFocus={textRef}
            finalFocus={buttonRef}
            data-slot="add-post-sheet"
            className={cn(
              "composer-sheet group/sheet fixed inset-x-0 bottom-6 z-50 mx-auto flex max-h-[calc(100dvh-3rem)] w-full max-w-3xl flex-col rounded-[20px] text-popover-foreground outline-none",
              "touch:top-[calc(var(--visible-top,0px)+max(0.5rem,env(safe-area-inset-top)))] touch:bottom-auto touch:h-[calc(var(--visible-height,100dvh)-max(0.5rem,env(safe-area-inset-top)))] touch:max-h-none touch:rounded-b-none"
            )}
          >
            <PostForm post={post} className="flex min-h-0 flex-1 flex-col overflow-hidden rounded-[inherit]" onSubmit={() => void submit()}>
              <div className="flex shrink-0 items-center gap-2 border-b py-2 pr-3 pl-2">
                <DialogPrimitive.Close render={<Button type="button" variant="ghost" size="icon" aria-label="Close" title="Close (Esc)" />}>
                  <XIcon />
                </DialogPrimitive.Close>
                <DialogPrimitive.Title className="min-w-0 flex-1 truncate text-[15px] font-medium">Add a post</DialogPrimitive.Title>
                <PostSubmitButton post={post} label="Post" />
              </div>
              <div className="flex min-h-0 flex-1 flex-col gap-3 overflow-y-auto overscroll-contain p-4 touch:pb-[max(1rem,env(safe-area-inset-bottom))] touch:group-data-keyboard/sheet:pb-3">
                <PostFields
                  post={post}
                  placeholder="Add context for your agents and teammates. Markdown works."
                  textRef={textRef}
                  textClassName="min-h-56 resize-none rounded-none border-0 bg-transparent px-1 py-0 focus-visible:ring-0 touch:field-sizing-fixed touch:min-h-28 touch:flex-1 touch:overscroll-contain"
                />
              </div>
            </PostForm>
          </DialogPrimitive.Popup>
        </DialogPortal>
      </DialogPrimitive.Root>
    </>
  );
}
