"use client";

import {
  createContext,
  type ReactNode,
  useContext,
  useEffect,
  useMemo,
  useState
} from "react";
import type { SavedPerson } from "@/lib/offline-store";
import { clearCache } from "./api-cache";
import { keepNotifications } from "./notifications";
import { clearShownThreads } from "./reader-state";
import { awaitNewPerson, confirmPerson, recallPerson, setUpSavedPages } from "./saved-copies";
import { fetchSession, type AuthContext } from "./session";
import { clearDrafts } from "./use-post-draft";

type PanelSessionState = {
  auth: SavedPerson | null;
  loading: boolean;
  clear: () => void;
};

type Session = {
  auth: SavedPerson | null;
  /** The server said so. Otherwise it could not be asked, and this is who was signed in before. */
  confirmed: boolean;
};

const PanelSessionContext = createContext<PanelSessionState | null>(null);

/** How long to wait before asking again after a session check that got no answer. */
const RETRY_INTERVAL_MS = 30_000;
/** What the service worker needs can wait until the first screen has its data. */
const SERVICE_WORKER_DELAY_MS = 1_500;

/** Kept for as long as the tab is open. Being signed out is not kept, because signing in doesn't reload the page. */
let signedIn: SavedPerson | undefined;
let pendingSession: Promise<Session> | null = null;

function asPerson({ user_id, user_display_name, actor_name, is_owner }: AuthContext): SavedPerson | null {
  return user_id ? { user_id, user_display_name, actor_name, is_owner } : null;
}

async function checkSession(): Promise<Session> {
  let auth: AuthContext | null;
  try {
    auth = await fetchSession();
  } catch {
    return { auth: await recallPerson(), confirmed: false };
  }
  const person = auth && asPerson(auth);
  if (person) {
    signedIn = person;
    void clearDrafts(person.user_id);
    void confirmPerson(person);
  }
  return { auth: person, confirmed: true };
}

function loadSession() {
  if (signedIn) return Promise.resolve<Session>({ auth: signedIn, confirmed: true });
  pendingSession ??= checkSession().finally(() => { pendingSession = null; });
  return pendingSession;
}

/** Call it after signing in, before anything else loads. Another person may have used this tab. */
export function startNewSession() {
  signedIn = undefined;
  pendingSession = null;
  clearCache();
  clearShownThreads();
  void awaitNewPerson();
}

export function PanelSessionProvider({ children }: { children: ReactNode }) {
  const [auth, setAuth] = useState<SavedPerson | null>(signedIn ?? null);
  const [loading, setLoading] = useState(signedIn === undefined);
  const [confirmed, setConfirmed] = useState(signedIn !== undefined);

  useEffect(() => {
    if (confirmed) return;
    let active = true;
    async function load() {
      const session = await loadSession();
      if (!active) return;
      setAuth(session.auth);
      setConfirmed(session.confirmed);
      setLoading(false);
    }
    void load();
    const retry = () => { void load(); };
    const timer = window.setInterval(retry, RETRY_INTERVAL_MS);
    window.addEventListener("online", retry);
    return () => {
      active = false;
      window.clearInterval(timer);
      window.removeEventListener("online", retry);
    };
  }, [confirmed]);

  const userId = confirmed ? auth?.user_id : undefined;
  useEffect(() => {
    if (!userId) return;
    const timer = window.setTimeout(() => {
      void setUpSavedPages();
      void keepNotifications(userId);
    }, SERVICE_WORKER_DELAY_MS);
    return () => window.clearTimeout(timer);
  }, [userId]);

  const value = useMemo<PanelSessionState>(() => ({
    auth,
    loading,
    clear() {
      signedIn = undefined;
      setAuth(null);
      setLoading(false);
    }
  }), [auth, loading]);

  return (
    <PanelSessionContext.Provider value={value}>
      {children}
    </PanelSessionContext.Provider>
  );
}

export function usePanelSession() {
  const context = useContext(PanelSessionContext);
  if (!context) throw new Error("usePanelSession must be used within PanelSessionProvider.");
  return context;
}
