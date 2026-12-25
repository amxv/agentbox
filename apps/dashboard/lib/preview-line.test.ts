import assert from "node:assert/strict";
import test from "node:test";
import { previewLine } from "./preview-line";

test("Markdown marks are left out of a preview", () => {
  assert.equal(previewLine("## Findings Fly **wakes fast**, see [the page](https://example.com/a) and `make check`."), "Findings Fly wakes fast, see the page and make check.");
  assert.equal(previewLine("Done. ### Next ```ts const a = 1; ```"), "Done. Next const a = 1;");
  assert.equal(previewLine("![A chart](/chart.png) shows it"), "A chart shows it");
});

test("ordinary text keeps its symbols", () => {
  for (const text of ["2 * 3 ** 4 is C# code", "issue #12 and snake_case_name", "a [note] (aside)", "5 < 6 `"]) {
    assert.equal(previewLine(text), text);
  }
});

test("a character split by the server's cut is dropped", () => {
  assert.equal(previewLine("Caf\uFFFD..."), "Caf...");
});
