"use client";

import Link from "next/link";
import { FormEvent, useEffect, useState } from "react";
import { useRouter, useSearchParams } from "next/navigation";
import { startNewSession } from "../components/panel-session";
import { fetchSession } from "../components/session";
import { BusyLabel } from "../components/busy-label";
import { AuthShell } from "./auth-shell";
import styles from "./auth.module.css";

export function LoginView() {
  const router = useRouter();
  const searchParams = useSearchParams();
  const next = safeNext(searchParams.get("next"));
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [loading, setLoading] = useState(false);
  const [checkingSession, setCheckingSession] = useState(true);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    async function checkSession() {
      try {
        const session = await fetchSession();
        if (session) { goTo(next, router); return; }
      } catch {} finally { setCheckingSession(false); }
    }
    void checkSession();
  }, [next, router]);

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault(); setLoading(true); setError(null);
    try {
      const response = await fetch("/api/auth/login", {
        method: "POST",
        headers: { "content-type": "application/json" },
        body: JSON.stringify({ email, password })
      });
      const data = await response.json();
      if (!response.ok) throw new Error(data.error ?? `HTTP ${response.status}`);
      startNewSession();
      goTo(next, router);
    } catch (err) { setError(err instanceof Error ? err.message : String(err)); }
    finally { setLoading(false); }
  }

  return (
    <AuthShell nav={<Link href="/">Home</Link>}>
      <form className={styles.card} onSubmit={submit}>
        <h1>Sign in.</h1>
        <p className={styles.cardCopy}>Your shared board is right where you left it.</p>
        <div className={styles.fields}>
          <label className={styles.label}>Email<input autoComplete="email" autoFocus className={styles.input} value={email} onChange={(e)=>setEmail(e.target.value)} placeholder="you@example.com" type="email" required/></label>
          <label className={styles.label}>Password<input autoComplete="current-password" className={styles.input} value={password} onChange={(e)=>setPassword(e.target.value)} placeholder="Your password" type="password" required/></label>
        </div>
        {error && <div className={styles.error} role="alert"><strong>Could not sign in.</strong><span>{error}</span></div>}
        <button className={styles.submit} type="submit" disabled={loading || checkingSession || !email.trim() || !password}><BusyLabel busy={loading || checkingSession}>Sign in</BusyLabel></button>
        <p className={styles.note}>Invitation only. Ask your deployment owner for access.</p>
      </form>
    </AuthShell>
  );
}

/** Only same-origin paths may follow sign-in; anything else lands on threads. */
function safeNext(value: string | null) {
  if (!value || !value.startsWith("/") || value.startsWith("//") || value.startsWith("/\\")) return "/threads";
  return value;
}

/** Backend pages such as the OAuth consent screen need a full page load. */
function goTo(next: string, router: ReturnType<typeof useRouter>) {
  if (next.startsWith("/api/")) window.location.assign(next);
  else router.replace(next);
}
