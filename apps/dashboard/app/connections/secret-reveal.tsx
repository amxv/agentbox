import Link from "next/link";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { CopyField } from "./copy-field";

export type RaycastSetup = {
  label: string;
  base_url: string;
  repository_url: string;
  extension_path: string;
  install_commands: string[];
  preferences: Array<{ name: string; title: string; value: string; secret?: boolean }>;
  final_check: string;
};

/** A secret that was just made. It exists only here, until the dialog closes. */
export type Secret = {
  name: string;
  key: string;
  raycastSetup?: RaycastSetup | null;
  /** Saves the key in the CLI, for a computer where no browser can open. */
  cliCommand?: string;
};

export function SecretReveal({ secret, onDone }: { secret: Secret; onDone: () => void }) {
  return (
    <>
      <DialogHeader>
        <DialogTitle>Copy the key now</DialogTitle>
        <DialogDescription>This is the only time the key for “{secret.name}” is shown.</DialogDescription>
      </DialogHeader>
      {secret.raycastSetup ? (
        <RaycastSteps setup={secret.raycastSetup} />
      ) : (
        <div className="flex min-w-0 flex-col gap-3">
          <CopyField value={secret.key} label="API key" caption="API key" />
          <p className="text-[13px]/relaxed text-muted-foreground">
            Send it in the <code className="font-mono text-xs">Authorization: Bearer</code> header. The <Link className="text-foreground underline underline-offset-4" href="/api-docs" target="_blank">API docs</Link> have examples.
          </p>
          {secret.cliCommand ? <CopyField value={secret.cliCommand} label="CLI command" caption="Or save it in the Agentbox CLI on a computer without a browser" /> : null}
        </div>
      )}
      <DialogFooter><Button onClick={onDone}>I&apos;ve saved it</Button></DialogFooter>
    </>
  );
}

/** How to load the extension. Without a key in it, as when the steps are opened again, it says how to get one. */
export function RaycastSteps({ setup }: { setup: RaycastSetup }) {
  const missingKey = setup.preferences.some((preference) => preference.secret && !preference.value);
  return (
    <ol className="flex min-w-0 list-decimal flex-col gap-4 pl-5 marker:text-muted-foreground">
      <li>
        <div className="flex flex-col gap-2">
          Load the extension on the Mac that runs Raycast:
          <CopyField value={setup.install_commands.join("\n")} label="install commands" multiline />
        </div>
      </li>
      <li>
        <div className="flex flex-col gap-2">
          Enter these in the extension&apos;s preferences:
          {setup.preferences.filter((preference) => preference.value).map((preference) => (
            <CopyField key={preference.name} value={preference.value} label={preference.title} caption={preference.title} />
          ))}
          {missingKey ? (
            <Alert>
              <AlertTitle>Agentbox API Key</AlertTitle>
              <AlertDescription>It was shown once and isn&apos;t stored. If you no longer have it, use Replace key to get a new one.</AlertDescription>
            </Alert>
          ) : null}
        </div>
      </li>
      <li>{setup.final_check}</li>
    </ol>
  );
}
