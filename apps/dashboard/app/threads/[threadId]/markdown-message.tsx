"use client";

import { memo, startTransition, useEffect, useMemo, useState, type ComponentPropsWithoutRef } from "react";
import hljs from "highlight.js/lib/core";
import bash from "highlight.js/lib/languages/bash";
import css from "highlight.js/lib/languages/css";
import go from "highlight.js/lib/languages/go";
import javascript from "highlight.js/lib/languages/javascript";
import json from "highlight.js/lib/languages/json";
import markdown from "highlight.js/lib/languages/markdown";
import python from "highlight.js/lib/languages/python";
import rust from "highlight.js/lib/languages/rust";
import typescript from "highlight.js/lib/languages/typescript";
import xml from "highlight.js/lib/languages/xml";
import ReactMarkdown from "react-markdown";
import rehypeRaw from "rehype-raw";
import rehypeSanitize, { defaultSchema } from "rehype-sanitize";
import remarkGfm from "remark-gfm";
import { CopyButton } from "../../components/copy-button";
import { splitMarkdownSections } from "@/lib/markdown-sections";
import { HtmlVisualBlock } from "./html-visual";
import { MermaidDiagram } from "./mermaid-diagram";

let languagesRegistered = false;

function registerLanguages() {
  if (languagesRegistered) return;
  hljs.registerLanguage("bash", bash);
  hljs.registerLanguage("css", css);
  hljs.registerLanguage("go", go);
  hljs.registerLanguage("javascript", javascript);
  hljs.registerLanguage("json", json);
  hljs.registerLanguage("markdown", markdown);
  hljs.registerLanguage("python", python);
  hljs.registerLanguage("rust", rust);
  hljs.registerLanguage("typescript", typescript);
  hljs.registerLanguage("xml", xml);
  languagesRegistered = true;
}

const languageAliases: Record<string, string> = {
  sh: "bash",
  shell: "bash",
  shellscript: "bash",
  "shell-session": "bash",
  console: "bash",
  terminal: "bash",
  zsh: "bash",
  js: "javascript",
  jsx: "javascript",
  ts: "typescript",
  tsx: "typescript",
  py: "python",
  rs: "rust",
  html: "xml",
  svg: "xml",
  md: "markdown"
};

type HastNode = {
  type: string;
  value?: string;
  tagName?: string;
  properties?: Record<string, unknown>;
  children?: HastNode[];
};

function hastText(node: HastNode | undefined): string {
  if (!node) return "";
  if (node.type === "text") return node.value ?? "";
  return (node.children ?? []).map(hastText).join("");
}

function languageOf(className: unknown) {
  const classes = Array.isArray(className) ? className.map(String) : typeof className === "string" ? className.split(/\s+/) : [];
  const match = classes.map((value) => /^language-([\w-]+)$/.exec(value)?.[1]).find(Boolean);
  return match ? match.toLowerCase() : null;
}

/** Keeps a fence's info string after the language (```html Title) as a `data-meta` attribute. */
function remarkCodeMeta() {
  return (tree: { children?: unknown[] }) => {
    const visit = (node: { type?: string; meta?: string | null; data?: Record<string, unknown>; children?: unknown[] }) => {
      if (node.type === "code" && node.meta) {
        node.data = { ...node.data, hProperties: { ...(node.data?.hProperties as object | undefined), dataMeta: node.meta } };
      }
      node.children?.forEach((child) => visit(child as typeof node));
    };
    visit(tree);
  };
}

/**
 * Raw HTML in Markdown is rendered through GitHub's sanitization rules:
 * formatting, tables, details, images, and links survive; scripts, styles,
 * event handlers, and frames do not. Rich HTML belongs in an `html` fence,
 * which renders in an isolated frame instead.
 */
const sanitizeSchema = {
  ...defaultSchema,
  tagNames: [...(defaultSchema.tagNames ?? []), "mark"],
  strip: [...(defaultSchema.strip ?? []), "style"],
  attributes: {
    ...defaultSchema.attributes,
    code: [...(defaultSchema.attributes?.code ?? []), "dataMeta"]
  }
};

function HighlightedCode({ code, language }: { code: string; language: string | null }) {
  registerLanguages();
  const supported = language && hljs.getLanguage(language);
  const highlighted = supported ? hljs.highlight(code, { language, ignoreIllegals: true }).value : null;
  return (
    <pre className="agentbox-code-block">
      {highlighted ? (
        <code
          className={`hljs${language ? ` language-${language}` : ""}`}
          dangerouslySetInnerHTML={{ __html: highlighted }}
        />
      ) : (
        <code>{code}</code>
      )}
    </pre>
  );
}

function CodeBlock({ node }: ComponentPropsWithoutRef<"pre"> & { node?: HastNode }) {
  const codeNode = node?.children?.find((child) => child.type === "element" && child.tagName === "code");
  const code = hastText(codeNode ?? node).replace(/\n$/, "");
  const rawLanguage = languageOf(codeNode?.properties?.className);
  const language = rawLanguage ? languageAliases[rawLanguage] ?? rawLanguage : null;
  const meta = typeof codeNode?.properties?.dataMeta === "string" ? codeNode.properties.dataMeta.trim() : "";

  if (language === "mermaid") return <MermaidDiagram chart={code} />;

  if (rawLanguage === "html" || rawLanguage === "svg") {
    return <HtmlVisualBlock html={code} title={meta} codeView={<HighlightedCode code={code} language={language} />} />;
  }

  return (
    <div className="agentbox-code-card">
      <div className="agentbox-code-toolbar">
        <span>{meta || language || "code"}</span>
        <CopyButton value={code} label="Copy code" size="icon-xs" />
      </div>
      <HighlightedCode code={code} language={language} />
    </div>
  );
}

function InlineCode({ className, children, ...props }: ComponentPropsWithoutRef<"code"> & { node?: unknown }) {
  delete (props as { node?: unknown }).node;
  return (
    <code className={className ? `agentbox-inline-code ${className}` : "agentbox-inline-code"} {...props}>
      {children}
    </code>
  );
}

function MarkdownTable({ className, node: _node, ...props }: ComponentPropsWithoutRef<"table"> & { node?: unknown }) {
  void _node;
  return (
    <div className="agentbox-table-wrap">
      <table className={className} {...props} />
    </div>
  );
}

const remarkPlugins = [remarkGfm, remarkCodeMeta];
const rehypePlugins = [[rehypeSanitize, sanitizeSchema]] as const;
const rehypePluginsWithRaw = [rehypeRaw, [rehypeSanitize, sanitizeSchema]] as const;
const components = { pre: CodeBlock, code: InlineCode, table: MarkdownTable };

/**
 * Raw HTML outside code needs a second HTML parse (rehype-raw), which is the
 * most expensive step for long documents. Skip it when the prose has no tags.
 */
function hasRawHtml(body: string) {
  const prose = body.replace(/^(`{3,}|~{3,})[^\n]*\n[\s\S]*?^\1[ \t]*$/gm, "").replace(/`[^`\n]*`/g, "");
  return /<\/?[a-zA-Z][^>]*>|<!--/.test(prose);
}

const INITIAL_SECTIONS = 2;
const SECTIONS_PER_BATCH = 3;

const MarkdownSection = memo(function MarkdownSection({ source }: { source: string }) {
  return (
    <ReactMarkdown
      remarkPlugins={remarkPlugins}
      rehypePlugins={(hasRawHtml(source) ? rehypePluginsWithRaw : rehypePlugins) as never}
      components={components}
    >
      {source}
    </ReactMarkdown>
  );
});

function scheduleIdle(callback: () => void) {
  if (typeof window.requestIdleCallback === "function") {
    const id = window.requestIdleCallback(callback, { timeout: 120 });
    return () => window.cancelIdleCallback(id);
  }
  const id = window.setTimeout(callback, 16);
  return () => window.clearTimeout(id);
}

/** Memoized on the body: parsing a long document must not repeat on unrelated thread state changes. */
export const MarkdownMessage = memo(function MarkdownMessage({ body }: { body: string }) {
  const sections = useMemo(() => splitMarkdownSections(body), [body]);
  const [progress, setProgress] = useState({ body, count: INITIAL_SECTIONS });
  const count = progress.body === body ? progress.count : INITIAL_SECTIONS;
  if (progress.body !== body) setProgress({ body, count: INITIAL_SECTIONS });

  useEffect(() => {
    if (count >= sections.length) return;
    return scheduleIdle(() => {
      startTransition(() => setProgress((current) => (
        current.body === body ? { body, count: current.count + SECTIONS_PER_BATCH } : current
      )));
    });
  }, [body, count, sections.length]);

  return (
    <div className="agentbox-markdown">
      {sections.slice(0, count).map((source, index) => <MarkdownSection key={index} source={source} />)}
    </div>
  );
});
