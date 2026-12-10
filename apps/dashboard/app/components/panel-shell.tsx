import type { ReactNode } from "react";
import { Separator } from "@/components/ui/separator";
import { cn } from "@/lib/utils";

/** The page column shared with the public surfaces: 1180px of content inside a fluid gutter. */
export const panelContainer = "mx-auto w-full max-w-[calc(1180px+2*var(--pub-gutter))] px-(--pub-gutter)";

export function PanelPage({ children, className }: { children: ReactNode; className?: string }) {
  return (
    <div data-panel-root className={cn("min-h-svh bg-background text-foreground", className)}>
      {children}
    </div>
  );
}

export function PanelMain({
  children,
  className
}: {
  children: ReactNode;
  className?: string;
}) {
  return (
    <main
      className={cn(
        panelContainer,
        "flex min-w-0 flex-1 flex-col gap-7 pt-6 pb-20 sm:gap-8 sm:pt-9 lg:pt-10",
        className
      )}
    >
      {children}
    </main>
  );
}

export function PanelHeader({
  eyebrow,
  title,
  description,
  actions,
  aside,
  className
}: {
  eyebrow?: string;
  title: ReactNode;
  description?: ReactNode;
  actions?: ReactNode;
  aside?: ReactNode;
  className?: string;
}) {
  return (
    <header
      className={cn(
        "panel-enter grid min-w-0 gap-5 border-b pb-6 sm:pb-7 lg:grid-cols-[minmax(0,1fr)_auto] lg:items-end lg:gap-10",
        className
      )}
    >
      <div className="flex min-w-0 flex-col gap-3.5">
        <div className="flex flex-col gap-2.5">
          {eyebrow ? <PanelEyebrow>{eyebrow}</PanelEyebrow> : null}
          <h1 className="max-w-4xl font-heading text-[1.85rem] leading-[1.08] font-normal tracking-[-0.03em] text-balance break-words sm:text-[2.2rem]">
            {title}
          </h1>
        </div>
        {description ? (
          <div className="max-w-2xl text-[14.5px]/relaxed text-muted-foreground text-pretty">
            {description}
          </div>
        ) : null}
        {actions ? <div className="flex min-w-0 flex-wrap items-center gap-2 pt-1">{actions}</div> : null}
      </div>
      {aside ? <div className="min-w-0 lg:max-w-md">{aside}</div> : null}
    </header>
  );
}

/** Small mono label, the same treatment as labels on the public pages. */
export function PanelEyebrow({ children, className }: { children: ReactNode; className?: string }) {
  return (
    <p className={cn("font-mono text-[11.5px] leading-snug tracking-[0.04em] text-muted-foreground uppercase", className)}>
      {children}
    </p>
  );
}

export function MetricStrip({
  items,
  className
}: {
  items: Array<{ label: string; value: ReactNode; detail?: ReactNode }>;
  className?: string;
}) {
  return (
    <dl className={cn("grid min-w-0 grid-cols-2 border-y", className)}>
      {items.map((item, index) => (
        <div
          className={cn(
            "flex min-w-0 flex-col gap-1.5 py-3 pr-4 sm:py-4",
            index % 2 === 1 && "border-l pl-4 sm:pl-6",
            index > 1 && "border-t"
          )}
          key={`${item.label}-${index}`}
        >
          <dt className="font-mono text-[11px] tracking-[0.05em] text-muted-foreground uppercase">
            {item.label}
          </dt>
          <dd className="font-heading text-xl leading-tight font-normal tracking-[-0.02em] break-words sm:text-[1.45rem]">{item.value}</dd>
          {item.detail ? <span className="text-[13px]/relaxed text-muted-foreground">{item.detail}</span> : null}
        </div>
      ))}
    </dl>
  );
}

export function SectionIntro({
  eyebrow,
  title,
  description,
  actions,
  className
}: {
  eyebrow?: string;
  title: ReactNode;
  description?: ReactNode;
  actions?: ReactNode;
  className?: string;
}) {
  return (
    <div className={cn("flex flex-col gap-4 border-b px-5 pb-5 sm:flex-row sm:items-end sm:justify-between", className)}>
      <div className="flex min-w-0 flex-col gap-2.5">
        {eyebrow ? <PanelEyebrow>{eyebrow}</PanelEyebrow> : null}
        <h2 className="font-heading text-[1.35rem] leading-tight font-normal tracking-[-0.025em] text-balance sm:text-[1.5rem]">{title}</h2>
        {description ? <p className="max-w-2xl text-sm/relaxed text-muted-foreground text-pretty">{description}</p> : null}
      </div>
      {actions ? <div className="flex shrink-0 flex-wrap items-center gap-2">{actions}</div> : null}
    </div>
  );
}

export function MonoValue({ children, className }: { children: ReactNode; className?: string }) {
  return (
    <code className={cn("font-mono text-xs break-all text-muted-foreground", className)}>
      {children}
    </code>
  );
}

export function DetailRow({
  label,
  value,
  className
}: {
  label: ReactNode;
  value: ReactNode;
  className?: string;
}) {
  return (
    <div className={cn("grid min-w-0 gap-2 border-t py-4 first:border-t-0 sm:grid-cols-[11rem_minmax(0,1fr)] sm:gap-5", className)}>
      <dt className="font-mono text-[11px] tracking-[0.05em] text-muted-foreground uppercase">{label}</dt>
      <dd className="min-w-0 text-sm/relaxed text-foreground">{value}</dd>
    </div>
  );
}

export function PanelDivider({ label }: { label?: string }) {
  return (
    <div className="flex items-center gap-4 py-2" aria-hidden={!label}>
      <Separator className="flex-1" />
      {label ? <span className="font-mono text-[11px] tracking-[0.05em] text-muted-foreground uppercase">{label}</span> : null}
      <Separator className="flex-1" />
    </div>
  );
}
