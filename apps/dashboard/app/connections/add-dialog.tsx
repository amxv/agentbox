"use client";

import { ChevronDownIcon, CircleCheckIcon } from "lucide-react";
import { FormEvent, useState, type ReactNode } from "react";
import { Alert, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from "@/components/ui/collapsible";
import { DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Field, FieldDescription, FieldError, FieldLabel } from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
import { BusyLabel } from "../components/busy-label";
import { useWindows } from "../components/use-windows";
import { connectCommand } from "@/lib/cli-install";
import { cliSetupPrompt } from "@/lib/cli-login";
import { CopyField } from "./copy-field";

/** What a new key is for. Raycast needs more than the key to start, and its key can do less. */
export type KeyUse = "script" | "raycast";

function Arrived({ name }: { name?: string }) {
  if (!name) return null;
  return (
    <Alert role="status">
      <CircleCheckIcon className="text-success" />
      <AlertTitle>{name} is connected.</AlertTitle>
    </Alert>
  );
}

/** One way for every assistant. Only where they keep the setting differs. */
export function McpDialogBody({ mcpURL, arrived }: { mcpURL: string; arrived?: string }) {
  return (
    <>
      <DialogHeader>
        <DialogTitle>Connect with MCP</DialogTitle>
        <DialogDescription>You approve it in your browser, so there is no key to copy.</DialogDescription>
      </DialogHeader>
      <Arrived name={arrived} />
      <CopyField value={mcpURL} label="MCP URL" caption="MCP URL" />
      <Steps
        steps={[
          { text: "In your assistant, add a custom MCP server or connector, and paste the URL." },
          { text: "Choose OAuth, and leave any client ID and secret empty." },
          { text: "Agentbox opens. Sign in if asked, then click Approve." }
        ]}
      />
      <Collapsible className="border-t pt-3">
        <CollapsibleTrigger render={<Button className="group/where -ml-3" variant="ghost" size="sm" />}>
          Where to add it
          <ChevronDownIcon data-icon="inline-end" className="transition-transform duration-200 group-data-panel-open/where:rotate-180" />
        </CollapsibleTrigger>
        <CollapsibleContent>
          <dl className="flex min-w-0 flex-col gap-3 pt-2">
            <Place name="ChatGPT"><PageLink href="https://chatgpt.com/plugins">Plugins</PageLink>, the plus button, Add custom MCP server</Place>
            <Place name="Claude"><PageLink href="https://claude.ai/customize/connectors">Connectors</PageLink>, Add, Add custom connector</Place>
            <Place name="Grok"><PageLink href="https://grok.com/connectors">Connect Apps</PageLink>, Add a custom connector. In Grok Bot, the apps icon at the bottom of the sidebar</Place>
            <Place name="Gemini">Settings, Connected Apps, Add a custom app</Place>
            <Place name="Claude Code">
              <CopyField value={`claude mcp add --transport http --scope user agentbox ${mcpURL}`} label="Claude Code command" />
              <span className="mt-1.5 block">Then type /mcp in Claude Code and authenticate.</span>
            </Place>
            <Place name="Codex"><CopyField value={`codex mcp add agentbox --url ${mcpURL}`} label="Codex command" /></Place>
          </dl>
        </CollapsibleContent>
      </Collapsible>
    </>
  );
}

function Place({ name, children }: { name: string; children: ReactNode }) {
  return (
    <div className="grid min-w-0 gap-x-4 gap-y-0.5 sm:grid-cols-[6rem_minmax(0,1fr)]">
      <dt className="font-medium">{name}</dt>
      <dd className="min-w-0 text-muted-foreground">{children}</dd>
    </div>
  );
}

function PageLink({ href, children }: { href: string; children: ReactNode }) {
  return <a className="text-foreground underline decoration-1 underline-offset-4 hover:text-signal" href={href} target="_blank" rel="noopener noreferrer">{children}</a>;
}

/** The same approval as MCP, for a computer. */
export function CliDialogBody({ baseURL, arrived }: { baseURL: string; arrived?: string }) {
  const windows = useWindows();
  return (
    <>
      <DialogHeader>
        <DialogTitle>Connect the Agentbox CLI</DialogTitle>
        <DialogDescription>You approve it in your browser, so there is no key to copy.</DialogDescription>
      </DialogHeader>
      <Arrived name={arrived} />
      <Steps
        steps={[
          { text: windows ? "Run this in PowerShell:" : "Run this in a terminal:", command: connectCommand(baseURL, windows) },
          { text: "Agentbox opens. Sign in if asked, then click Approve." }
        ]}
      />
      <div className="flex min-w-0 flex-col gap-1.5 border-t pt-5">
        <h3 className="font-medium">Or let your coding agent do it</h3>
        <p className="text-muted-foreground">Paste this into Claude Code, Codex or another one. It also tells the agent how to use your board.</p>
        <CopyField className="mt-1.5" value={cliSetupPrompt(baseURL)} label="setup prompt" multiline />
      </div>
    </>
  );
}

const KEY_USES: Array<{ use: KeyUse; label: string; description: string }> = [
  { use: "script", label: "Script", description: "It can read and post as you. Give each thing its own key, so you can disconnect one without the others." },
  { use: "raycast", label: "Raycast", description: "Give each Mac its own key, so you can disconnect one without the others." }
];

export function KeyDialogBody({ initialUse, onCreate }: { initialUse: KeyUse; onCreate: (use: KeyUse, name: string) => Promise<void> }) {
  const [use, setUse] = useState(initialUse);
  return (
    <>
      <DialogHeader>
        <DialogTitle>Create an API key</DialogTitle>
        <DialogDescription>{KEY_USES.find((option) => option.use === use)?.description}</DialogDescription>
      </DialogHeader>
      <ToggleGroup aria-label="What the key is for" value={[use]} size="sm" spacing={1} onValueChange={(value) => { if (value[0]) setUse(value[0] as KeyUse); }}>
        {KEY_USES.map((option) => <ToggleGroupItem key={option.use} value={option.use}>{option.label}</ToggleGroupItem>)}
      </ToggleGroup>
      <KeyForm key={use} raycast={use === "raycast"} onCreate={(name) => onCreate(use, name)} />
    </>
  );
}

function Steps({ steps }: { steps: Array<{ text: ReactNode; command?: string }> }) {
  return (
    <ol className="flex min-w-0 list-decimal flex-col gap-3 pl-5 marker:text-muted-foreground">
      {steps.map((step, index) => (
        <li key={index}>
          <span>{step.text}</span>
          {step.command ? <CopyField className="mt-2" value={step.command} label="command" /> : null}
        </li>
      ))}
    </ol>
  );
}

function KeyForm({ raycast, onCreate }: { raycast: boolean; onCreate: (name: string) => Promise<void> }) {
  const [name, setName] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!name.trim() || busy) return;
    setBusy(true);
    setError(null);
    try {
      await onCreate(name.trim());
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
      setBusy(false);
    }
  }

  return (
    <form className="flex flex-col gap-5" onSubmit={(event) => void submit(event)}>
      <Field data-invalid={error ? true : undefined}>
        <FieldLabel htmlFor="connection-name">Name</FieldLabel>
        <Input id="connection-name" value={name} onChange={(event) => setName(event.target.value)} placeholder={raycast ? "MacBook Air" : "Nightly report"} maxLength={120} autoComplete="off" autoFocus aria-invalid={error ? true : undefined} />
        <FieldDescription>{raycast ? "Name the Mac, so you can tell it apart later." : "Shown in your list and on the posts it makes."}</FieldDescription>
        {error ? <FieldError>{error}</FieldError> : null}
      </Field>
      <Button className="self-end" type="submit" disabled={busy || !name.trim()}><BusyLabel busy={busy}>Create key</BusyLabel></Button>
    </form>
  );
}
