"use client";

import { Dialog as DialogPrimitive } from "@base-ui/react/dialog";
import { PlusIcon, XIcon } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { flushSync } from "react-dom";
import { Button } from "@/components/ui/button";
import { DialogOverlay, DialogPortal } from "@/components/ui/dialog";
import { Spinner } from "@/components/ui/spinner";
import { cn } from "@/lib/utils";
import { PostFields, PostForm, PostSubmitButton } from "./message-composer";
import { panelContainer } from "./panel-shell";
import { usePostDraft } from "./use-post-draft";

/**
 * Fits the sheet to what the on-screen keyboard leaves visible. iPhones lay
 * the keyboard over the page without resizing it, and only the visual
 * viewport tells how much of the page can still be seen.
 */
function followVisibleArea(sheet: HTMLElement | null) {
  const viewport = window.visualViewport;
  if (!sheet || !viewport) return;
  const target = sheet;
  const visible = viewport;
  function fit() {
    // Zooming in with two fingers also shrinks the visual viewport.
    if (visible.scale > 1.01) return;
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

let openOnArrival: string | null = null;

/** Opens the composer of a thread as soon as that thread is on screen. */
export function openComposerOn(threadId: string) {
  openOnArrival = threadId;
}

/**
 * The bar at the bottom of a thread, and the composer it opens. The bar is a
 * button and not a text field, because a field fixed above the iPhone
 * keyboard makes the page jump. Closing the composer keeps what was written.
 */
export function AddPost({ threadId, onPosted }: { threadId: string; onPosted: (messageId: string) => void }) {
  const post = usePostDraft(threadId);
  const [open, setOpen] = useState(() => openOnArrival === threadId);
  useEffect(() => { openOnArrival = null; }, []);
  const barRef = useRef<HTMLButtonElement | null>(null);
  const textRef = useRef<HTMLTextAreaElement | null>(null);

  function openComposer() {
    // An iPhone only shows its keyboard if the field gets focus during the tap.
    flushSync(() => setOpen(true));
    textRef.current?.focus();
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
      <div className="sticky bottom-0 z-30 border-t bg-background/88 pt-2 pb-[max(0.5rem,env(safe-area-inset-bottom))] backdrop-blur-xl backdrop-saturate-150" data-add-post-bar>
        <div className={panelContainer}>
          <Button
            ref={barRef}
            type="button"
            variant="outline"
            className="h-11 w-full justify-start bg-card pr-4 pl-3.5 text-[15px] font-normal text-muted-foreground hover:text-foreground"
            aria-haspopup="dialog"
            aria-expanded={open}
            onClick={openComposer}
          >
            <PlusIcon data-icon="inline-start" />
            Add a post
            {status ? (
              <span className={cn("ml-auto flex items-center gap-2 text-[13px]", post.error && !posting ? "text-destructive" : "text-signal")}>
                {posting ? <Spinner /> : null}
                {status}
              </span>
            ) : null}
          </Button>
        </div>
      </div>

      <DialogPrimitive.Root open={open} onOpenChange={setOpen}>
        <DialogPortal>
          <DialogOverlay />
          <DialogPrimitive.Popup
            ref={followVisibleArea}
            initialFocus={textRef}
            finalFocus={barRef}
            data-slot="add-post-sheet"
            className={cn(
              "group/sheet fixed inset-x-0 bottom-6 z-50 mx-auto flex max-h-[calc(100dvh-3rem)] w-full max-w-3xl flex-col overflow-hidden rounded-[20px] bg-popover text-popover-foreground shadow-[0_30px_80px_-30px_rgb(0_0_0/0.35)] ring-1 ring-border outline-none",
              "duration-150 data-open:animate-in data-open:fade-in-0 data-closed:animate-out data-closed:fade-out-0",
              "touch:top-[calc(var(--visible-top,0px)+max(0.5rem,env(safe-area-inset-top)))] touch:bottom-auto touch:h-[calc(var(--visible-height,100dvh)-max(0.5rem,env(safe-area-inset-top)))] touch:max-h-none touch:rounded-b-none"
            )}
          >
            <PostForm post={post} className="flex min-h-0 flex-1 flex-col" onSubmit={() => void submit()}>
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
