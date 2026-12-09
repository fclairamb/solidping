import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { Crosshair, Maximize, ZoomIn, ZoomOut } from "lucide-react";
import type { GraphNode } from "@/api/hooks";
import { Button } from "@/components/ui/button";
import { useMediaQuery } from "@/hooks/use-media-query";
import type { LayoutResult } from "@/lib/dependency-tree-layout";
import { cn } from "@/lib/utils";

// Presentational SVG canvas for the dependency tree (spec
// specs/done/2026/12/2026-12-06-01-dependency-tree.md §"GraphCanvas", §"Health
// semantics", §"Accessibility"). It fetches nothing: data and callbacks come
// in as props, so the page owns filters/focus/selection state.

type DependencyTreeCanvasProps = {
  layout: LayoutResult;
  nodesByUid: Map<string, GraphNode>;
  selectedUid?: string;
  focusedUid?: string;
  hiddenByNode: Map<string, number>;
  onSelectNode: (uid: string | null) => void;
  onFocusNode: (uid: string | null) => void;
  /** Shows the children behind a node's "+N hidden". */
  onExpandNode?: (uid: string) => void;
  /** Forces the no-animation path even when the OS-level preference is off
   * (e.g. an embedded/replay context). */
  reducedMotion?: boolean;
  /** Lets the page's "Fit" header action reset the view (zoom = identity;
   * the viewBox already fits layout.width/height). */
  registerFit?: (fit: () => void) => void;
  /** Check group uid → display name, for the node subtitle. */
  groupNames?: ReadonlyMap<string, string>;
};

// §"Health semantics": colour is never the only signal — every status pairs a
// fill/outline treatment with a glyph. Tailwind tokens only (no hex), so the
// same mapping works in dark and light.
const STATUS_STYLE: Record<
  string,
  { fill: string; stroke: string; dashed?: boolean; glyph?: string; glyphClass: string }
> = {
  up: {
    fill: "fill-status-ok/15",
    stroke: "stroke-status-ok",
    glyph: "✓",
    glyphClass: "fill-status-ok",
  },
  down: {
    fill: "fill-status-error/20",
    stroke: "stroke-status-error",
    glyph: "!",
    glyphClass: "fill-status-error",
  },
  warning: {
    fill: "fill-status-warning/20",
    stroke: "stroke-status-warning",
    glyph: "!",
    glyphClass: "fill-status-warning-foreground",
  },
  degraded: {
    fill: "fill-status-warning/20",
    stroke: "stroke-status-warning",
    glyph: "!",
    glyphClass: "fill-status-warning-foreground",
  },
  stale: {
    // Hollow: silence, not failure — the "–" glyph says "no data".
    fill: "fill-transparent",
    stroke: "stroke-muted-foreground",
    glyph: "–",
    glyphClass: "fill-muted-foreground",
  },
  validating: {
    fill: "fill-transparent",
    stroke: "stroke-muted-foreground",
    dashed: true,
    glyph: "…",
    glyphClass: "fill-muted-foreground",
  },
  created: {
    fill: "fill-transparent",
    stroke: "stroke-muted-foreground",
    dashed: true,
    glyph: "…",
    glyphClass: "fill-muted-foreground",
  },
  unknown: {
    fill: "fill-transparent",
    stroke: "stroke-muted-foreground",
    glyph: "?",
    glyphClass: "fill-muted-foreground",
  },
};

type View = { zoom: number; pan: { x: number; y: number } };
const IDENTITY_VIEW: View = { zoom: 1, pan: { x: 0, y: 0 } };
const MIN_ZOOM = 0.2;
// Zoom is relative to "Fit", so a fixed cap fails exactly where zoom is
// needed: a 60-node-wide rank fits at ~0.1 screen px per unit, and 4× that
// still draws 13px names at 5px. The cap is therefore the larger of 4× fit
// and MAX_SCREEN_SCALE screen pixels per layout unit (3× the card's natural
// size), so any node can be read whatever the width of the graph.
const MIN_MAX_ZOOM = 4;
const MAX_SCREEN_SCALE = 3;
// Below this many screen pixels per layout unit, names drop under ~9px and
// stop being readable: focusing a node then zooms onto it instead of fitting.
const READABLE_SCREEN_SCALE = 0.7;
const ZOOM_STEP = 1.2;
// Node boxes come from the layout at 180×56; the name must stop short of the
// status glyph in the top-right corner (13px text, ~7px a character).
const NAME_MAX_CHARS = 18;
// The subtitle is drawn at 11px, so a few more characters fit.
const SUBTITLE_MAX_CHARS = 28;
// Room left beside the "+N hidden" pill, which sits on the subtitle's line.
const SUBTITLE_WITH_PILL_MAX_CHARS = 16;
// On-node focus control: a round button straddling the node's top-right
// corner, so it never covers the name, the status glyph or the "+N hidden".
const FOCUS_BUTTON_R = 12;

type Size = { width: number; height: number };

// Screen pixels per layout unit at zoom 1 (the "Fit" view): the viewBox is
// the layout's bounding box drawn with preserveAspectRatio="xMidYMid meet".
function fitScale(layout: LayoutResult, size: Size): number {
  const w = Math.max(layout.width, 1);
  const h = Math.max(layout.height, 1);
  return Math.min(size.width / w, size.height / h);
}

function maxZoomFor(layout: LayoutResult, size: Size | null): number {
  if (!size || size.width <= 0 || size.height <= 0) return MIN_MAX_ZOOM;
  return Math.max(MIN_MAX_ZOOM, MAX_SCREEN_SCALE / fitScale(layout, size));
}

// The view a layout opens with: the whole graph ("Fit"), unless a node is
// focused and the graph is so wide that Fit makes it unreadable. Then the
// focused node is centred at its natural size, one screen pixel per unit.
function initialView(layout: LayoutResult, size: Size | null, focusedUid?: string): View {
  if (!size || !focusedUid) return IDENTITY_VIEW;
  const scale = fitScale(layout, size);
  if (!(scale > 0) || scale >= READABLE_SCREEN_SCALE) return IDENTITY_VIEW;
  const box = layout.nodes.find((b) => b.uid === focusedUid);
  if (!box) return IDENTITY_VIEW;
  const zoom = Math.min(1 / scale, maxZoomFor(layout, size));
  // The viewBox centre is the screen centre; put the node's centre there.
  const cx = Math.max(layout.width, 1) / 2;
  const cy = Math.max(layout.height, 1) / 2;
  // Keep a little of what lies below (its dependents) in view: aim at a
  // point a third of the way down from the node rather than at its centre.
  const tx = box.x + box.width / 2;
  const ty = Math.min(box.y + box.height / 2 + size.height / 3 / (scale * zoom), layout.height);
  return { zoom, pan: { x: cx - tx * zoom, y: cy - ty * zoom } };
}

function truncate(s: string, max: number): string {
  return s.length > max ? `${s.slice(0, max - 1)}…` : s;
}

// "type · group name". The group uid is never shown: until the group names
// resolve (or for a group the user cannot read) the subtitle is the type only.
function nodeSubtitle(
  node: GraphNode,
  groupNames?: ReadonlyMap<string, string>,
  max = SUBTITLE_MAX_CHARS,
): string {
  if (!node.type) return truncate(node.slug, max);
  const group = node.checkGroupUid ? groupNames?.get(node.checkGroupUid) : undefined;
  return truncate(group ? `${node.type} · ${group}` : node.type, max);
}

export function DependencyTreeCanvas({
  layout,
  nodesByUid,
  selectedUid,
  focusedUid,
  hiddenByNode,
  onSelectNode,
  onFocusNode,
  onExpandNode,
  reducedMotion: reducedMotionProp,
  registerFit,
  groupNames,
}: DependencyTreeCanvasProps) {
  const { t } = useTranslation("dependencyTree");
  const svgRef = useRef<SVGSVGElement | null>(null);
  // Pan/zoom is view state, not URL state (spec §"Scale and interaction
  // model"): it describes the operator's eyes, not the page's content.
  // One state for both: a zoom step must move zoom and pan together, and a
  // setter called inside another setter's updater runs twice under StrictMode.
  const [view, setView] = useState<View>(IDENTITY_VIEW);
  const { zoom, pan } = view;
  const dragRef = useRef<{ pointerId: number; lastClient: { x: number; y: number } } | null>(null);
  const prefersReducedMotion = useMediaQuery("(prefers-reduced-motion: reduce)");
  const reducedMotion = reducedMotionProp || prefersReducedMotion;

  const fit = useCallback(() => {
    setView(IDENTITY_VIEW);
  }, []);

  useEffect(() => {
    if (registerFit) registerFit(fit);
  }, [registerFit, fit]);

  // The canvas size in screen pixels: the zoom cap and the zoom-to-focus
  // view are both expressed in screen pixels per layout unit.
  const [size, setSize] = useState<Size | null>(null);
  useEffect(() => {
    const svg = svgRef.current;
    if (!svg || typeof ResizeObserver === "undefined") return undefined;
    const observer = new ResizeObserver(([entry]) => {
      const { width, height } = entry.contentRect;
      setSize((prev) =>
        prev && prev.width === width && prev.height === height ? prev : { width, height },
      );
    });
    observer.observe(svg);
    return () => observer.disconnect();
  }, []);
  const maxZoom = maxZoomFor(layout, size);

  // New layout data (filter/focus/depth change) can leave the old view
  // scrolled off — reset it so the graph is always visible after a
  // re-render. Adjusting state during render (React's documented "reset on
  // prop change" pattern) avoids a cascading render through an effect. The
  // first measured size counts as a change, so a focused deep link opens
  // zoomed on its node; later resizes do not reset the view.
  const layoutKey = `${layout.width}x${layout.height}|${focusedUid ?? ""}|${size ? "sized" : ""}`;
  const [fittedKey, setFittedKey] = useState(layoutKey);
  if (fittedKey !== layoutKey) {
    setFittedKey(layoutKey);
    setView(initialView(layout, size, focusedUid));
  }

  // clientPoint → root SVG user-space coordinates via getScreenCTM: exact
  // under any viewBox scaling (xMidYMid meet letterboxing included), unlike
  // a hand-rolled rect.width / viewBox.width ratio.
  const clientToSvg = useCallback((clientX: number, clientY: number) => {
    const svg = svgRef.current;
    if (!svg) return { x: 0, y: 0 };
    const ctm = svg.getScreenCTM();
    if (!ctm) return { x: 0, y: 0 };
    const pt = svg.createSVGPoint();
    pt.x = clientX;
    pt.y = clientY;
    const p = pt.matrixTransform(ctm.inverse());
    return { x: p.x, y: p.y };
  }, []);

  const zoomAt = useCallback(
    (factor: number, svgPoint: { x: number; y: number }) => {
      setView(({ zoom: k, pan: cur }) => {
        const next = Math.min(maxZoom, Math.max(MIN_ZOOM, k * factor));
        // Keep svgPoint fixed on screen: solve pan for
        // pan + k*p === pan' + k'*p.
        return {
          zoom: next,
          pan: {
            x: svgPoint.x - ((svgPoint.x - cur.x) * next) / k,
            y: svgPoint.y - ((svgPoint.y - cur.y) * next) / k,
          },
        };
      });
    },
    [maxZoom],
  );

  // React attaches wheel listeners passively, so preventDefault() must go
  // through a native listener — otherwise trackpad zoom scrolls the page.
  useEffect(() => {
    const svg = svgRef.current;
    if (!svg) return;
    const onWheel = (e: WheelEvent) => {
      e.preventDefault();
      const point = clientToSvg(e.clientX, e.clientY);
      zoomAt(e.deltaY < 0 ? ZOOM_STEP : 1 / ZOOM_STEP, point);
    };
    svg.addEventListener("wheel", onWheel, { passive: false });
    return () => svg.removeEventListener("wheel", onWheel);
  }, [clientToSvg, zoomAt]);

  const onPointerDown = (e: React.PointerEvent<SVGSVGElement>) => {
    if (!e.isPrimary) return;
    // Never start a pan drag from a node: setPointerCapture on the svg root
    // retargets pointerup (and therefore click) away from the node, so a
    // plain click would never reach the node's onClick. Nodes handle their
    // own click/keyboard selection instead.
    if ((e.target as Element).closest("[data-node-uid]")) return;
    dragRef.current = { pointerId: e.pointerId, lastClient: { x: e.clientX, y: e.clientY } };
    e.currentTarget.setPointerCapture(e.pointerId);
  };

  const onPointerMove = (e: React.PointerEvent<SVGSVGElement>) => {
    const drag = dragRef.current;
    if (!drag || drag.pointerId !== e.pointerId) return;
    // Transform both client points into SVG space; the delta is then exact
    // in user units regardless of viewBox letterboxing or zoom.
    const a = clientToSvg(drag.lastClient.x, drag.lastClient.y);
    const b = clientToSvg(e.clientX, e.clientY);
    setView((v) => ({ ...v, pan: { x: v.pan.x + (b.x - a.x), y: v.pan.y + (b.y - a.y) } }));
    drag.lastClient = { x: e.clientX, y: e.clientY };
  };

  const endDrag = (e: React.PointerEvent<SVGSVGElement>) => {
    if (dragRef.current?.pointerId !== e.pointerId) return;
    dragRef.current = null;
    e.currentTarget.releasePointerCapture(e.pointerId);
  };

  // Keyboard navigation (spec §"Accessibility"): nodes are ordered by
  // layout.layers, Up/Down cross ranks, Left/Right move within a rank.
  const nodeIndex = useMemo(() => {
    const map = new Map<string, { layer: number; slot: number }>();
    layout.layers.forEach((layer, li) => {
      layer.forEach((uid, slot) => map.set(uid, { layer: li, slot }));
    });
    return map;
  }, [layout.layers]);

  const onKeyDown = (e: React.KeyboardEvent, uid: string) => {
    const pos = nodeIndex.get(uid);
    if (!pos) return;
    let target: string | undefined;
    // Dependencies flow top→bottom, so the vertical axis walks the ranks and
    // the horizontal axis walks within one rank. (Before the ELK switch the
    // graph flowed left→right and these keys were swapped.)
    if (e.key === "ArrowDown") {
      target = layout.layers[Math.min(pos.layer + 1, layout.layers.length - 1)]?.[pos.slot];
    } else if (e.key === "ArrowUp") {
      target = layout.layers[Math.max(pos.layer - 1, 0)]?.[pos.slot];
    } else if (e.key === "ArrowRight") {
      const layer = layout.layers[pos.layer];
      target = layer?.[Math.min(pos.slot + 1, (layer?.length ?? 1) - 1)];
    } else if (e.key === "ArrowLeft") {
      const layer = layout.layers[pos.layer];
      target = layer?.[Math.max(pos.slot - 1, 0)];
    } else if (e.key === "Enter" || e.key === " ") {
      e.preventDefault();
      onSelectNode(selectedUid === uid ? null : uid);
      return;
    } else if (e.key.toLowerCase() === "f") {
      e.preventDefault();
      onFocusNode(focusedUid === uid ? null : uid);
      return;
    } else if (e.key === "+" && (hiddenByNode.get(uid) ?? 0) > 0) {
      e.preventDefault();
      onExpandNode?.(uid);
      return;
    } else if (e.key === "Escape") {
      e.preventDefault();
      onSelectNode(null);
      onFocusNode(null);
      return;
    }
    if (target) {
      e.preventDefault();
      // SVG elements are focusable in the DOM but TS's Element type lacks
      // .focus — narrow explicitly to the SVGGElement we rendered.
      const el = svgRef.current?.querySelector<SVGGElement>(
        `[data-node-uid="${CSS.escape(target)}"]`,
      );
      el?.focus({ preventScroll: false });
    }
  };

  const viewBox = `0 0 ${Math.max(layout.width, 1)} ${Math.max(layout.height, 1)}`;

  return (
    <div className="relative h-[420px] min-w-0 overflow-hidden rounded-xl border bg-card md:h-[clamp(420px,calc(100dvh-380px),760px)]">
      <svg
        ref={svgRef}
        viewBox={viewBox}
        preserveAspectRatio="xMidYMid meet"
        className="h-full w-full touch-none"
        role="application"
        aria-label={t("a11y.canvasLabel")}
        onPointerDown={onPointerDown}
        onPointerMove={onPointerMove}
        onPointerUp={endDrag}
        onPointerCancel={endDrag}
        onClick={(e) => {
          // Clicking the background (not a node) drops the selection — the
          // same gesture users know from map-like canvases.
          if (e.target === e.currentTarget || (e.target as Element).getAttribute("data-bg")) {
            onSelectNode(null);
          }
        }}
      >
        {/* Background receives clicks that clear the selection; never announced. */}
        <rect
          data-bg="true"
          x={0}
          y={0}
          width={Math.max(layout.width, 1)}
          height={Math.max(layout.height, 1)}
          className="fill-transparent"
        />
        <g
          transform={`translate(${pan.x} ${pan.y}) scale(${zoom})`}
          className={cn(!reducedMotion && "transition-[transform] duration-100")}
        >
          {/* Edges are decoration; the a11y fallback table carries the
              relationships as text (spec §"Accessibility"). */}
          <g aria-hidden="true">
            {layout.edges.map((edge) => (
              <path
                key={edge.uid}
                data-testid="dt-edge"
                data-edge-uid={edge.uid}
                d={edge.d}
                fill="none"
                strokeWidth={2}
                className={cn(
                  edge.kind === "soft"
                    ? "stroke-muted-foreground/60 [stroke-dasharray:6_4]"
                    : "stroke-muted-foreground/70",
                )}
              />
            ))}
          </g>
          {layout.nodes.map((box) => {
            const node = nodesByUid.get(box.uid);
            if (!node) return null;
            const status = node.status ?? "unknown";
            const style = STATUS_STYLE[status] ?? STATUS_STYLE.unknown;
            const hidden = hiddenByNode.get(box.uid) ?? 0;
            const selected = selectedUid === box.uid;
            const isFocused = focusedUid === box.uid;
            return (
              <g
                key={box.uid}
                data-testid="dt-node"
                data-node-uid={box.uid}
                data-status={status}
                tabIndex={0}
                role="button"
                aria-label={t("node.label", { name: node.name, status: t(`status.${status}`) })}
                aria-pressed={selected}
                className={cn(
                  "group/node cursor-pointer outline-none focus-visible:[&_.dt-focus-ring]:block",
                  selected && "[&_.dt-focus-ring]:block [&_.dt-focus-ring]:stroke-ring",
                )}
                onKeyDown={(e) => onKeyDown(e, box.uid)}
                onClick={(e) => {
                  e.stopPropagation();
                  onSelectNode(selected ? null : box.uid);
                }}
              >
                {/* Visual hover tooltip with the full, untruncated name.
                    The accessible name comes from aria-label above, so the
                    <title> is not announced twice (spec §"Accessibility"). */}
                <title>
                  {t("node.label", {
                    name: node.name || node.slug,
                    status: t(`status.${status}`),
                  })}
                </title>
                {node.openIncident && (
                  // §"Health semantics": solid thick ring = root of an open
                  // cascade; thin dashed = rolled up / paging-suppressed.
                  <rect
                    x={box.x - 7}
                    y={box.y - 7}
                    width={box.width + 14}
                    height={box.height + 14}
                    rx={14}
                    fill="none"
                    strokeWidth={node.incidentRolledUp ? 1.5 : 3}
                    strokeDasharray={node.incidentRolledUp ? "5 3" : undefined}
                    className={cn(
                      "stroke-status-error",
                      !reducedMotion && status === "down" && "motion-safe:animate-pulse",
                    )}
                  />
                )}
                {/* Focus ring lives on its own rect so it never fights the
                    status stroke over which class wins the stroke colour. */}
                <rect
                  className="dt-focus-ring hidden fill-none stroke-ring"
                  x={box.x - 3.5}
                  y={box.y - 3.5}
                  width={box.width + 7}
                  height={box.height + 7}
                  rx={12}
                  strokeWidth={2.5}
                />
                <rect
                  data-testid="dt-node-card"
                  x={box.x}
                  y={box.y}
                  width={box.width}
                  height={box.height}
                  rx={10}
                  strokeWidth={2}
                  strokeDasharray={style.dashed ? "6 4" : undefined}
                  className={cn(
                    node.enabled === false ? "opacity-60" : undefined,
                    style.fill,
                    style.stroke,
                  )}
                />
                {/* Glyph carries the status for colour-blind users (spec
                    §"Accessibility"); positioned top-right of the box. */}
                {style.glyph && (
                  <text
                    x={box.x + box.width - 18}
                    y={box.y + 18}
                    textAnchor="middle"
                    dominantBaseline="central"
                    fontSize={18}
                    fontWeight={700}
                    className={style.glyphClass}
                  >
                    {style.glyph}
                  </text>
                )}
                <text
                  x={box.x + 14}
                  y={box.y + 22}
                  fontSize={13}
                  fontWeight={600}
                  className="fill-card-foreground"
                >
                  {truncate(node.name || node.slug, NAME_MAX_CHARS)}
                </text>
                <text
                  x={box.x + 14}
                  y={box.y + 40}
                  fontSize={11}
                  className="fill-muted-foreground"
                >
                  {nodeSubtitle(
                    node,
                    groupNames,
                    hidden > 0 ? SUBTITLE_WITH_PILL_MAX_CHARS : SUBTITLE_MAX_CHARS,
                  )}
                </text>
                {hidden > 0 && (
                  // "+N hidden" is a control: a click shows those children.
                  // Out of the tab order like the focus button; keyboard
                  // users press "+" on the node.
                  <g
                    data-testid="dt-node-expand"
                    role="button"
                    tabIndex={-1}
                    aria-label={t("actions.showHidden", { count: hidden })}
                    className={cn(onExpandNode && "cursor-pointer")}
                    onClick={(e) => {
                      e.stopPropagation();
                      onExpandNode?.(box.uid);
                    }}
                  >
                    <title>{t("actions.showHidden", { count: hidden })}</title>
                    <rect
                      x={box.x + box.width - 74}
                      y={box.y + box.height - 22}
                      width={66}
                      height={17}
                      rx={8.5}
                      className="fill-muted stroke-border hover:fill-accent"
                      strokeWidth={1}
                    />
                    <text
                      x={box.x + box.width - 41}
                      y={box.y + box.height - 13.5}
                      textAnchor="middle"
                      dominantBaseline="central"
                      fontSize={10.5}
                      fontWeight={600}
                      className="pointer-events-none fill-foreground"
                    >
                      {t("hiddenCount", { count: hidden })}
                    </text>
                  </g>
                )}
                {isFocused && (
                  // Focus mode pins this node — mark it beyond the ring
                  // colour so it survives grayscale printing too.
                  <circle cx={box.x + 6} cy={box.y + 6} r={4} className="fill-ring" />
                )}
                {/* Switch focus straight from the node: shown on hover,
                    keyboard focus and selection (taps on touch screens),
                    and always on the focused node so it can be cleared.
                    Keyboard users already have the F key, so it stays out
                    of the tab order. */}
                <g
                  data-testid="dt-node-focus-button"
                  data-focused={isFocused ? "true" : "false"}
                  role="button"
                  tabIndex={-1}
                  aria-label={isFocused ? t("actions.clearFocus") : t("panel.focus")}
                  className={cn(
                    "cursor-pointer outline-none group-hover/node:block group-focus-visible/node:block",
                    selected || isFocused ? "block" : "hidden",
                  )}
                  onClick={(e) => {
                    e.stopPropagation();
                    onFocusNode(isFocused ? null : box.uid);
                  }}
                >
                  <title>{isFocused ? t("actions.clearFocus") : t("panel.focus")}</title>
                  <circle
                    cx={box.x + box.width}
                    cy={box.y}
                    r={FOCUS_BUTTON_R}
                    strokeWidth={1.5}
                    className={cn(
                      "stroke-ring",
                      isFocused ? "fill-ring" : "fill-card hover:fill-accent",
                    )}
                  />
                  <Crosshair
                    x={box.x + box.width - 8}
                    y={box.y - 8}
                    width={16}
                    height={16}
                    aria-hidden="true"
                    className={cn(
                      "pointer-events-none",
                      isFocused ? "text-background" : "text-foreground",
                    )}
                  />
                </g>
              </g>
            );
          })}
        </g>
      </svg>
      <div className="absolute right-2 top-2 flex gap-1">
        <Button
          variant="outline"
          size="icon"
          className="h-10 w-10 bg-card/90 backdrop-blur"
          aria-label={t("actions.zoomIn")}
          data-testid="dependency-tree-zoom-in"
          onClick={() => {
          const vb = svgRef.current?.viewBox.baseVal;
          if (!vb) return;
          zoomAt(ZOOM_STEP, { x: vb.width / 2, y: vb.height / 2 });
        }}
        >
          <ZoomIn className="h-4 w-4" />
        </Button>
        <Button
          variant="outline"
          size="icon"
          className="h-10 w-10 bg-card/90 backdrop-blur"
          aria-label={t("actions.zoomOut")}
          data-testid="dependency-tree-zoom-out"
          onClick={() => {
            const vb = svgRef.current?.viewBox.baseVal;
            if (!vb) return;
            zoomAt(1 / ZOOM_STEP, { x: vb.width / 2, y: vb.height / 2 });
          }}
        >
          <ZoomOut className="h-4 w-4" />
        </Button>
        <Button
          variant="outline"
          size="icon"
          className="h-10 w-10 bg-card/90 backdrop-blur"
          aria-label={t("actions.fit")}
          data-testid="dependency-tree-fit-canvas"
          onClick={fit}
        >
          <Maximize className="h-4 w-4" />
        </Button>
      </div>
    </div>
  );
}
