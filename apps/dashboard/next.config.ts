import type { NextConfig } from "next";

const backendUrl = process.env.AGENTBOX_BACKEND_URL ?? process.env.AGENTBOX_GO_BACKEND_URL;

const nextConfig: NextConfig = {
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
