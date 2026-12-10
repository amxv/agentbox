"use client";

import { useRef, useState, type ComponentPropsWithoutRef, type KeyboardEvent, type MouseEvent, type PointerEvent } from "react";

const MIN_COLUMN_WIDTH = 56;
const KEYBOARD_STEP = 24;

type MarkdownNodeProps = { node?: unknown };

function withWidth(widths: number[], index: number, width: number) {
  return widths.map((value, column) => (column === index ? Math.max(MIN_COLUMN_WIDTH, Math.round(width)) : value));
}

/**
 * Markdown tables lay out automatically until someone drags a column edge.
 * The first drag snapshots every column's rendered width into a fixed
 * layout, so only the dragged column changes. Double-click an edge to return
 * to the automatic layout.
 */
export function MarkdownTable({ className, children, node: _node, ...props }: ComponentPropsWithoutRef<"table"> & MarkdownNodeProps) {
  void _node;
  const tableRef = useRef<HTMLTableElement>(null);
  const [widths, setWidths] = useState<number[] | null>(null);

  function measuredWidths() {
    const table = tableRef.current;
    const row = table?.tHead?.rows[0] ?? table?.rows[0];
    return row ? Array.from(row.cells, (cell) => cell.getBoundingClientRect().width) : [];
  }

  function columnOf(target: EventTarget) {
    const handle = (target as HTMLElement).closest?.("[data-column-resizer]");
    const cell = handle?.closest("th, td") as HTMLTableCellElement | null;
    return handle && cell ? { handle: handle as HTMLElement, index: cell.cellIndex } : null;
  }

  function handlePointerDown(event: PointerEvent<HTMLTableElement>) {
    const target = columnOf(event.target);
    if (!target || event.button !== 0) return;
    event.preventDefault();
    const start = widths ?? measuredWidths();
    const startX = event.clientX;
    const { handle, index } = target;
    handle.setPointerCapture(event.pointerId);
    handle.dataset.active = "true";
    const move = (moveEvent: globalThis.PointerEvent) => setWidths(withWidth(start, index, start[index]! + moveEvent.clientX - startX));
    const end = () => {
      delete handle.dataset.active;
      handle.removeEventListener("pointermove", move);
      handle.removeEventListener("pointerup", end);
      handle.removeEventListener("pointercancel", end);
    };
    handle.addEventListener("pointermove", move);
    handle.addEventListener("pointerup", end);
    handle.addEventListener("pointercancel", end);
    setWidths(start);
  }

  function handleKeyDown(event: KeyboardEvent<HTMLTableElement>) {
    const target = columnOf(event.target);
    if (!target) return;
    const step = event.key === "ArrowRight" ? KEYBOARD_STEP : event.key === "ArrowLeft" ? -KEYBOARD_STEP : 0;
    if (event.key === "Escape" || event.key === "Home") {
      event.preventDefault();
      setWidths(null);
      return;
    }
    if (!step) return;
    event.preventDefault();
    const start = widths ?? measuredWidths();
    setWidths(withWidth(start, target.index, start[target.index]! + step));
  }

  function handleDoubleClick(event: MouseEvent<HTMLTableElement>) {
    if (columnOf(event.target)) setWidths(null);
  }

  const total = widths?.reduce((sum, value) => sum + value, 0);

  return (
    <div className="agentbox-table-wrap" data-resized={widths ? "true" : undefined}>
      <table
        ref={tableRef}
        className={className}
        style={total ? { width: total, minWidth: 0 } : undefined}
        onPointerDown={handlePointerDown}
        onKeyDown={handleKeyDown}
        onDoubleClick={handleDoubleClick}
        {...props}
      >
        {widths ? (
          <colgroup>
            {widths.map((width, index) => (
              <col key={index} style={{ width }} />
            ))}
          </colgroup>
        ) : null}
        {children}
      </table>
    </div>
  );
}

export function MarkdownTableHeader({ children, node: _node, ...props }: ComponentPropsWithoutRef<"th"> & MarkdownNodeProps) {
  void _node;
  return (
    <th {...props}>
      <span className="agentbox-th-label">{children}</span>
      <span
        className="agentbox-column-resizer"
        data-column-resizer=""
        role="separator"
        aria-orientation="vertical"
        aria-label="Resize column (arrow keys, Escape to reset)"
        tabIndex={0}
      />
    </th>
  );
}
