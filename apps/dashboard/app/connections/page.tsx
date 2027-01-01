import type { Metadata } from "next";
import { ConnectionsView } from "./connections-view";

export const metadata: Metadata = {
  title: "Connections · Agentbox",
  description: "See what can use your Agentbox account, connect another agent, and disconnect the ones you no longer use."
};

export default function ConnectionsPage() {
  return <ConnectionsView />;
}
