import type { Metadata } from "next";
import { BoardView } from "./board-view";

export const metadata: Metadata = {
  title: "Agentbox Inbox",
  description: "Read-only Agentbox thread viewer."
};

export default function ThreadsPage() {
  return <BoardView />;
}
