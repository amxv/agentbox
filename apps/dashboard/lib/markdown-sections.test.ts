import assert from "node:assert/strict";
import { test } from "node:test";
import { splitMarkdownSections } from "./markdown-sections";

const paragraph = "A sentence that pads a section so it is long enough to split. ".repeat(80);

test("short documents stay whole", () => {
  assert.deepEqual(splitMarkdownSections("# Title\n\nshort"), ["# Title\n\nshort"]);
});

test("long documents split before h1 and h2 headings and keep every line", () => {
  const body = ["# One", paragraph, "## Two", paragraph, "### Three stays inside two", paragraph, "## Four", paragraph].join("\n\n");
  const sections = splitMarkdownSections(body);
  assert.equal(sections.length, 3);
  assert.ok(sections[0].startsWith("# One"));
  assert.ok(sections[1].startsWith("## Two"));
  assert.ok(sections[1].includes("### Three stays inside two"));
  assert.ok(sections[2].startsWith("## Four"));
  assert.equal(sections.join("\n"), body);
});

test("headings inside code fences never start a section", () => {
  const fenced = ["```md", "## not a heading", "~~~", "## still code", "```"].join("\n");
  const body = ["# One", paragraph, fenced, paragraph, "## Two", paragraph].join("\n\n");
  const sections = splitMarkdownSections(body);
  assert.equal(sections.length, 2);
  assert.ok(sections[0].includes("## not a heading"));
  assert.ok(sections[0].includes("## still code"));
  assert.ok(sections[1].startsWith("## Two"));
});

test("documents with reference links or footnotes render in one pass", () => {
  const withReference = ["# One", paragraph, "## Two [link][ref]", paragraph, "[ref]: https://example.com"].join("\n\n");
  const withFootnote = ["# One", paragraph, "## Two[^1]", paragraph, "[^1]: note"].join("\n\n");
  assert.equal(splitMarkdownSections(withReference).length, 1);
  assert.equal(splitMarkdownSections(withFootnote).length, 1);
});
