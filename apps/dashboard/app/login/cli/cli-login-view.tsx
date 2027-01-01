"use client";

import Link from "next/link";
import { useEffect, useState } from "react";
import { useRouter, useSearchParams } from "next/navigation";
import { Spinner } from "@/components/ui/spinner";
import { cliCallback } from "@/lib/cli-login";
import { BusyLabel } from "../../components/busy-label";
import { fetchSession, type AuthContext } from "../../components/session";
import { AuthShell } from "../auth-shell";
import styles from "../auth.module.css";

/** Where `agentbox login` sends the browser: one click lets that computer in. */
export function CLILoginView() {
  const router = useRouter();
  const searchParams = useSearchParams();
  const state = searchParams.get("state") ?? "";
  const redirectURI = searchParams.get("redirect_uri") ?? "";
  // Older versions of the CLI don't send it.
  const computer = searchParams.get("key_name")?.trim().slice(0, 120);
  const valid = Boolean(state) && cliCallback(redirectURI, {}) !== null;
  const [session, setSession] = useState<AuthContext | null>(null);
  const [answering, setAnswering] = useState<"approve" | "deny" | null>(null);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    if (!valid) return;
    fetchSession().then((found) => {
      if (found) setSession(found);
      else router.replace(`/login?next=${encodeURIComponent(`/login/cli?${searchParams.toString()}`)}`);
    }).catch((err) => setError(err instanceof Error ? err.message : String(err)));
  }, [router, searchParams, valid]);

  function answer(params: Record<string, string>) {
    const target = cliCallback(redirectURI, { ...params, state });
    if (target) window.location.assign(target);
  }

  async function approve() {
    setAnswering("approve");
    setError(null);
    try {
      const response = await fetch("/api/auth/cli/authorize", {
        method: "POST",
        headers: { "content-type": "application/json" },
        body: JSON.stringify({ state, redirect_uri: redirectURI })
      });
      const data = await response.json().catch(() => ({})) as { code?: string; error?: string };
      if (!response.ok || !data.code) throw new Error(data.error ?? `HTTP ${response.status}`);
      answer({ code: data.code });
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
      setAnswering(null);
    }
  }

  function deny() {
    setAnswering("deny");
    answer({ error: "You denied the sign-in in the browser." });
  }

  return (
    <AuthShell nav={<Link href="/connections">Connections</Link>}>
      <section className={styles.card} aria-live="polite">
        {!valid ? (
          <>
            <h1>This link doesn&apos;t work.</h1>
            <p className={styles.cardCopy}>Run <code>agentbox login</code> again, and use the link it opens.</p>
          </>
        ) : !session ? (
          error ? <h1>Could not check who you are.</h1> : <h1><Spinner className="size-9" aria-label="Loading" /></h1>
        ) : (
          <>
            <h1>Connect the Agentbox CLI?</h1>
            <p className={styles.cardCopy}>
              {computer ? <><code>{computer}</code> will be able</> : "The computer that opened this page will be able"} to read and post to your board as you, and to manage your API keys. You can disconnect it at any time on your Connections page.
            </p>
            <button className={styles.submit} type="button" disabled={answering !== null} onClick={() => void approve()}><BusyLabel busy={answering === "approve"}>Approve</BusyLabel></button>
            <button className={styles.quiet} type="button" disabled={answering !== null} onClick={deny}>Deny</button>
            <p className={styles.note}>
              {session.user_display_name ? <>Signed in as {session.user_display_name}. </> : null}Approve only if you just ran <code>agentbox login</code>.
            </p>
          </>
        )}
        {error ? <div className={styles.error} role="alert"><strong>That didn&apos;t work.</strong><span>{error}</span></div> : null}
      </section>
    </AuthShell>
  );
}
