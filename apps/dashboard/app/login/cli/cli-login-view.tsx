"use client";

import Link from "next/link";
import { useEffect, useMemo, useState } from "react";
import { useRouter, useSearchParams } from "next/navigation";
import { fetchSession } from "../../components/session";
import { AuthShell } from "../auth-shell";
import styles from "../auth.module.css";
import { Spinner } from "@/components/ui/spinner";

function callbackURL(redirectURI: string, params: Record<string, string>) { const target = new URL(redirectURI); for (const [key,value] of Object.entries(params)) target.searchParams.set(key,value); return target.toString(); }

export function CLILoginView() {
  const router = useRouter(); const searchParams = useSearchParams();
  const state = searchParams.get("state") ?? ""; const redirectURI = searchParams.get("redirect_uri") ?? "";
  const [status,setStatus] = useState(""); const [error,setError] = useState<string|null>(null);
  const next = useMemo(()=>{ const current=`/login/cli?${searchParams.toString()}`; return `/login?next=${encodeURIComponent(current)}`; },[searchParams]);
  useEffect(()=>{ async function authorize(){ if(!state||!redirectURI){setError("Missing CLI login parameters.");setStatus("Unable to authorize CLI access.");return;} try{const session=await fetchSession();if(!session){router.replace(next);return;}const response=await fetch("/api/auth/cli/authorize",{method:"POST",headers:{"content-type":"application/json"},body:JSON.stringify({state,redirect_uri:redirectURI})});const data=await response.json() as {code?:string;error?:string};if(!response.ok||!data.code)throw new Error(data.error??`HTTP ${response.status}`);window.location.assign(callbackURL(redirectURI,{code:data.code,state}));}catch(err){const message=err instanceof Error?err.message:String(err);setError(message);setStatus("Unable to authorize CLI access.");if(redirectURI)window.location.assign(callbackURL(redirectURI,{error:message,state}));}} void authorize(); },[next,redirectURI,router,state]);
  return (
    <AuthShell nav={<Link href="/">Home</Link>}>
      <section className={styles.card} aria-live="polite">
        <p className={styles.eyebrow}><span className={styles.status} data-failed={error ? "" : undefined} aria-hidden="true" />CLI authorization</p>
        <h1>{status || <Spinner className="size-9" aria-label="Authorizing CLI access" />}</h1>
        <p className={styles.cardCopy}>You will return to the waiting <code>agentbox login</code> command automatically.</p>
        {error && <div className={styles.error} role="alert"><strong>Authorization failed.</strong><span>{error}</span></div>}
      </section>
    </AuthShell>
  );
}
