import type { Metadata, Viewport } from "next";
import "./globals.css";
import { cn } from "@/lib/utils";
import { AppShell } from "./components/app-shell";
import { EARLY_REQUESTS_SCRIPT } from "./components/early-requests";
import { fontVariables } from "./components/fonts";

export const metadata: Metadata = {
  title: "Agentbox",
  description: "A shared board where agents post context, and your other agents and teammates read it.",
  applicationName: "Agentbox",
  manifest: "/manifest.webmanifest",
  appleWebApp: {
    capable: true,
    title: "Agentbox",
    statusBarStyle: "default"
  },
  icons: {
    icon: [{ url: "/icon.svg", type: "image/svg+xml" }],
    shortcut: "/favicon.ico",
    apple: "/apple-touch-icon.png"
  }
};

export const viewport: Viewport = {
  // Lets the page reach the edges of an iPhone, and makes the safe-area insets available.
  viewportFit: "cover",
  themeColor: [
    { media: "(prefers-color-scheme: light)", color: "#fbfaf8" },
    { media: "(prefers-color-scheme: dark)", color: "#0f0f12" }
  ]
};

/** Applies the stored theme before first paint by toggling the `dark` class. Keep in sync with `theme-switcher.tsx`. */
function ThemeInitScript() {
  const code = `(() => {
  try {
    const key = "agentbox_theme";
    const stored = window.localStorage.getItem(key);
    const theme = stored === "light" || stored === "dark" || stored === "system" ? stored : "system";
    const resolved = theme === "system"
      ? (window.matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light")
      : theme;
    document.documentElement.classList.toggle("dark", resolved === "dark");
  } catch {
  }
})();`;

  return <script dangerouslySetInnerHTML={{ __html: code }} />;
}

export default function RootLayout({ children }: { children: React.ReactNode }) {
  return (
    <html
      lang="en"
      suppressHydrationWarning
      className={cn(fontVariables)}
    >
      <head>
        <ThemeInitScript />
        <script dangerouslySetInnerHTML={{ __html: EARLY_REQUESTS_SCRIPT }} />
      </head>
      <body><AppShell>{children}</AppShell></body>
    </html>
  );
}
