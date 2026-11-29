import { Fragment_Mono, Hedvig_Letters_Serif, Host_Grotesk } from "next/font/google";

/**
 * Typefaces for the public surfaces (landing, setup, account flows, shared
 * threads). They are loaded here rather than in the root layout so signed-in
 * panel routes never download them.
 */
const displayFont = Hedvig_Letters_Serif({
  variable: "--font-pub-display",
  subsets: ["latin"],
  weight: "400",
  display: "swap"
});

const sansFont = Host_Grotesk({
  variable: "--font-pub-sans",
  subsets: ["latin"],
  weight: "variable",
  display: "swap"
});

const monoFont = Fragment_Mono({
  variable: "--font-pub-mono",
  subsets: ["latin"],
  weight: "400",
  display: "swap"
});

export const publicFontVariables = `${displayFont.variable} ${sansFont.variable} ${monoFont.variable}`;
