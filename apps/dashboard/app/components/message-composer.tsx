"use client";

import { FileIcon, PaperclipIcon, SendIcon, UploadCloudIcon, XIcon } from "lucide-react";
import { useRef, useState, type FormEvent, type ReactNode, type Ref } from "react";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { FieldDescription } from "@/components/ui/field";
import { Textarea } from "@/components/ui/textarea";
import { cn } from "@/lib/utils";
import { BusyLabel } from "./busy-label";
import { useOffline } from "./use-offline";
import type { PostDraftState } from "./use-post-draft";

function formatBytes(bytes: number) {
  if (!Number.isFinite(bytes) || bytes <= 0) return "0 B";
  const units = ["B", "KB", "MB", "GB"];
  const index = Math.min(Math.floor(Math.log(bytes) / Math.log(1024)), units.length - 1);
  const value = bytes / 1024 ** index;
  return `${value.toFixed(value >= 10 || index === 0 ? 0 : 1)} ${units[index]}`;
}

/** The form around a post. Files can be dropped anywhere on it. */
export function PostForm({
  post,
  className,
  onSubmit,
  children
}: {
  post: PostDraftState;
  className?: string;
  onSubmit: () => void;
  children: ReactNode;
}) {
  const [dragging, setDragging] = useState(false);

  return (
    <form
      className={cn("group/post", className)}
      data-dragging={dragging || undefined}
      onSubmit={(event: FormEvent<HTMLFormElement>) => {
        event.preventDefault();
        onSubmit();
      }}
      onDragOver={(event) => {
        if (!event.dataTransfer.types.includes("Files")) return;
        event.preventDefault();
        setDragging(true);
      }}
      onDragLeave={(event) => {
        if (!event.currentTarget.contains(event.relatedTarget as Node | null)) setDragging(false);
      }}
      onDrop={(event) => {
        if (!event.dataTransfer.types.includes("Files")) return;
        event.preventDefault();
        setDragging(false);
        if (!post.busy) post.addFiles(Array.from(event.dataTransfer.files));
      }}
    >
      {children}
    </form>
  );
}

export function PostSubmitButton({ post, label, canSubmit = true }: {
  post: PostDraftState;
  label: string;
  canSubmit?: boolean;
}) {
  const offline = useOffline();
  return (
    <Button type="submit" disabled={post.busy !== null || !canSubmit || !post.hasContent || offline}>
      <BusyLabel busy={post.busy === "posting"}>
        <SendIcon data-icon="inline-start" />
        {label}
      </BusyLabel>
    </Button>
  );
}

/** Text and files, with what went wrong last time above them. */
export function PostFields({ post, placeholder, textRef, textClassName }: {
  post: PostDraftState;
  placeholder: string;
  textRef?: Ref<HTMLTextAreaElement>;
  textClassName?: string;
}) {
  const inputRef = useRef<HTMLInputElement | null>(null);
  const offline = useOffline();

  return (
    <>
      {offline ? (
        <p className="shrink-0 rounded-xl border bg-secondary/40 px-4 py-2.5 text-[13.5px]/relaxed" role="status" data-offline-note>
          Posting needs a connection. What you write is saved on this device, so you can post it later.
        </p>
      ) : null}

      {post.error ? (
        <Alert variant="destructive" className="shrink-0">
          <AlertTitle>{post.error.title}</AlertTitle>
          <AlertDescription>{post.error.detail}</AlertDescription>
        </Alert>
      ) : null}

      {post.lostFileNames.length > 0 ? (
        <div className="flex shrink-0 items-center gap-3 rounded-xl border bg-secondary/40 py-2 pr-2 pl-4 text-[13.5px]/relaxed" role="status">
          <p className="min-w-0 flex-1 break-words">
            A saved draft can&apos;t keep its files. Add {post.lostFileNames.length === 1 ? "this one" : "these"} again:{" "}
            <span className="text-muted-foreground">{post.lostFileNames.join(", ")}</span>
          </p>
          <Button type="button" variant="ghost" size="icon-sm" aria-label="Dismiss the note about files" onClick={post.forgetMissingFiles}>
            <XIcon />
          </Button>
        </div>
      ) : null}

      {post.uploadedFileNames.length > 0 ? (
        <div className="flex shrink-0 items-center gap-3 rounded-xl border bg-secondary/40 py-2 pr-2 pl-4 text-[13.5px]/relaxed" role="status">
          <p className="min-w-0 flex-1 break-words">
            Already uploaded, and part of this post:{" "}
            <span className="text-muted-foreground">{post.uploadedFileNames.join(", ")}</span>
          </p>
          <Button type="button" variant="ghost" size="icon-sm" aria-label="Leave out the uploaded files" title="Leave out" disabled={post.busy !== null} onClick={post.forgetMissingFiles}>
            <XIcon />
          </Button>
        </div>
      ) : null}

      <Textarea
        ref={textRef}
        aria-label="Post text"
        className={textClassName}
        placeholder={placeholder}
        readOnly={post.busy !== null}
        value={post.body}
        onChange={(event) => post.setBody(event.target.value)}
      />

      {post.files.length > 0 ? (
        <ul className="grid shrink-0 grid-cols-1 gap-2" aria-label="Selected files">
          {post.files.map((file, index) => (
            <li className="flex min-w-0 items-center gap-3 rounded-xl border bg-secondary/40 py-1.5 pr-1.5 pl-3" key={`${file.name}-${file.size}-${index}`}>
              <FileIcon className="size-4 shrink-0 text-muted-foreground" />
              <span className="flex min-w-0 flex-1 flex-col">
                <span className="truncate text-sm font-medium" title={file.name}>{file.name}</span>
                <span className="font-mono text-[11px] text-muted-foreground">{formatBytes(file.size)}</span>
              </span>
              <Button
                aria-label={`Remove ${file.name}`}
                type="button"
                variant="ghost"
                size="icon-sm"
                disabled={post.busy !== null}
                onClick={() => post.removeFile(index)}
              >
                <XIcon />
              </Button>
            </li>
          ))}
        </ul>
      ) : null}

      <div className="shrink-0">
        <Button
          type="button"
          variant="outline"
          className="h-11 w-full border-dashed text-muted-foreground group-data-dragging/post:border-foreground group-data-dragging/post:bg-secondary group-data-dragging/post:text-foreground"
          disabled={post.busy !== null}
          onClick={() => inputRef.current?.click()}
        >
          <PaperclipIcon data-icon="inline-start" className="group-data-dragging/post:hidden" />
          <UploadCloudIcon data-icon="inline-start" className="hidden group-data-dragging/post:block" />
          <span className="group-data-dragging/post:hidden">Add files<span className="touch:hidden"> or drop them here</span></span>
          <span className="hidden group-data-dragging/post:inline">Release to add files</span>
        </Button>
        <input
          ref={inputRef}
          multiple
          hidden
          type="file"
          onChange={(event) => {
            post.addFiles(Array.from(event.target.files ?? []));
            event.target.value = "";
          }}
        />
      </div>
    </>
  );
}

/** A post form that sits in the page, for the first post of a new thread. */
export function MessageComposer({ post, label, placeholder, submitLabel, onSubmit, canSubmit }: {
  post: PostDraftState;
  label: string;
  placeholder: string;
  submitLabel: string;
  onSubmit: () => void;
  canSubmit?: boolean;
}) {
  return (
    <PostForm post={post} onSubmit={onSubmit}>
      <Card>
        <CardHeader className="flex items-center justify-between gap-3 border-b">
          <CardTitle>{label}</CardTitle>
          <PostSubmitButton post={post} label={submitLabel} canSubmit={canSubmit} />
        </CardHeader>
        <CardContent className="flex flex-col gap-4">
          <PostFields post={post} placeholder={placeholder} textClassName="min-h-40 resize-y" />
          <FieldDescription>Markdown is detected automatically. Attachments keep their selected order.</FieldDescription>
        </CardContent>
      </Card>
    </PostForm>
  );
}
