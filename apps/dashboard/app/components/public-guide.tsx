import type { CSSProperties, ReactNode } from "react";
import { cn } from "@/lib/utils";
import { PublicCopyButton } from "./public-copy-button";
import { publicStyles } from "./public-shell";
import styles from "./public-guide.module.css";

/** Class names for guide pieces that pages place themselves. */
export const guideStyles = {
  copy: styles.copy,
  quiet: styles.quiet,
  actions: styles.actions
};

/** Opening of a public guide: label, large title, then a summary beside its actions. */
export function GuideHero({
  label,
  title,
  children,
  actions
}: {
  label: string;
  /** Wrap each intended line in a span; `guideStyles.quiet` mutes one. */
  title: ReactNode;
  /** The summary paragraph. */
  children: ReactNode;
  actions: ReactNode;
}) {
  return (
    <section className={cn(publicStyles.container, styles.hero)}>
      <p className={publicStyles.label}>{label}</p>
      <h1>{title}</h1>
      <div className={styles.heroFoot}>
        <p>{children}</p>
        <div className={styles.actions}>{actions}</div>
      </div>
    </section>
  );
}

/** A row of short numbered statements. */
export function GuideFacts({
  items,
  columns = 3,
  className,
  label
}: {
  items: { number: string; title: string; body: string }[];
  columns?: number;
  className?: string;
  label: string;
}) {
  return (
    <section
      className={cn(styles.facts, className)}
      style={{ "--fact-columns": columns } as CSSProperties}
      aria-label={label}
    >
      {items.map((item) => (
        <article key={item.number}>
          <span>{item.number}</span>
          <h3>{item.title}</h3>
          <p>{item.body}</p>
        </article>
      ))}
    </section>
  );
}

/** Heading for a numbered part of a public guide. */
export function GuideHead({
  number,
  label,
  title,
  summary
}: {
  number?: string;
  label: string;
  title: string;
  summary?: string;
}) {
  return (
    <header className={styles.head}>
      <p className={publicStyles.label}>{number ? <span>{number}</span> : null}{label}</p>
      <h2>{title}</h2>
      {summary ? <p>{summary}</p> : null}
    </header>
  );
}

/** One instruction beside the commands that carry it out. */
export function GuideStep({
  number,
  title,
  body,
  code
}: {
  number: string;
  title: string;
  body: string;
  code: string;
}) {
  return (
    <section className={styles.step}>
      <div>
        <span>{number}</span>
        <h3>{title}</h3>
        <p>{body}</p>
      </div>
      <CodeBlock code={code} />
    </section>
  );
}

export function CodeBlock({ code }: { code: string }) {
  return (
    <div className={styles.code}>
      <PublicCopyButton className={styles.copy} value={code} />
      <pre>{code}</pre>
    </div>
  );
}

/** Final call to action of a guide. */
export function GuideClosing({ title, children }: { title: ReactNode; children: ReactNode }) {
  return (
    <section className={cn(publicStyles.container, styles.closing)}>
      <h2>{title}</h2>
      <div className={styles.actions}>{children}</div>
    </section>
  );
}
