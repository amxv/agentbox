"use client";

import { installCommand, PUBLIC_SITE } from "@/lib/cli-install";
import { PublicCopyButton } from "./public-copy-button";
import { useWindows } from "./use-windows";

/** The command that installs the CLI on the visitor's system. */
export function InstallCommand({ className, copyClassName }: { className?: string; copyClassName?: string }) {
  const windows = useWindows();
  const command = installCommand(PUBLIC_SITE, windows);
  return (
    <div className={className}>
      <code><span aria-hidden="true">{windows ? ">" : "$"}</span>{command}</code>
      <PublicCopyButton className={copyClassName} value={command} />
    </div>
  );
}
