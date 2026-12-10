/**
 * Markdown table layout hints. Browsers size auto-layout tables from each
 * column's shortest possible width, so a column of short values (IDs,
 * statuses, dates) can be squeezed until "F1" breaks across lines while a
 * prose column takes the room. Columns whose body cells are all short are
 * marked compact so they keep their values on one line.
 */

export const COMPACT_CELL_CHARS = 18;
export const COMPACT_CELL_CLASS = "agentbox-cell-compact";

type HastNode = {
  type: string;
  value?: string;
  tagName?: string;
  properties?: Record<string, unknown>;
  children?: HastNode[];
};

function textOf(node: HastNode): string {
  if (node.type === "text") return node.value ?? "";
  return (node.children ?? []).map(textOf).join("");
}

function elements(node: HastNode, tagName: string): HastNode[] {
  return (node.children ?? []).filter((child) => child.type === "element" && child.tagName === tagName);
}

function bodyRows(table: HastNode): HastNode[] {
  const sections = (table.children ?? []).filter((child) => child.type === "element" && child.tagName === "tbody");
  return [...elements(table, "tr"), ...sections.flatMap((section) => elements(section, "tr"))];
}

function cells(row: HastNode): HastNode[] {
  return (row.children ?? []).filter((child) => child.type === "element" && (child.tagName === "td" || child.tagName === "th"));
}

function addClass(node: HastNode, className: string) {
  const current = node.properties?.className;
  const classes = Array.isArray(current) ? current.map(String) : typeof current === "string" ? current.split(/\s+/).filter(Boolean) : [];
  if (!classes.includes(className)) classes.push(className);
  node.properties = { ...node.properties, className: classes };
}

/** Indexes of the columns whose body cells all fit on one short line. */
export function compactColumns(table: HastNode): number[] {
  const rows = bodyRows(table).map(cells).filter((row) => row.length > 0);
  if (rows.length === 0) return [];
  const columnCount = Math.max(...rows.map((row) => row.length));
  const compact: number[] = [];
  for (let column = 0; column < columnCount; column += 1) {
    const values = rows.map((row) => row[column]).filter((cell): cell is HastNode => Boolean(cell)).map((cell) => textOf(cell).trim());
    if (values.length > 0 && values.every((value) => value.length <= COMPACT_CELL_CHARS)) compact.push(column);
  }
  return compact;
}

export function rehypeCompactTableColumns() {
  return (tree: HastNode) => {
    const visit = (node: HastNode) => {
      if (node.type === "element" && node.tagName === "table") {
        const compact = new Set(compactColumns(node));
        if (compact.size > 0) {
          for (const row of bodyRows(node)) {
            cells(row).forEach((cell, index) => {
              if (compact.has(index)) addClass(cell, COMPACT_CELL_CLASS);
            });
          }
        }
        return;
      }
      node.children?.forEach(visit);
    };
    visit(tree);
  };
}
