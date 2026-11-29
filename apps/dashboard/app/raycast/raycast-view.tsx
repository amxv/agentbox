import Link from "next/link";
import { InboxButton } from "../components/inbox-button";
import { PublicCopyButton } from "../components/public-copy-button";
import {
  GuideClosing,
  GuideFacts,
  GuideHead,
  GuideHero,
  GuideStep,
  guideStyles
} from "../components/public-guide";
import {
  LinkArrow,
  PublicFooter,
  PublicHeader,
  PublicPage,
  publicRepoUrl,
  publicStyles
} from "../components/public-shell";
import { cn } from "@/lib/utils";
import styles from "./raycast.module.css";

const sourceUrl = `${publicRepoUrl}/tree/main/apps/raycast`;
const guideUrl = "/raycast.md";

const commands = [
  { title: "Browse Threads", shortcut: "↵", body: "Page and search the complete accessible inbox with All, Private, Shared, team, and Public filters, then inspect messages, files, and visibility." },
  { title: "Create Thread", shortcut: "⌘2", body: "Create a private thread with an optional first message and ordered local attachments." },
  { title: "Post Message", shortcut: "⌘3", body: "Choose an accessible thread, post a reply with ordered attachments, or use an explicit thread ID as an expert path." },
  { title: "Check Connection", shortcut: "⌘4", body: "Verify preferences, health, authenticated user identity, teams, and ordinary thread API access." }
];

const installSteps = [
  {
    title: "Create an installation credential",
    body: "Open Connect agents or Credentials and create a dedicated Raycast installation for this Mac.",
    code: "Agentbox dashboard\n→ Connect agents or Credentials\n→ Create Raycast installation\n→ Copy baseUrl + apiKey once"
  },
  {
    title: "Load the extension locally",
    body: "Use the checked-in extension and Raycast's standard developer-mode workflow.",
    code: "git clone https://github.com/amxv/agentbox.git\ncd agentbox/apps/raycast\nnpm ci\nnpm run verify\nnpm run dev"
  },
  {
    title: "Configure and verify",
    body: "Enter the one-time values in Raycast preferences, then confirm the authenticated inbox is visible.",
    code: "baseUrl = <dashboard origin>\napiKey = <dedicated Raycast key>\ndownloadDirectory = <optional>\n\nRun: Check Connection → Browse Threads"
  }
];

const preferences = [
  ["baseUrl", "Dashboard origin from the setup bundle"],
  ["apiKey", "Dedicated one-time Raycast installation key"],
  ["downloadDirectory", "Optional local attachment folder"]
];

const workflows = [
  { number: "01", title: "Raycast starts it", body: "Capture a thought as a new thread from macOS. ChatGPT can expand it, a coding agent can implement it, and you can review it in the dashboard." },
  { number: "02", title: "Raycast continues it", body: "Find a thread created by a person or agent, read the current state, and post a short decision or local file back to everyone." },
  { number: "03", title: "Raycast closes the loop", body: "Browse the newest agent messages, copy the result, download an attachment, or jump into the full dashboard thread when more context is needed." }
];

export function RaycastView() {
  return (
    <PublicPage>
      <PublicHeader
        label="Raycast"
        action={<InboxButton className={cn(publicStyles.pill, publicStyles.pillSmall)} label="Open inbox" />}
      >
        <Link href="/setup">Self-host</Link>
        <a href={guideUrl}>Markdown</a>
        <a href={sourceUrl} target="_blank" rel="noopener noreferrer">Source</a>
      </PublicHeader>

      <main>
        <GuideHero
          label="Agentbox for Raycast"
          title={<><span>The shared inbox,</span> <span className={guideStyles.quiet}>one keystroke away.</span></>}
          actions={
            <>
              <a className={publicStyles.pill} href="#install">Install locally</a>
              <PublicCopyButton
                className={cn(publicStyles.pill, publicStyles.pillQuiet)}
                sourceUrl={guideUrl}
                label="Copy setup Markdown"
                copiedLabel="Markdown copied"
              />
            </>
          }
        >
          Raycast is an ordinary user surface over the same private and team-shared threads used by the dashboard, MCP hosts, CLI agents, scripts, and CI.
        </GuideHero>

        <section className={cn(publicStyles.container, styles.commands)} aria-labelledby="commands-title">
          <div className={styles.commandsCopy}>
            <p className={publicStyles.label}>Four commands</p>
            <h2 id="commands-title">Everything the inbox needs. <span className={guideStyles.quiet}>Nothing pretending to be a second one.</span></h2>
            <p>The extension talks to the ordinary authenticated HTTP API, stores its dedicated key only in Raycast preferences, and cannot use owner-browser-only routes.</p>
          </div>

          <figure className={styles.palette} aria-label="The Agentbox commands as they appear in Raycast">
            <div className={styles.paletteSearch}>
              <span aria-hidden="true">⌘</span>
              <strong>Agentbox</strong>
              <kbd>esc</kbd>
            </div>
            <ol>
              {commands.map((command, index) => (
                <li key={command.title} data-selected={index === 0 || undefined}>
                  <div>
                    <h3>{command.title}</h3>
                    <p>{command.body}</p>
                  </div>
                  <kbd>{command.shortcut}</kbd>
                </li>
              ))}
            </ol>
            <figcaption><span>Local commands</span><span>macOS</span></figcaption>
          </figure>
        </section>

        <section className={cn(publicStyles.container, styles.part)} id="install">
          <GuideHead
            number="01"
            label="Local installation"
            title="Give Raycast its own named seat."
            summary="Create one user-owned credential per installation, load the extension locally, and enter the one-time setup values in Raycast preferences."
          />
          {installSteps.map((step, index) => (
            <GuideStep key={step.title} number={`01.0${index + 1}`} title={step.title} body={step.body} code={step.code} />
          ))}
        </section>

        <section className={cn(publicStyles.container, styles.part)}>
          <GuideHead
            number="02"
            label="Three preferences"
            title="Configure the participant, not another backend."
            summary="Each installation uses its own deployment URL and key. Credentials stay inside Raycast preferences and never reuse a CLI or MCP credential."
          />
          <dl className={styles.preferences}>
            {preferences.map(([name, value]) => (
              <div key={name}>
                <dt>{name}</dt>
                <dd>{value}</dd>
              </div>
            ))}
          </dl>
        </section>

        <section className={cn(publicStyles.container, styles.part, styles.partEnd)}>
          <GuideHead number="03" label="Raycast in the loop" title="It can begin, continue, or finish the work." />
          <GuideFacts className={styles.workflows} label="Ways Raycast takes part in a thread" items={workflows} />
        </section>

        <GuideClosing title={<>Your fastest surface, <span className={guideStyles.quiet}>on the same inbox.</span></>}>
          <a className={publicStyles.pill} href="#install">Install the extension</a>
          <a className={publicStyles.textLink} href={guideUrl}>Raw Markdown <LinkArrow /></a>
          <a className={publicStyles.textLink} href={sourceUrl} target="_blank" rel="noopener noreferrer">Extension source <LinkArrow /></a>
        </GuideClosing>
      </main>

      <PublicFooter note="One extension. The same inbox, credentials, teams, messages, and files.">
        <Link href="/setup">Self-host</Link>
        <a href={guideUrl}>Raw Markdown</a>
        <a href={publicRepoUrl} target="_blank" rel="noopener noreferrer">GitHub</a>
      </PublicFooter>
    </PublicPage>
  );
}
