"use client";

import { Dialog as DialogPrimitive } from "@base-ui/react/dialog";
import { MinusIcon, PlusIcon, ScanIcon, XIcon } from "lucide-react";
import { useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";
import { Button } from "@/components/ui/button";
import { CopyButton } from "../../components/copy-button";

// Pan and zoom work by rewriting the SVG viewBox rather than applying a CSS
// transform, so the browser redraws the vector at every zoom level and text
// stays crisp instead of being scaled as a rasterized layer.

type Box = { x: number; y: number; width: number; height: number };
type View = { scale: number; tx: number; ty: number };

const MIN_SCALE = 0.05;
const MAX_SCALE = 12;
const FIT_PADDING = 48;
const GRID = 24;

function clampScale(scale: number) {
  return Math.min(MAX_SCALE, Math.max(MIN_SCALE, scale));
}

function readContentBox(svg: SVGSVGElement): Box {
  const vb = svg.viewBox.baseVal;
  if (vb && vb.width > 0 && vb.height > 0) return { x: vb.x, y: vb.y, width: vb.width, height: vb.height };
  const bbox = svg.getBBox();
  return { x: bbox.x, y: bbox.y, width: bbox.width || 1, height: bbox.height || 1 };
}

export function MermaidCanvas({
  svg,
  chart,
  open,
  onOpenChange
}: {
  svg: string;
  chart: string;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  return (
    <DialogPrimitive.Root open={open} onOpenChange={onOpenChange}>
      <DialogPrimitive.Portal>
        <DialogPrimitive.Popup
          aria-label="Mermaid diagram"
          className="fixed inset-0 z-50 flex flex-col bg-background text-foreground outline-none duration-150 data-open:animate-in data-open:fade-in-0 data-closed:animate-out data-closed:fade-out-0"
        >
          <DialogPrimitive.Title className="sr-only">Mermaid diagram</DialogPrimitive.Title>
          <CanvasStage svg={svg} chart={chart} />
        </DialogPrimitive.Popup>
      </DialogPrimitive.Portal>
    </DialogPrimitive.Root>
  );
}

function CanvasStage({ svg, chart }: { svg: string; chart: string }) {
  const stageRef = useRef<HTMLDivElement>(null);
  const hostRef = useRef<HTMLDivElement>(null);
  const svgRef = useRef<SVGSVGElement | null>(null);
  const contentRef = useRef<Box>({ x: 0, y: 0, width: 1, height: 1 });
  const sizeRef = useRef({ width: 1, height: 1 });
  const viewRef = useRef<View>({ scale: 1, tx: 0, ty: 0 });
  const frameRef = useRef<number | null>(null);
  const pointersRef = useRef(new Map<number, { x: number; y: number }>());
  const pinchRef = useRef<{ distance: number } | null>(null);
  const [zoom, setZoom] = useState(1);
  const [dragging, setDragging] = useState(false);

  const paint = useCallback(() => {
    frameRef.current = null;
    const el = svgRef.current;
    const stage = stageRef.current;
    if (!el || !stage) return;
    const { scale, tx, ty } = viewRef.current;
    const { width, height } = sizeRef.current;
    el.setAttribute("viewBox", `${-tx / scale} ${-ty / scale} ${width / scale} ${height / scale}`);
    const grid = GRID * (scale < 0.5 ? scale * 4 : scale > 2 ? scale / 2 : scale);
    stage.style.backgroundSize = `${grid}px ${grid}px`;
    stage.style.backgroundPosition = `${tx}px ${ty}px`;
    setZoom(scale);
  }, []);

  const schedule = useCallback(() => {
    if (frameRef.current === null) frameRef.current = requestAnimationFrame(paint);
  }, [paint]);

  const fit = useCallback(() => {
    const { width, height } = sizeRef.current;
    const box = contentRef.current;
    const scale = clampScale(
      Math.min((width - FIT_PADDING * 2) / box.width, (height - FIT_PADDING * 2) / box.height)
    );
    viewRef.current = {
      scale,
      tx: width / 2 - (box.x + box.width / 2) * scale,
      ty: height / 2 - (box.y + box.height / 2) * scale
    };
    schedule();
  }, [schedule]);

  const zoomAt = useCallback(
    (factor: number, px?: number, py?: number) => {
      const { width, height } = sizeRef.current;
      const x = px ?? width / 2;
      const y = py ?? height / 2;
      const view = viewRef.current;
      const scale = clampScale(view.scale * factor);
      const ux = (x - view.tx) / view.scale;
      const uy = (y - view.ty) / view.scale;
      viewRef.current = { scale, tx: x - ux * scale, ty: y - uy * scale };
      schedule();
    },
    [schedule]
  );

  const setScale = useCallback(
    (scale: number) => zoomAt(scale / viewRef.current.scale),
    [zoomAt]
  );

  const panBy = useCallback(
    (dx: number, dy: number) => {
      const view = viewRef.current;
      viewRef.current = { ...view, tx: view.tx + dx, ty: view.ty + dy };
      schedule();
    },
    [schedule]
  );

  // Mount the SVG, take over its sizing, and fit it to the screen.
  useLayoutEffect(() => {
    const host = hostRef.current;
    const stage = stageRef.current;
    if (!host || !stage) return;
    host.innerHTML = svg;
    const el = host.querySelector("svg");
    if (!el) return;
    svgRef.current = el;
    contentRef.current = readContentBox(el);
    el.removeAttribute("style");
    el.setAttribute("width", "100%");
    el.setAttribute("height", "100%");
    el.setAttribute("preserveAspectRatio", "none");
    el.style.display = "block";
    el.style.overflow = "visible";
    const rect = stage.getBoundingClientRect();
    sizeRef.current = { width: rect.width || 1, height: rect.height || 1 };
    fit();
    return () => {
      if (frameRef.current !== null) cancelAnimationFrame(frameRef.current);
      frameRef.current = null;
      svgRef.current = null;
    };
  }, [svg, fit]);

  // Keep the same point centred when the window resizes.
  useEffect(() => {
    const stage = stageRef.current;
    if (!stage) return;
    const observer = new ResizeObserver(([entry]) => {
      const { width, height } = entry.contentRect;
      const prev = sizeRef.current;
      if (width === prev.width && height === prev.height) return;
      const view = viewRef.current;
      viewRef.current = {
        ...view,
        tx: view.tx + (width - prev.width) / 2,
        ty: view.ty + (height - prev.height) / 2
      };
      sizeRef.current = { width: width || 1, height: height || 1 };
      schedule();
    });
    observer.observe(stage);
    return () => observer.disconnect();
  }, [schedule]);

  // Wheel: pinch (ctrlKey) or Cmd/Ctrl + scroll zooms, plain scroll pans.
  // Registered natively so preventDefault works (React wheel listeners are passive).
  useEffect(() => {
    const stage = stageRef.current;
    if (!stage) return;
    const onWheel = (event: WheelEvent) => {
      event.preventDefault();
      const rect = stage.getBoundingClientRect();
      const unit = event.deltaMode === 1 ? 16 : event.deltaMode === 2 ? rect.height : 1;
      const dx = event.deltaX * unit;
      const dy = event.deltaY * unit;
      if (event.ctrlKey || event.metaKey) {
        zoomAt(Math.exp(-Math.max(-40, Math.min(40, dy)) * 0.01), event.clientX - rect.left, event.clientY - rect.top);
      } else if (event.shiftKey && dx === 0) {
        panBy(-dy, 0);
      } else {
        panBy(-dx, -dy);
      }
    };
    stage.addEventListener("wheel", onWheel, { passive: false });
    return () => stage.removeEventListener("wheel", onWheel);
  }, [zoomAt, panBy]);

  const onPointerDown = (event: React.PointerEvent<HTMLDivElement>) => {
    if (event.button !== 0 && event.pointerType === "mouse") return;
    event.currentTarget.setPointerCapture(event.pointerId);
    pointersRef.current.set(event.pointerId, { x: event.clientX, y: event.clientY });
    if (pointersRef.current.size === 2) {
      const [a, b] = [...pointersRef.current.values()];
      pinchRef.current = { distance: Math.hypot(a.x - b.x, a.y - b.y) };
    }
    setDragging(true);
  };

  const onPointerMove = (event: React.PointerEvent<HTMLDivElement>) => {
    const pointers = pointersRef.current;
    const prev = pointers.get(event.pointerId);
    if (!prev) return;
    const next = { x: event.clientX, y: event.clientY };
    pointers.set(event.pointerId, next);
    if (pointers.size === 2 && pinchRef.current) {
      const [a, b] = [...pointers.values()];
      const distance = Math.hypot(a.x - b.x, a.y - b.y);
      const rect = event.currentTarget.getBoundingClientRect();
      zoomAt(distance / pinchRef.current.distance, (a.x + b.x) / 2 - rect.left, (a.y + b.y) / 2 - rect.top);
      pinchRef.current = { distance };
      panBy((next.x - prev.x) / 2, (next.y - prev.y) / 2);
      return;
    }
    panBy(next.x - prev.x, next.y - prev.y);
  };

  const onPointerUp = (event: React.PointerEvent<HTMLDivElement>) => {
    pointersRef.current.delete(event.pointerId);
    if (pointersRef.current.size < 2) pinchRef.current = null;
    if (pointersRef.current.size === 0) setDragging(false);
  };

  const onDoubleClick = (event: React.MouseEvent<HTMLDivElement>) => {
    const rect = event.currentTarget.getBoundingClientRect();
    zoomAt(event.shiftKey ? 0.5 : 2, event.clientX - rect.left, event.clientY - rect.top);
  };

  const onKeyDown = (event: React.KeyboardEvent<HTMLDivElement>) => {
    if (event.metaKey || event.ctrlKey || event.altKey) return;
    const step = event.shiftKey ? 160 : 48;
    const actions: Record<string, () => void> = {
      "+": () => zoomAt(1.25),
      "=": () => zoomAt(1.25),
      "-": () => zoomAt(0.8),
      "_": () => zoomAt(0.8),
      "0": fit,
      "1": () => setScale(1),
      ArrowLeft: () => panBy(step, 0),
      ArrowRight: () => panBy(-step, 0),
      ArrowUp: () => panBy(0, step),
      ArrowDown: () => panBy(0, -step)
    };
    const action = actions[event.key];
    if (!action) return;
    event.preventDefault();
    action();
  };

  return (
    <div className="relative flex min-h-0 flex-1 flex-col" onKeyDown={onKeyDown}>
      <div
        ref={stageRef}
        tabIndex={0}
        aria-label="Diagram canvas. Drag or scroll to pan, pinch or Command scroll to zoom, 0 to fit."
        className={
          "relative min-h-0 flex-1 touch-none overflow-hidden outline-none select-none " +
          "bg-[radial-gradient(circle,var(--border)_1px,transparent_1px)] " +
          (dragging ? "cursor-grabbing" : "cursor-grab")
        }
        onPointerDown={onPointerDown}
        onPointerMove={onPointerMove}
        onPointerUp={onPointerUp}
        onPointerCancel={onPointerUp}
        onDoubleClick={onDoubleClick}
      >
        <div ref={hostRef} className="absolute inset-0" />
      </div>

      <div className="pointer-events-none absolute inset-x-0 top-0 flex items-center justify-between p-3">
        <span className="pointer-events-auto rounded-md border bg-background/80 px-2 py-1 font-mono text-xs text-muted-foreground backdrop-blur">
          mermaid
        </span>
        <div className="pointer-events-auto flex items-center gap-1 rounded-lg border bg-background/80 p-1 backdrop-blur">
          <CopyButton value={chart} label="Copy diagram code" />
          <DialogPrimitive.Close
            render={<Button variant="ghost" size="icon-sm" aria-label="Close" title="Close (Esc)" />}
          >
            <XIcon />
          </DialogPrimitive.Close>
        </div>
      </div>

      <div className="pointer-events-none absolute inset-x-0 bottom-0 flex justify-center p-4">
        <div className="pointer-events-auto flex items-center gap-0.5 rounded-lg border bg-background/80 p-1 shadow-sm backdrop-blur">
          <Button variant="ghost" size="icon-sm" aria-label="Zoom out" title="Zoom out (-)" onClick={() => zoomAt(0.8)}>
            <MinusIcon />
          </Button>
          <Button
            variant="ghost"
            size="sm"
            className="min-w-16 font-mono text-xs tabular-nums"
            aria-label="Reset zoom to 100%"
            title="Actual size (1)"
            onClick={() => setScale(1)}
          >
            {Math.round(zoom * 100)}%
          </Button>
          <Button variant="ghost" size="icon-sm" aria-label="Zoom in" title="Zoom in (+)" onClick={() => zoomAt(1.25)}>
            <PlusIcon />
          </Button>
          <div className="mx-1 h-4 w-px bg-border" />
          <Button variant="ghost" size="icon-sm" aria-label="Fit to screen" title="Fit to screen (0)" onClick={fit}>
            <ScanIcon />
          </Button>
        </div>
      </div>
    </div>
  );
}
