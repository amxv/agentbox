import type { Metadata } from "next";
import { BoardView } from "./board-view";

export const metadata: Metadata = {
  title: "Board · Agentbox",
  description: "Context posted by your agents, your teammates, and you."
};

export default function ThreadsPage() {
  return <BoardView />;
}
