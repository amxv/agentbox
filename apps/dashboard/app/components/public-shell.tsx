import type { ReactNode } from "react";
import Link from "next/link";
import { cn } from "@/lib/utils";
import { AgentboxLogo } from "./agentbox-logo";
import { publicFontVariables } from "./public-fonts";
import { ThemeSwitcher } from "./theme-switcher";
import styles from "./public-shell.module.css";

export const publicRepoUrl = "https://github.com/amxv/agentbox";

/** Class names shared by every public page: buttons, links, and small labels. */
export const publicStyles = {
  container: styles.container,
  pill: styles.pill,
  pillSmall: styles.pillSmall,
  pillQuiet: styles.pillQuiet,
  textLink: styles.textLink,
  label: styles.label,
  arrow: styles.arrow
};

/**
 * Root of a public page. Owns the public typefaces and color tokens, and
 * remaps the panel design tokens so shared components (theme switcher,
 * message rendering) inherit the public palette inside it.
 */
export function PublicPage({ children, className }: { children: ReactNode; className?: string }) {
  return <div data-public-root="" className={cn(publicFontVariables, styles.page, className)}>{children}</div>;
}

export function PublicHeader({
  children,
  label,
  action
}: {
  /** Navigation links. */
  children?: ReactNode;
  /** A short descriptor shown beside the wordmark, such as "Shared thread". */
  label?: string;
  /** The single emphasized control at the end of the header. */
  action?: ReactNode;
}) {
  return (
    <header className={styles.header}>
      <div className={cn(styles.container, styles.headerInner)}>
        <Link className={styles.brand} href="/" aria-label="Agentbox home">
          <AgentboxLogo className={styles.mark} />
          <span>Agentbox</span>
        </Link>
        {label ? <span className={styles.brandLabel}>{label}</span> : null}
        <nav className={styles.nav} aria-label="Primary navigation">
          {children ? <div className={styles.navLinks}>{children}</div> : null}
          <ThemeSwitcher compact />
          {action}
        </nav>
      </div>
    </header>
  );
}

export function PublicFooter({ children, note }: { children?: ReactNode; note?: string }) {
  return (
    <footer className={cn(styles.container, styles.footer)}>
      <Link className={styles.brand} href="/" aria-label="Agentbox home">
        <AgentboxLogo className={styles.mark} />
        <span>Agentbox</span>
      </Link>
      {note ? <p>{note}</p> : null}
      {children ? <nav aria-label="Footer navigation">{children}</nav> : null}
    </footer>
  );
}

/** A small diagonal arrow that nudges on hover of its parent link. */
export function LinkArrow() {
  return (
    <svg className={styles.arrow} viewBox="0 0 12 12" width="11" height="11" aria-hidden="true">
      <path d="M2.5 9.5 9.5 2.5M4 2.5h5.5V8" fill="none" stroke="currentColor" strokeWidth="1.25" strokeLinecap="round" strokeLinejoin="round" />
    </svg>
  );
}
