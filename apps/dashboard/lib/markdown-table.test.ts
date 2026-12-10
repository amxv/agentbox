import { describe, it } from "node:test";
import assert from "node:assert/strict";
import { fromHtml } from "hast-util-from-html";
import { COMPACT_CELL_CLASS, compactColumns, rehypeCompactTableColumns } from "./markdown-table";

type Node = { type: string; tagName?: string; properties?: Record<string, unknown>; children?: Node[] };

const html = `<table>
<thead><tr><th>ID</th><th>Decision</th><th>Status</th></tr></thead>
<tbody>
<tr><td>A1</td><td>Ship the smallest useful version first and measure what people actually use.</td><td>Decided</td></tr>
<tr><td>A2</td><td>Keep the review loop short.</td><td>Open question</td></tr>
</tbody>
</table>`;

function find(node: Node, tagName: string): Node[] {
  const own = node.type === "element" && node.tagName === tagName ? [node] : [];
  return [...own, ...(node.children ?? []).flatMap((child) => find(child, tagName))];
}

describe("compact table columns", () => {
  it("marks columns whose body cells are all short", () => {
    const tree = fromHtml(html, { fragment: true }) as unknown as Node;
    assert.deepEqual(compactColumns(find(tree, "table")[0]!), [0, 2]);
  });

  it("adds the compact class to body cells only", () => {
    const tree = fromHtml(html, { fragment: true }) as unknown as Node;
    rehypeCompactTableColumns()(tree as never);
    const compact = (cell: Node) => (cell.properties?.className as string[] | undefined)?.includes(COMPACT_CELL_CLASS) ?? false;
    assert.deepEqual(find(tree, "td").map(compact), [true, false, true, true, false, true]);
    assert.equal(find(tree, "th").some(compact), false);
  });

  it("ignores tables without body rows", () => {
    const tree = fromHtml("<table><thead><tr><th>Only</th></tr></thead></table>", { fragment: true }) as unknown as Node;
    assert.deepEqual(compactColumns(find(tree, "table")[0]!), []);
  });
});
