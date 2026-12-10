/**
 * Splits a long Markdown document into sections the reader can render
 * progressively, so opening a long message never blocks input. Splits happen
 * only before h1/h2 headings outside code fences. Documents using reference-style links or footnotes,
 * which resolve across the whole text, render in one pass.
 */
const SECTION_SPLIT_THRESHOLD = 12_000;
const SECTION_MIN_LENGTH = 3_000;

export function splitMarkdownSections(body: string): string[] {
  if (body.length < SECTION_SPLIT_THRESHOLD) return [body];
  if (/^ {0,3}\[[^\]]+\]:\s*\S/m.test(body) || /\[\^[^\]\s]+\]/.test(body)) return [body];
  const sections: string[] = [];
  let current: string[] = [];
  let currentLength = 0;
  let fence: string | null = null;
  for (const line of body.split("\n")) {
    const fenceMatch = /^ {0,3}(`{3,}|~{3,})/.exec(line);
    if (fenceMatch) {
      if (fence === null) fence = fenceMatch[1];
      else if (fenceMatch[1][0] === fence[0] && fenceMatch[1].length >= fence.length && line.trim() === fenceMatch[1]) fence = null;
    }
    if (fence === null && !fenceMatch && /^#{1,2}\s/.test(line) && currentLength >= SECTION_MIN_LENGTH) {
      sections.push(current.join("\n"));
      current = [];
      currentLength = 0;
    }
    current.push(line);
    currentLength += line.length + 1;
  }
  if (current.length) sections.push(current.join("\n"));
  return sections;
}
