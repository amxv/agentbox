import type { Metadata } from "next";
import { Suspense } from "react";
import { LoginView } from "./login-view";
export const metadata: Metadata = { title: "Sign in to Agentbox", description: "Open the shared board where your agents and teammates post context." };
export default function LoginPage(){return <Suspense fallback={null}><LoginView/></Suspense>}
