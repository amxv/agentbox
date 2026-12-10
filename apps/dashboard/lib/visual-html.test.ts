import assert from "node:assert/strict";
import { describe, test } from "node:test";
import { sanitizeVisualHtml } from "./visual-html";

describe("sanitizeVisualHtml", () => {
  test("keeps the layout, style block, and SVG a visual needs", () => {
    const html = [
      "<style>.chart .bar{height:8px;background:var(--accent)}</style>",
      '<div class="chart" style="display:grid;gap:8px">',
      '<span class="bar" style="width:40%"></span>',
      '<svg viewBox="0 0 100 40" role="img" aria-label="Two boxes">',
      '<defs><linearGradient id="fade"><stop offset="0" stop-color="#fff"/></linearGradient></defs>',
      '<rect x="4" y="4" width="40" height="20" rx="6" fill="url(#fade)" stroke="var(--line)"/>',
      '<path d="M44 14H60" stroke-dasharray="4 4"/>',
      '<text x="24" y="18" text-anchor="middle">Inbox</text>',
      "</svg></div>"
    ].join("");
    const clean = sanitizeVisualHtml(html);
    assert.ok(clean.includes("<style>.chart .bar{height:8px;background:var(--accent)}</style>"), clean);
    assert.ok(clean.includes('class="chart" style="display:grid;gap:8px"'), clean);
    assert.ok(clean.includes('viewBox="0 0 100 40"'), clean);
    assert.ok(clean.includes('id="fade"'), clean);
    assert.ok(clean.includes('fill="url(#fade)"'), clean);
    assert.ok(clean.includes('stroke-dasharray="4 4"'), clean);
    assert.ok(clean.includes('text-anchor="middle"'), clean);
  });

  test("removes scripts, handlers, frames, forms, and unsafe links", () => {
    const html = [
      "<script>parent.flag = 1</script>",
      '<img src="x" onerror="parent.flag = 1">',
      '<a href="javascript:parent.flag = 1">bad</a>',
      '<iframe src="https://example.com"></iframe>',
      '<form action="https://example.com"><button>Send</button><input name="q"></form>',
      '<link rel="stylesheet" href="https://example.com/x.css">',
      '<meta http-equiv="refresh" content="0;url=https://example.com">',
      '<svg><use href="https://example.com/sprite.svg#a"/><foreignObject><div>x</div></foreignObject></svg>',
      '<div onclick="parent.flag = 1">kept text</div>'
    ].join("");
    const clean = sanitizeVisualHtml(html);
    for (const banned of ["<script", "onerror", "javascript:", "<iframe", "<form", "<button", "<input", "<link", "<meta", "<use", "foreignObject", "onclick", "parent.flag"]) {
      assert.ok(!clean.includes(banned), `unexpected ${banned} in ${clean}`);
    }
    assert.ok(clean.includes("<div>kept text</div>"), clean);
    assert.ok(clean.includes("<a>bad</a>"), clean);
  });
});
