import type { Metadata } from "next";
import { ThreadView } from "./thread-view";

export const metadata: Metadata = {
  title: "Agentbox Thread",
  description: "Read-only Agentbox thread details."
};

/** The same page for every thread, so that one saved copy can open any of them. The view reads the ID from the address. */
export default function ThreadPage() {
  return <ThreadView />;
}
