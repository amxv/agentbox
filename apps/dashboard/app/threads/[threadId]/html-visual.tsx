"use client";

import { Code2Icon, EyeIcon } from "lucide-react";
import { useEffect, useMemo, useRef, useState, useSyncExternalStore, type ReactNode } from "react";
import { Button } from "@/components/ui/button";
import { sanitizeVisualHtml } from "@/lib/visual-html";
import { CopyButton } from "../../components/copy-button";

/**
 * Theme variables an HTML visual may use, mapped to the app's design tokens.
 * The names follow a common agent visual convention (--text, --dim, --line,
 * --card, --accent, --font, --chart-N) so agent-authored visuals render in
 * the reader's palette and switch with the theme.
 */
const THEME_VARIABLES: Record<string, string> = {
  "--font": "--pub-sans",
  "--serif": "--pub-display",
  "--mono": "--pub-mono",
  "--bg": "--pub-bg",
  "--card": "--pub-surface",
  "--wash": "--pub-wash",
  "--text": "--pub-ink",
  "--dim": "--pub-muted",
  "--faint": "--pub-faint",
  "--line": "--pub-line",
  "--line-strong": "--pub-line-strong",
  "--accent": "--pub-accent",
  "--danger": "--pub-danger",
  "--good": "--pub-success",
  "--chart-1": "--chart-1",
  "--chart-2": "--chart-2",
  "--chart-3": "--chart-3",
  "--chart-4": "--chart-4",
  "--chart-5": "--chart-5"
};

/**
 * Defense in depth around the sanitized markup: the frame runs no scripts,
 * forms, or top navigation, and may only load the app's own fonts and inline
 * images, so a visual cannot call out to another server. Links open in a new tab.
 */
const CONTENT_SECURITY_POLICY = "default-src 'none'; style-src 'unsafe-inline'; font-src 'self' data:; img-src 'self' data:";
const SANDBOX = "allow-same-origin allow-popups allow-popups-to-escape-sandbox";

function subscribeTheme(onChange: () => void) {
  const observer = new MutationObserver(onChange);
  observer.observe(document.documentElement, { attributes: true, attributeFilter: ["class"] });
  return () => observer.disconnect();
}

const readDark = () => document.documentElement.classList.contains("dark");
const subscribeNothing = () => () => {};

let fontFaceRules: string | null = null;

/** The app's @font-face rules, so a visual can use the same self-hosted typefaces. */
function readFontFaces() {
  if (fontFaceRules !== null) return fontFaceRules;
  const rules: string[] = [];
  for (const sheet of Array.from(document.styleSheets)) {
    let list: CSSRuleList;
    try {
      list = sheet.cssRules;
    } catch {
      continue;
    }
    for (const rule of Array.from(list)) {
      if (rule instanceof CSSFontFaceRule) rules.push(rule.cssText);
    }
  }
  fontFaceRules = rules.join("\n");
  return fontFaceRules;
}

function buildDocument(html: string, dark: boolean) {
  const computed = getComputedStyle(document.documentElement);
  const variables = Object.entries(THEME_VARIABLES)
    .map(([name, source]) => `${name}:${computed.getPropertyValue(source).trim()};`)
    .join("");
  return `<!doctype html><html><head><meta charset="utf-8">` +
    `<meta http-equiv="Content-Security-Policy" content="${CONTENT_SECURITY_POLICY}">` +
    `<base target="_blank"><style>${readFontFaces()}` +
    `:root{${variables}color-scheme:${dark ? "dark" : "light"}}` +
    `html,body{margin:0;padding:0;background:transparent}` +
    `body{font:14px/1.5 var(--font);color:var(--text);-webkit-font-smoothing:antialiased;overflow:hidden}` +
    `#visual-root{display:flow-root}a{color:var(--accent)}img,svg{max-width:100%}` +
    `</style></head><body><div id="visual-root">${html}</div></body></html>`;
}

function VisualFrame({ html, title }: { html: string; title: string }) {
  const frameRef = useRef<HTMLIFrameElement>(null);
  const [height, setHeight] = useState(0);
  const mounted = useSyncExternalStore(subscribeNothing, () => true, () => false);
  const dark = useSyncExternalStore(subscribeTheme, readDark, () => false);
  const cleanHtml = useMemo(() => sanitizeVisualHtml(html), [html]);
  const srcDoc = useMemo(() => (mounted ? buildDocument(cleanHtml, dark) : ""), [mounted, cleanHtml, dark]);

  useEffect(() => {
    const frame = frameRef.current;
    if (!frame || !srcDoc) return;
    let observer: ResizeObserver | null = null;

    function measure() {
      const root = frame?.contentDocument?.getElementById("visual-root");
      if (root) setHeight(Math.ceil(root.getBoundingClientRect().height));
    }

    function attach() {
      const doc = frame?.contentDocument;
      const root = doc?.getElementById("visual-root");
      if (!doc || !root) return;
      measure();
      observer?.disconnect();
      observer = new ResizeObserver(measure);
      observer.observe(root);
      void doc.fonts?.ready.then(measure).catch(() => undefined);
    }

    frame.addEventListener("load", attach);
    attach();
    return () => {
      frame.removeEventListener("load", attach);
      observer?.disconnect();
    };
  }, [srcDoc]);

  if (!mounted) return <div className="agentbox-visual-frame" style={{ height: 160 }} aria-hidden="true" />;

  return (
    <iframe
      ref={frameRef}
      className="agentbox-visual-frame"
      title={title || "HTML visual"}
      sandbox={SANDBOX}
      srcDoc={srcDoc}
      style={{ height: height || 160 }}
      loading="lazy"
    />
  );
}

/**
 * An `html` fenced block, rendered from an allowlist of HTML and SVG (see
 * lib/visual-html.ts). A fence with a title (```html Title) is an
 * intentional visual and renders by default; an untitled fence shows its
 * source first and can be previewed.
 */
export function HtmlVisualBlock({
  html,
  title,
  codeView
}: {
  html: string;
  title?: string;
  /** The highlighted source, shown in code mode. */
  codeView: ReactNode;
}) {
  const [showCode, setShowCode] = useState(!title);
  const label = title?.trim() || "HTML";

  return (
    <figure className="agentbox-visual" data-mode={showCode ? "code" : "visual"}>
      <figcaption className="agentbox-visual-caption">
        <span className="agentbox-visual-title" title={label}>{label}</span>
        <span className="flex shrink-0 items-center gap-0.5">
          <Button
            type="button"
            size="xs"
            variant="ghost"
            aria-pressed={showCode}
            onClick={() => setShowCode((value) => !value)}
            title={showCode ? "Show rendered HTML" : "Show HTML source"}
          >
            {showCode ? <EyeIcon data-icon="inline-start" /> : <Code2Icon data-icon="inline-start" />}
            {showCode ? "Preview" : "Code"}
          </Button>
          <CopyButton value={html} label="Copy HTML" size="icon-xs" />
        </span>
      </figcaption>
      {showCode ? codeView : (
        <div className="agentbox-visual-body">
          <VisualFrame html={html} title={label} />
        </div>
      )}
    </figure>
  );
}
