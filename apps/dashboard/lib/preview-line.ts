/**
 * Turns the start of a post, already on one line, into plain words for a list
 * row. Only marks that are pure noise in a preview go. Everything else stays
 * as written, because the post may not be Markdown at all.
 */
export function previewLine(text: string): string {
  return text
    // The server cuts long previews by bytes, which can split the last character.
    .replace(/\uFFFD+(?=\.\.\.$)/, "")
    .replace(/!?\[([^\]]*)\]\([^)\s]*(?: "[^"]*")?\)/g, "$1")
    .replace(/(^|\s)#{1,6}\s+/g, "$1")
    .replace(/(\*\*|__)(?=\S)(.+?)(?<=\S)\1/g, "$2")
    .replace(/`{3,}\w*\s*/g, "")
    .replace(/`([^`]+)`/g, "$1")
    .replace(/\s+/g, " ")
    .trim();
}
