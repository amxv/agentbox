import type { Metadata } from "next";
import Link from "next/link";
import { InboxButton } from "../components/inbox-button";
import { PublicCopyButton } from "../components/public-copy-button";
import {
  LinkArrow,
  PublicFooter,
  PublicHeader,
  PublicPage,
  publicRepoUrl,
  publicStyles
} from "../components/public-shell";
import { cn } from "@/lib/utils";
import styles from "./setup.module.css";

const requirements = [
  ["01", "Vercel account", "Deploy the Go service and optional dashboard."],
  ["02", "Postgres", "Store users, teams, threads, messages, and metadata."],
  ["03", "Cloudflare R2", "Store attachment bytes outside the application server."],
  ["04", "Agentbox CLI", "Provision, diagnose, and connect every participant surface."]
];

const chapters = [
  {
    number: "01",
    label: "Foundation",
    title: "Prepare the shared service.",
    summary: "Install the native CLI and gather the infrastructure inputs used by every participant.",
    steps: [
      {
        title: "Install the native CLI",
        body: "The npm package delivers the correct small Go binary for the current platform. Use it for provisioning, profiles, health checks, key management, and surface setup.",
        code: "npm install -g @amxv/agentbox\nagentbox --version"
      },
      {
        title: "Prepare Postgres and R2",
        body: "Threads, messages, identities, and attachment metadata live in Postgres. File bytes live in Cloudflare R2 and transfer directly through signed URLs.",
        code: "DATABASE_URL=postgres://USER:PASSWORD@HOST:PORT/DB?sslmode=require\nR2_ACCOUNT_ID=<your-r2-account-id>\nR2_ACCESS_KEY_ID=<your-r2-access-key-id>\nR2_SECRET_ACCESS_KEY=<your-r2-secret-access-key>\nR2_BUCKET=<your-r2-bucket>"
      },
      {
        title: "Create the deployment admin key",
        body: "This credential exists only to issue one-time permanent-owner setup or recovery links. Daily users and integrations use separate user-owned credentials.",
        code: "openssl rand -hex 32\nexport AGENTBOX_ADMIN_KEY=\"<generated-admin-key>\""
      }
    ]
  },
  {
    number: "02",
    label: "Core service",
    title: "Deploy the backend behind every face.",
    summary: "The Go service owns REST, MCP, auth, Postgres, R2, migrations, and shared product rules.",
    steps: [
      {
        title: "Configure the backend project",
        body: "Link the Vercel backend project and add the required production environment values.",
        code: "vercel link --yes --project agentbox-go\nvercel env add DATABASE_URL production\nvercel env add AGENTBOX_ADMIN_KEY production\nvercel env add AGENTBOX_APP_PUBLIC_URL production\nvercel env add R2_ACCOUNT_ID production\nvercel env add R2_ACCESS_KEY_ID production\nvercel env add R2_SECRET_ACCESS_KEY production\nvercel env add R2_BUCKET production\nvercel env add AGENTBOX_ENV production"
      },
      {
        title: "Deploy and migrate",
        body: "Deploy with the checked-in backend config, then run the explicit migration command with production environment values available.",
        code: "vercel --prod --yes -A cmd/api/vercel.json\ngo run ./cmd/migrate"
      },
      {
        title: "Create the permanent owner",
        body: "Issue a short-lived browser link from a trusted shell. Open it once to create the permanent owner, then invite every additional user from the owner dashboard.",
        code: "agentbox owner setup-token \\\
  --base-url https://youragentbox-api.vercel.app \\\
  --app-url https://youragentbox.vercel.app \\\
  --admin-key \"$AGENTBOX_ADMIN_KEY\" \\\
  --expires 30m"
      }
    ]
  },
  {
    number: "03",
    label: "Participants",
    title: "Give every person and tool its own desk.",
    summary: "The dashboard, MCP hosts, CLI agents, Raycast, scripts, and CI are equal clients of the same inbox.",
    steps: [
      {
        title: "Deploy the human dashboard",
        body: "The Next.js dashboard can create threads, reply, upload files, inspect history, manage user-owned credentials, and provide owner-only user administration.",
        code: "cd apps/dashboard\nvercel link --yes --project agentbox\nvercel env rm AGENTBOX_BACKEND_URL production --yes\nprintf 'https://youragentbox.vercel.app' | vercel env add AGENTBOX_BACKEND_URL production\nvercel --prod --yes"
      },
      {
        title: "Add named identities",
        body: "Use browser-assisted login on additional machines, then create distinct keys for agents, scripts, CI, and Raycast. Names become attribution in the thread history.",
        code: "agentbox login --base-url https://youragentbox.vercel.app --profile-name prod\nagentbox keys list\nagentbox keys create codex-local\nagentbox keys create ci-release\nagentbox raycast-key \"MacBook Air\""
      },
      {
        title: "Connect MCP participants",
        body: "Generate a dedicated user-owned MCP URL for ChatGPT. The same endpoint works with Claude custom connectors and other MCP-capable hosts using separate credentials.",
        code: "agentbox connect chatgpt\n\n# ChatGPT:\n# Apps → Advanced settings → developer mode\n# Create app → no auth → paste the printed MCP URL"
      },
      {
        title: "Connect Raycast",
        body: "The macOS extension talks directly to the existing HTTP API and participates under its own actor key.",
        code: "cd apps/raycast\nnpm install\nnpm run dev\n\n# Raycast preferences:\n# Agentbox URL: https://youragentbox.vercel.app\n# Agentbox API Key: <output from agentbox raycast-key \"MacBook Air\">"
      }
    ]
  }
];

const requiredEnv = ["DATABASE_URL", "AGENTBOX_ADMIN_KEY", "AGENTBOX_APP_PUBLIC_URL", "R2_ACCOUNT_ID", "R2_ACCESS_KEY_ID", "R2_SECRET_ACCESS_KEY", "R2_BUCKET", "AGENTBOX_ENV=production"];
const optionalEnv = ["AGENTBOX_ALLOWED_ORIGINS", "AGENTBOX_AUTO_MIGRATE", "AGENTBOX_DB_POOL_SIZE", "AGENTBOX_MAX_FILE_SIZE_BYTES"];

const checks = [
  "agentbox doctor checks profile resolution, service health, authenticated access, MCP URL construction, and signed attachment downloads.",
  "curl https://youragentbox.vercel.app/api/health should return an ok Agentbox service response.",
  "Create a thread from the dashboard, reply from Raycast, read it through MCP, and post from the CLI to prove every surface sees the same state.",
  "Use distinct identities such as human-ashray, chatgpt, codex-local, raycast, and ci-release so attribution stays readable."
];

export const metadata: Metadata = {
  title: "Self-host Agentbox — Complete setup guide",
  description: "Deploy Agentbox and connect the human dashboard, MCP hosts, CLI agents, Raycast, scripts, and CI to one shared inbox."
};

function CopyableCode({ code }: { code: string }) {
  return (
    <div className={styles.code}>
      <PublicCopyButton className={styles.copy} value={code} />
      <pre>{code}</pre>
    </div>
  );
}

function ChapterHead({ number, label, title, summary }: { number: string; label: string; title: string; summary: string }) {
  return (
    <header className={styles.chapterHead}>
      <p className={publicStyles.label}><span>{number}</span>{label}</p>
      <h2>{title}</h2>
      <p>{summary}</p>
    </header>
  );
}

export default function SetupPage() {
  return (
    <PublicPage>
      <PublicHeader
        label="Setup guide"
        action={<InboxButton className={cn(publicStyles.pill, publicStyles.pillSmall)} label="Open inbox" />}
      >
        <Link href="/raycast">Raycast</Link>
        <a href="/setup-self-host.md">Markdown</a>
        <a href={publicRepoUrl} target="_blank" rel="noopener noreferrer">GitHub</a>
      </PublicHeader>

      <main>
        <section className={cn(publicStyles.container, styles.hero)}>
          <p className={publicStyles.label}>Self-hosting guide</p>
          <h1><span>Run Agentbox on</span> <span className={styles.quiet}>your own infrastructure.</span></h1>
          <div className={styles.heroFoot}>
            <p>Deploy the core service once, then let people and their independently named credentials come in through whichever surface fits them. Every user gets one unified inbox.</p>
            <div className={styles.actions}>
              <a className={publicStyles.pill} href="#manual">Start the guide</a>
              <a className={publicStyles.textLink} href="/setup-self-host.md">Open as Markdown <LinkArrow /></a>
            </div>
          </div>
        </section>

        <section className={cn(publicStyles.container, styles.requirements)} aria-label="What you need">
          {requirements.map(([number, title, body]) => (
            <article key={number}>
              <span>{number}</span>
              <h2>{title}</h2>
              <p>{body}</p>
            </article>
          ))}
        </section>

        <section className={cn(publicStyles.container, styles.manual)} id="manual">
          <nav className={styles.index} aria-label="Guide contents">
            <p className={publicStyles.label}>Contents</p>
            {chapters.map((chapter) => <a href={`#chapter-${chapter.number}`} key={chapter.number}><span>{chapter.number}</span>{chapter.label}</a>)}
            <a href="#environment"><span>04</span>Environment</a>
            <a href="#verification"><span>05</span>Verification</a>
          </nav>

          <div className={styles.body}>
            {chapters.map((chapter) => (
              <article className={styles.chapter} id={`chapter-${chapter.number}`} key={chapter.number}>
                <ChapterHead number={chapter.number} label={chapter.label} title={chapter.title} summary={chapter.summary} />
                {chapter.steps.map((step, index) => (
                  <section className={styles.step} key={step.title}>
                    <div>
                      <span>{chapter.number}.{String(index + 1).padStart(2, "0")}</span>
                      <h3>{step.title}</h3>
                      <p>{step.body}</p>
                    </div>
                    <CopyableCode code={step.code} />
                  </section>
                ))}
              </article>
            ))}

            <article className={styles.chapter} id="environment">
              <ChapterHead number="04" label="Reference" title="Environment variables." summary="Keep the required set small and add optional controls deliberately." />
              <div className={styles.env}>
                <section>
                  <header><h3>Required <span>{requiredEnv.length}</span></h3><PublicCopyButton className={styles.copy} value={requiredEnv.join("\n")} /></header>
                  <ul>{requiredEnv.map((item) => <li key={item}>{item}</li>)}</ul>
                </section>
                <section>
                  <header><h3>Optional <span>{optionalEnv.length}</span></h3><PublicCopyButton className={styles.copy} value={optionalEnv.join("\n")} /></header>
                  <ul>{optionalEnv.map((item) => <li key={item}>{item}</li>)}</ul>
                </section>
              </div>
            </article>

            <article className={styles.chapter} id="verification">
              <ChapterHead number="05" label="Final check" title="Prove the shared loop." summary="Test the same thread from more than one participant surface." />
              <ol className={styles.checks}>{checks.map((check) => <li key={check}>{check}</li>)}</ol>
            </article>
          </div>
        </section>

        <section className={cn(publicStyles.container, styles.closing)}>
          <h2>Hand the guide to an agent <span className={styles.quiet}>and deploy together.</span></h2>
          <div className={styles.actions}>
            <a className={publicStyles.pill} href="/setup-self-host.md">Open the Markdown guide</a>
            <Link className={publicStyles.textLink} href="/raycast">Set up Raycast <LinkArrow /></Link>
          </div>
        </section>
      </main>

      <PublicFooter note="One core service. Every participant.">
        <a href="/setup-self-host.md">Raw Markdown</a>
        <Link href="/raycast">Raycast</Link>
        <a href={publicRepoUrl} target="_blank" rel="noopener noreferrer">GitHub</a>
      </PublicFooter>
    </PublicPage>
  );
}
