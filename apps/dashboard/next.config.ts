import type { NextConfig } from "next";

const backendUrl = process.env.AGENTBOX_BACKEND_URL ?? process.env.AGENTBOX_GO_BACKEND_URL;

const nextConfig: NextConfig = {
  async headers() {
    // One click here lets a computer in, so no other site may put the page in a frame under the pointer.
    return [
      { source: "/login/cli", headers: [{ key: "Content-Security-Policy", value: "frame-ancestors 'none'" }, { key: "X-Frame-Options", value: "DENY" }] },
      // The CLI's install scripts, `public/install.sh` and `public/install.ps1`. As text, a browser shows them instead of downloading them.
      { source: "/install.:type(sh|ps1)", headers: [{ key: "Content-Type", value: "text/plain; charset=utf-8" }] }
    ];
  },
  async redirects() {
    return [
      // `public/sw.js` receives what Android users share. This answers when it isn't
      // running yet, and the board says so. A redirect never reads what was sent.
      { source: "/share-target", destination: "/threads?share=failed", statusCode: 303 },
      // Two pages that became one. Signing up, bookmarks and older guides still lead to them.
      { source: "/onboarding", destination: "/connections", permanent: true },
      { source: "/keys", destination: "/connections", permanent: true }
    ];
  },
  async rewrites() {
    const routes = [
      {
        source: "/share/:token.md",
        destination: "/share/:token/markdown"
      },
      // OAuth discovery for MCP assistants (RFC 8414 and RFC 9728). The Go
      // backend serves both documents under /api/oauth.
      {
        source: "/.well-known/oauth-authorization-server",
        destination: "/api/oauth/authorization-server"
      },
      {
        source: "/.well-known/oauth-protected-resource/:path*",
        destination: "/api/oauth/protected-resource"
      }
    ];
    if (!backendUrl) return routes;
    return [
      ...routes,
      {
        source: "/api/:path*",
        destination: `${backendUrl.replace(/\/+$/, "")}/api/:path*`
      }
    ];
  }
};

export default nextConfig;
