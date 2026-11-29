import type { ReactNode } from "react";
import Link from "next/link";
import { PublicHeader, PublicPage, publicRepoUrl } from "../components/public-shell";
import styles from "./auth.module.css";

/**
 * Frame shared by every account and authorization task: the public header, a
 * single centered column, and a quiet row of links underneath.
 */
export function AuthShell({
  children,
  nav,
  footer
}: {
  children: ReactNode;
  /** Header links for this task. */
  nav: ReactNode;
  /** Replaces the default links under the form. */
  footer?: ReactNode;
}) {
  return (
    <PublicPage>
      <PublicHeader>{nav}</PublicHeader>
      <main className={styles.main}>
        <div className={styles.column}>{children}</div>
      </main>
      <footer className={styles.footer}>
        {footer ?? (
          <>
            <Link href="/setup">Self-host Agentbox</Link>
            <a href={publicRepoUrl} target="_blank" rel="noopener noreferrer">GitHub</a>
          </>
        )}
      </footer>
    </PublicPage>
  );
}
