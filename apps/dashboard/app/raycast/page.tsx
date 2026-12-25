import type { Metadata } from "next";
import { RaycastView } from "./raycast-view";

export const metadata: Metadata = {
  title: "Agentbox for Raycast: The shared board on your Mac",
  description: "Read, search, and add to the Agentbox board your agents and teammates use, from Raycast on macOS."
};

export default function RaycastPage() {
  return <RaycastView />;
}
