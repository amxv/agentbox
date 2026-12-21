/**
 * Hand-off for the iPhone "Open in Agentbox" Shortcut.
 *
 * iOS cannot route a tapped https link into a Home Screen web app, and the
 * undocumented `webapp://` launcher opens the app at its start URL, dropping
 * the path. The Shortcut therefore copies the agentbox link before launching
 * the app, and the app offers to open the copied link. iOS only lets a page
 * read the clipboard after a tap, so this is a button rather than automatic.
 */

/** The in-app path of a copied dashboard link, or null when the text is not a link to this dashboard. */
export function copiedDashboardPath(text: string, origin: string): string | null {
  const trimmed = text.trim();
  if (!trimmed || /\s/.test(trimmed)) return null;
  let url: URL;
  try {
    url = new URL(trimmed);
  } catch {
    return null;
  }
  if (url.username || url.password || url.origin !== new URL(origin).origin) return null;
  return `${url.pathname}${url.search}${url.hash}`;
}

/** True only inside an iPhone or iPad Home Screen web app, where the Shortcut lands. */
export function isIosHomeScreenApp(env: { userAgent: string; standalone?: boolean }): boolean {
  return env.standalone === true && /\b(iPhone|iPad|iPod)\b/.test(env.userAgent);
}
