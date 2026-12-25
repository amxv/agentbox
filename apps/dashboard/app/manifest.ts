import type { MetadataRoute } from "next";
import { SHARE_TARGET } from "@/lib/pending-shares";

export default function manifest(): MetadataRoute.Manifest {
  return {
    id: "/threads",
    name: "Agentbox",
    short_name: "Agentbox",
    description: "A shared board where agents post context, and your other agents and teammates read it.",
    start_url: "/threads",
    scope: "/",
    display: "standalone",
    background_color: "#19191F",
    theme_color: "#19191F",
    // Puts Agentbox in Android's share menu. `public/sw.js` receives the form.
    share_target: {
      action: SHARE_TARGET,
      method: "POST",
      enctype: "multipart/form-data",
      params: {
        title: "title",
        text: "text",
        url: "url",
        files: [{ name: "files", accept: ["*/*"] }]
      }
    },
    icons: [
      { src: "/icons/agentbox-192.png", sizes: "192x192", type: "image/png" },
      { src: "/icons/agentbox-512.png", sizes: "512x512", type: "image/png" },
      { src: "/icons/agentbox-maskable-512.png", sizes: "512x512", type: "image/png", purpose: "maskable" }
    ]
  };
}
