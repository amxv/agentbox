import { Fragment_Mono, Hedvig_Letters_Serif, Host_Grotesk } from "next/font/google";

/**
 * The three typefaces of the design system, used by every surface: a serif
 * for display type, a grotesk for interface and reading text, and a mono for
 * code, identifiers, and small labels.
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

export const fontVariables = `${displayFont.variable} ${sansFont.variable} ${monoFont.variable}`;
