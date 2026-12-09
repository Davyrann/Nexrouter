<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from "vue";
import { Maximize2, Minus, Plus, RotateCcw } from "@lucide/vue";
import type {
  UsageActiveRequestDTO,
  UsageBreakdownRowDTO,
  UsageRecentRequestDTO,
} from "@/lib/api";
import { XROUTER_PROVIDERS } from "@/data/xrouterProviders";
import { parseHexAmbient } from "@/lib/providerAmbient";
import NexrouterLogo from "@/components/NexrouterLogo.vue";
import ProviderIcon from "@/components/provider/ProviderIcon.vue";

export interface TopologyProviderNodeInput {
  id: string;
  name: string;
  textIcon: string;
  color: string;
  aliases?: string[];
  connected?: boolean;
}

type CardinalPort = "top" | "right" | "bottom" | "left";

interface PositionedNode extends TopologyProviderNodeInput {
  x: number;
  y: number;
  relX: number;
  relY: number;
  theta: number;
  pillW: number;
  pillH: number;
  requests: number;
  promptTokens: number;
  completionTokens: number;
  cost: number;
  errors: number;
  activeCount: number;
  activeModels: string[];
  freshRequest: boolean;
  freshModel: string;
  rgb: string;
  port: CardinalPort;
  pathD: string;
}

const props = defineProps<{
  providers: TopologyProviderNodeInput[];
  byProvider: UsageBreakdownRowDTO[];
  activeRequests: UsageActiveRequestDTO[];
  recentRequests?: UsageRecentRequestDTO[];
  highlightedProvider?: string | null;
  highlightedModel?: string | null;
}>();

const ORDER_STORAGE_KEY = "nexroute.topology.order.v1";
const FRESH_WINDOW_MS = 12_000;
const HUB_W = 148;
const HUB_H = 40;
const PILL_H = 34;

const containerRef = ref<HTMLElement | null>(null);
const containerWidth = ref(720);
const containerHeight = ref(430);
const zoom = ref(1);
const panX = ref(0);
const panY = ref(0);
const dragging = ref(false);
const animateTransform = ref(false);
const dragStart = ref({ x: 0, y: 0, panX: 0, panY: 0 });
const hoveredId = ref<string | null>(null);
const sampledColors = ref<Record<string, string>>({});
const nowMs = ref(Date.now());

// Ring drag-reorder state (snaps purely to the circular/elliptical orbit)
const customOrder = ref<string[]>(loadSavedOrder());
const draggingNodeId = ref<string | null>(null);
const dragTheta = ref<number | null>(null);
const lockedDragScale = ref<number | null>(null);
const nodeDragMoved = ref(false);

let nodeDragOrigin = {
  clientX: 0,
  clientY: 0,
  relX: 0,
  relY: 0,
};

let activePointerId: number | null = null;
let rafId: number | null = null;
let pendingPan: { x: number; y: number } | null = null;
let animTimer: number | null = null;
let freshTickTimer: number | null = null;

function loadSavedOrder(): string[] {
  if (typeof window === "undefined") return [];
  try {
    const raw = window.localStorage.getItem(ORDER_STORAGE_KEY);
    if (!raw) return [];
    const parsed = JSON.parse(raw);
    return Array.isArray(parsed) ? parsed.filter((v): v is string => typeof v === "string") : [];
  } catch {
    return [];
  }
}

function saveOrder(order: string[]) {
  if (typeof window === "undefined") return;
  try {
    if (order.length === 0) {
      window.localStorage.removeItem(ORDER_STORAGE_KEY);
    } else {
      window.localStorage.setItem(ORDER_STORAGE_KEY, JSON.stringify(order));
    }
  } catch {
    // Ignore storage errors
  }
}

function triggerSmoothTransition() {
  animateTransform.value = true;
  if (animTimer !== null) window.clearTimeout(animTimer);
  animTimer = window.setTimeout(() => {
    animateTransform.value = false;
    animTimer = null;
  }, 220);
}

let resizeObs: ResizeObserver | null = null;
onMounted(() => {
  if (containerRef.value) {
    containerWidth.value = containerRef.value.clientWidth || 720;
    containerHeight.value = containerRef.value.clientHeight || 430;
    if (typeof ResizeObserver !== "undefined") {
      resizeObs = new ResizeObserver((entries) => {
        const rect = entries[0]?.contentRect;
        if (rect?.width && rect.width > 0) containerWidth.value = rect.width;
        if (rect?.height && rect.height > 0) containerHeight.value = rect.height;
      });
      resizeObs.observe(containerRef.value);
    }
  }
  freshTickTimer = window.setInterval(() => {
    nowMs.value = Date.now();
  }, 2000);
});

onBeforeUnmount(() => {
  cleanupNodeDragListeners();
  resizeObs?.disconnect();
  resizeObs = null;
  if (rafId !== null) window.cancelAnimationFrame(rafId);
  if (animTimer !== null) window.clearTimeout(animTimer);
  if (freshTickTimer !== null) window.clearInterval(freshTickTimer);
});

const metaById = computed(() => {
  const map = new Map<string, { name: string; textIcon: string; color: string }>();
  for (const p of XROUTER_PROVIDERS) {
    map.set(p.id.toLowerCase(), { name: p.name, textIcon: p.textIcon, color: p.color });
  }
  return map;
});

function estimatePillWidth(name: string, requests: number, isLive: boolean): number {
  const displayLen = Math.min(24, name.trim().length);
  const textPx = displayLen * 6.8;
  const reqPx = requests > 0 ? String(requests).length * 6.2 + 16 : 0;
  const livePx = isLive ? 14 : 0;
  return Math.round(Math.min(220, Math.max(96, 46 + textPx + reqPx + livePx)));
}

function nodeKeys(p: TopologyProviderNodeInput): string[] {
  const keys = new Set<string>([p.id.toLowerCase()]);
  for (const a of p.aliases ?? []) {
    const clean = a.trim().toLowerCase();
    if (clean) keys.add(clean);
  }
  return Array.from(keys);
}

/**
 * Computes exact edge-to-edge Minkowski clearance gap between two pill boxes
 * along the vector connecting their centers.
 */
function boxGap(
  ax: number,
  ay: number,
  aw: number,
  ah: number,
  bx: number,
  by: number,
  bw: number,
  bh: number,
): number {
  const dx = Math.abs(bx - ax);
  const dy = Math.abs(by - ay);
  const dist = Math.hypot(dx, dy);
  if (dist < 1e-4) return -(aw + bw) * 0.5;
  const reqX = (aw + bw) * 0.5;
  const reqY = (ah + bh) * 0.5;
  const tHit = 1 / Math.max(dx / reqX, dy / reqY);
  return dist * (1 - tHit);
}

/**
 * Places N pills strictly on a single ellipse (rx, ry) with equalized
 * edge-to-edge spacing all the way around the ring.
 */
function solveEqualRingAngles(
  pills: Array<{ pillW: number; pillH: number }>,
  rx: number,
  ry: number,
): number[] {
  const n = pills.length;
  if (n === 0) return [];
  if (n === 1) return [-Math.PI / 2];

  // Initial arc-uniform angles starting at 12 o'clock (-PI/2)
  const samples = 720;
  const cumArc: number[] = [0];
  for (let s = 1; s <= samples; s++) {
    const t0 = -Math.PI / 2 + ((s - 1) / samples) * Math.PI * 2;
    const t1 = -Math.PI / 2 + (s / samples) * Math.PI * 2;
    const ds = Math.hypot(
      rx * (Math.cos(t1) - Math.cos(t0)),
      ry * (Math.sin(t1) - Math.sin(t0)),
    );
    cumArc.push(cumArc[s - 1] + ds);
  }
  const totalArc = cumArc[samples];
  const angles: number[] = [];
  for (let i = 0; i < n; i++) {
    const target = (i / n) * totalArc;
    let lo = 0;
    let hi = samples;
    while (lo < hi) {
      const mid = (lo + hi) >> 1;
      if (cumArc[mid] < target) lo = mid + 1;
      else hi = mid;
    }
    angles.push(-Math.PI / 2 + (lo / samples) * Math.PI * 2);
  }

  // Iterative angular relaxation so every adjacent pair around the ring has equal visual gap
  const PASSES = 36;
  const avgRadius = (rx + ry) * 0.5;
  for (let pass = 0; pass < PASSES; pass++) {
    const gaps = new Array<number>(n);
    for (let i = 0; i < n; i++) {
      const next = (i + 1) % n;
      const ax = Math.cos(angles[i]) * rx;
      const ay = Math.sin(angles[i]) * ry;
      const bx = Math.cos(angles[next]) * rx;
      const by = Math.sin(angles[next]) * ry;
      gaps[i] = boxGap(
        ax,
        ay,
        pills[i].pillW,
        pills[i].pillH,
        bx,
        by,
        pills[next].pillW,
        pills[next].pillH,
      );
    }

    const deltas = new Array<number>(n).fill(0);
    for (let i = 0; i < n; i++) {
      const prevGap = gaps[(i - 1 + n) % n];
      const nextGap = gaps[i];
      const diff = nextGap - prevGap;
      deltas[i] = (diff * 0.32) / avgRadius;
    }

    // Keep mean angular shift centered so slot 0 stays anchored at 12 o'clock
    const shift0 = deltas[0];
    for (let i = 0; i < n; i++) {
      angles[i] += deltas[i] - shift0;
    }
  }

  return angles;
}

/**
 * Single spacious elliptical ring layout:
 * - Auto-spaces every pill uniformly around the ellipse curve
 * - Wires emerge strictly from center of Left, Top, Right, and Bottom hub edges
 * - Dragging any pill snaps directly to the circular orbit and auto-rebalances spacing
 */
const layout = computed(() => {
  const statsMap = new Map<string, UsageBreakdownRowDTO>();
  for (const row of props.byProvider) {
    const k = (row.key || "").trim().toLowerCase();
    if (k) statsMap.set(k, row);
  }

  const activeByKey = new Map<string, { count: number; models: string[] }>();
  for (const req of props.activeRequests) {
    const k = (req.provider || "").trim().toLowerCase();
    if (!k) continue;
    const prev = activeByKey.get(k) ?? { count: 0, models: [] };
    prev.count += req.count || 1;
    if (req.model && !prev.models.includes(req.model)) {
      prev.models.push(req.model);
    }
    activeByKey.set(k, prev);
  }

  const freshByKey = new Map<string, string>();
  const currentNow = nowMs.value;
  for (const rec of props.recentRequests ?? []) {
    const ts = Date.parse(rec.timestamp);
    if (Number.isNaN(ts) || currentNow - ts > FRESH_WINDOW_MS) continue;
    const k = (rec.provider || "").trim().toLowerCase();
    if (k && !freshByKey.has(k)) {
      freshByKey.set(k, rec.model || "");
    }
  }

  const merged = new Map<string, TopologyProviderNodeInput>();
  const aliasToCanonical = new Map<string, string>();
  for (const p of props.providers) {
    const cid = p.id.trim().toLowerCase();
    if (!cid || merged.has(cid)) continue;
    merged.set(cid, p);
    for (const k of nodeKeys(p)) {
      aliasToCanonical.set(k, cid);
    }
  }

  for (const [k, row] of statsMap.entries()) {
    if (!k || merged.has(k) || aliasToCanonical.has(k)) continue;
    const meta = metaById.value.get(k);
    merged.set(k, {
      id: k,
      name: meta?.name || row.label || k,
      textIcon: meta?.textIcon || k.slice(0, 2).toUpperCase(),
      color: meta?.color || "#A1A1AA",
      connected: true,
    });
    aliasToCanonical.set(k, k);
  }
  for (const [k] of activeByKey.entries()) {
    if (!k || merged.has(k) || aliasToCanonical.has(k)) continue;
    const meta = metaById.value.get(k);
    merged.set(k, {
      id: k,
      name: meta?.name || k,
      textIcon: meta?.textIcon || k.slice(0, 2).toUpperCase(),
      color: meta?.color || "#22C55E",
      connected: true,
    });
    aliasToCanonical.set(k, k);
  }

  const enriched = Array.from(merged.values()).map((p) => {
    const keys = nodeKeys(p);
    let requests = 0;
    let promptTokens = 0;
    let completionTokens = 0;
    let cost = 0;
    let errors = 0;
    let activeCount = 0;
    const activeModels: string[] = [];
    let freshRequest = false;
    let freshModel = "";

    const matchedStatKeys = new Set<string>();
    for (const k of keys) {
      const st = statsMap.get(k);
      if (st && !matchedStatKeys.has(k)) {
        matchedStatKeys.add(k);
        requests += st.requests || 0;
        promptTokens += st.promptTokens || 0;
        completionTokens += st.completionTokens || 0;
        cost += st.cost || 0;
        errors += st.errors || 0;
      }
      const act = activeByKey.get(k);
      if (act) {
        activeCount += act.count;
        for (const m of act.models) {
          if (!activeModels.includes(m)) activeModels.push(m);
        }
      }
      const fm = freshByKey.get(k);
      if (fm !== undefined && !freshRequest) {
        freshRequest = true;
        freshModel = fm;
      }
    }

    const isLive = activeCount > 0 || freshRequest;
    const pillW = estimatePillWidth(p.name, requests, isLive);
    return {
      ...p,
      requests,
      promptTokens,
      completionTokens,
      cost,
      errors,
      activeCount,
      activeModels,
      freshRequest,
      freshModel,
      pillW,
      pillH: PILL_H,
    };
  });

  const orderIdx = new Map<string, number>();
  customOrder.value.forEach((id, i) => orderIdx.set(id, i));

  enriched.sort((a, b) => {
    const ia = orderIdx.get(a.id);
    const ib = orderIdx.get(b.id);
    if (ia !== undefined && ib !== undefined) return ia - ib;
    if (ia !== undefined) return -1;
    if (ib !== undefined) return 1;
    if (a.activeCount !== b.activeCount) return b.activeCount - a.activeCount;
    if (a.requests !== b.requests) return b.requests - a.requests;
    return a.name.localeCompare(b.name);
  });

  const list = enriched.slice(0, 24);
  const count = list.length;

  if (count === 0) {
    return {
      nodes: [] as PositionedNode[],
      worldW: 840,
      worldH: 430,
      cx: 420,
      cy: 215,
      rx: 300,
      ry: 170,
      aliasToCanonical,
    };
  }

  const avgW = list.reduce((s, n) => s + n.pillW, 0) / count;
  const estPerimeter = count * (avgW * 0.44 + PILL_H * 0.72 + 28);
  let ry = Math.max(166, Math.round(estPerimeter / 8.8));
  let rx = Math.max(290, Math.round(ry * 1.78));

  // Ensure every adjacent pill pair gets generous >= 22px equalized spacing
  let angles = solveEqualRingAngles(list, rx, ry);
  for (let bump = 0; bump < 4 && count > 2; bump++) {
    let minGap = Infinity;
    for (let i = 0; i < count; i++) {
      const next = (i + 1) % count;
      const g = boxGap(
        Math.cos(angles[i]) * rx,
        Math.sin(angles[i]) * ry,
        list[i].pillW,
        list[i].pillH,
        Math.cos(angles[next]) * rx,
        Math.sin(angles[next]) * ry,
        list[next].pillW,
        list[next].pillH,
      );
      if (g < minGap) minGap = g;
    }
    if (minGap >= 22) break;
    ry = Math.round(ry * 1.12);
    rx = Math.round(rx * 1.12);
    angles = solveEqualRingAngles(list, rx, ry);
  }

  const relPositions = list.map((p, i) => {
    const isDragged = draggingNodeId.value === p.id && nodeDragMoved.value && dragTheta.value !== null;
    const theta = isDragged ? (dragTheta.value as number) : angles[i];
    return {
      theta,
      dx: Math.cos(theta) * rx,
      dy: Math.sin(theta) * ry,
    };
  });

  let minX = -HUB_W / 2;
  let maxX = HUB_W / 2;
  let minY = -HUB_H / 2;
  let maxY = HUB_H / 2;
  list.forEach((p, i) => {
    const pos = relPositions[i];
    minX = Math.min(minX, pos.dx - p.pillW / 2);
    maxX = Math.max(maxX, pos.dx + p.pillW / 2);
    minY = Math.min(minY, pos.dy - p.pillH / 2);
    maxY = Math.max(maxY, pos.dy + p.pillH / 2);
  });

  const PAD_X = 64;
  const PAD_Y = 58;
  const halfSpanX = Math.max(Math.abs(minX), Math.abs(maxX)) + PAD_X;
  const halfSpanY = Math.max(Math.abs(minY), Math.abs(maxY)) + PAD_Y;
  const worldW = Math.max(840, Math.round(halfSpanX * 2));
  const worldH = Math.max(430, Math.round(halfSpanY * 2));
  const cx = worldW / 2;
  const cy = worldH / 2;

  const positioned: PositionedNode[] = list.map((p, idx) => {
    const { dx: relX, dy: relY, theta } = relPositions[idx];
    const x = cx + relX;
    const y = cy + relY;
    const rgb = sampledColors.value[p.id] || parseHexAmbient(p.color).rgb;

    // Select cardinal hub port (center of Left, Top, Right, or Bottom edge)
    let port: CardinalPort;
    if (Math.abs(relX / rx) >= Math.abs(relY / ry)) {
      port = relX >= 0 ? "right" : "left";
    } else {
      port = relY < 0 ? "top" : "bottom";
    }

    let sx = cx;
    let sy = cy;
    let nx = 0;
    let ny = 0;
    let tx = x;
    let ty = y;

    if (port === "top") {
      sx = cx;
      sy = cy - HUB_H / 2;
      ny = -1;
      ty = y < sy ? y + p.pillH / 2 : y - p.pillH / 2;
    } else if (port === "bottom") {
      sx = cx;
      sy = cy + HUB_H / 2;
      ny = 1;
      ty = y > sy ? y - p.pillH / 2 : y + p.pillH / 2;
    } else if (port === "right") {
      sx = cx + HUB_W / 2;
      sy = cy;
      nx = 1;
      tx = x > sx ? x - p.pillW / 2 : x + p.pillW / 2;
    } else {
      sx = cx - HUB_W / 2;
      sy = cy;
      nx = -1;
      tx = x < sx ? x + p.pillW / 2 : x - p.pillW / 2;
    }

    let c1x: number;
    let c1y: number;
    let c2x: number;
    let c2y: number;
    if (nx === 0) {
      const dist = Math.max(36, Math.abs(ty - sy) * 0.56);
      c1x = sx;
      c1y = sy + ny * dist;
      c2x = tx;
      c2y = ty - ny * dist;
    } else {
      const dist = Math.max(44, Math.abs(tx - sx) * 0.52);
      c1x = sx + nx * dist;
      c1y = sy;
      c2x = tx - nx * dist;
      c2y = ty;
    }

    const pathD = `M ${sx.toFixed(1)} ${sy.toFixed(1)} C ${c1x.toFixed(1)} ${c1y.toFixed(1)}, ${c2x.toFixed(1)} ${c2y.toFixed(1)}, ${tx.toFixed(1)} ${ty.toFixed(1)}`;

    return {
      ...p,
      x,
      y,
      relX,
      relY,
      theta,
      rgb,
      port,
      pathD,
    };
  });

  return {
    nodes: positioned,
    worldW,
    worldH,
    cx,
    cy,
    rx,
    ry,
    aliasToCanonical,
  };
});

const nodes = computed(() => layout.value.nodes);
const hasCustomArrangement = computed(() => customOrder.value.length > 0);

const effectiveScale = computed(() => {
  if (lockedDragScale.value !== null) {
    return lockedDragScale.value;
  }
  const fitW = (containerWidth.value - 20) / layout.value.worldW;
  const fitH = (containerHeight.value - 20) / layout.value.worldH;
  const fit = Math.min(1, Math.max(0.42, Math.min(fitW, fitH)));
  return Number((fit * zoom.value).toFixed(3));
});

const highlightedCanonicalId = computed(() => {
  const raw = (props.highlightedProvider || "").trim().toLowerCase();
  if (!raw) return null;
  return layout.value.aliasToCanonical.get(raw) ?? raw;
});

function isNodeLive(node: PositionedNode): boolean {
  return node.activeCount > 0 || node.freshRequest;
}

function isNodeHighlighted(node: PositionedNode): boolean {
  if (draggingNodeId.value === node.id) return true;
  if (hoveredId.value === node.id) return true;
  if (highlightedCanonicalId.value && highlightedCanonicalId.value === node.id.toLowerCase()) {
    return true;
  }
  return false;
}

function isWireLit(node: PositionedNode): boolean {
  return isNodeLive(node) || isNodeHighlighted(node);
}

const activeLiveNodes = computed(() => nodes.value.filter((n) => isNodeLive(n)));

const hoveredNode = computed(
  () =>
    nodes.value.find((n) => n.id === hoveredId.value) ??
    (highlightedCanonicalId.value
      ? nodes.value.find((n) => n.id.toLowerCase() === highlightedCanonicalId.value) ?? null
      : null),
);

const totalActiveRequests = computed(() =>
  props.activeRequests.reduce((acc, r) => acc + (r.count || 1), 0),
);

function shortModelName(raw: string): string {
  if (!raw) return "";
  const parts = raw.split("/");
  return parts[parts.length - 1] || raw;
}

function zoomIn() {
  triggerSmoothTransition();
  zoom.value = Math.min(2.4, Number((zoom.value + 0.22).toFixed(2)));
}

function zoomOut() {
  triggerSmoothTransition();
  zoom.value = Math.max(0.55, Number((zoom.value - 0.22).toFixed(2)));
}

function resetView() {
  triggerSmoothTransition();
  zoom.value = 1;
  panX.value = 0;
  panY.value = 0;
}

function resetArrangement() {
  customOrder.value = [];
  saveOrder([]);
  resetView();
}

function normalizeClockwise(theta: number): number {
  const twoPi = Math.PI * 2;
  return (((theta + Math.PI / 2) % twoPi) + twoPi) % twoPi;
}

function onWindowNodePointerMove(e: PointerEvent) {
  if (!draggingNodeId.value) return;
  const dxScreen = e.clientX - nodeDragOrigin.clientX;
  const dyScreen = e.clientY - nodeDragOrigin.clientY;
  if (!nodeDragMoved.value && Math.hypot(dxScreen, dyScreen) < 3) return;

  nodeDragMoved.value = true;
  hoveredId.value = null;

  const scale = lockedDragScale.value || 1;
  const rawDx = nodeDragOrigin.relX + dxScreen / scale;
  const rawDy = nodeDragOrigin.relY + dyScreen / scale;

  const { rx, ry } = layout.value;
  const nextTheta = Math.atan2(rawDy / ry, rawDx / rx);
  dragTheta.value = nextTheta;

  // Determine target ring slot from clockwise angle and live-reorder with equal spacing
  const currentIds = nodes.value.map((n) => n.id);
  const count = currentIds.length;
  const curIdx = currentIds.indexOf(draggingNodeId.value);
  if (count > 1 && curIdx >= 0) {
    const cw = normalizeClockwise(nextTheta);
    const targetIdx = Math.round((cw / (Math.PI * 2)) * count) % count;
    if (targetIdx !== curIdx) {
      const nextOrder = [...currentIds];
      const [moved] = nextOrder.splice(curIdx, 1);
      nextOrder.splice(targetIdx, 0, moved);
      customOrder.value = nextOrder;
    }
  }
}

function cleanupNodeDragListeners() {
  if (typeof window === "undefined") return;
  window.removeEventListener("pointermove", onWindowNodePointerMove);
  window.removeEventListener("pointerup", onWindowNodePointerUp);
  window.removeEventListener("pointercancel", onWindowNodePointerUp);
}

function onWindowNodePointerUp() {
  cleanupNodeDragListeners();
  if (draggingNodeId.value && nodeDragMoved.value && customOrder.value.length > 0) {
    saveOrder(customOrder.value);
  }
  draggingNodeId.value = null;
  dragTheta.value = null;
  lockedDragScale.value = null;
  nodeDragMoved.value = false;
}

function onNodePointerDown(e: PointerEvent, node: PositionedNode) {
  if (e.button !== 0) return;
  animateTransform.value = false;
  draggingNodeId.value = node.id;
  dragTheta.value = node.theta;
  lockedDragScale.value = effectiveScale.value;
  nodeDragMoved.value = false;
  nodeDragOrigin = {
    clientX: e.clientX,
    clientY: e.clientY,
    relX: node.relX,
    relY: node.relY,
  };
  window.addEventListener("pointermove", onWindowNodePointerMove);
  window.addEventListener("pointerup", onWindowNodePointerUp);
  window.addEventListener("pointercancel", onWindowNodePointerUp);
}

function onWheel(e: WheelEvent) {
  if (!containerRef.value) return;
  animateTransform.value = false;
  const prevZoom = zoom.value;
  const factor = e.deltaY < 0 ? 1.09 : 0.92;
  const nextZoom = Math.min(2.4, Math.max(0.55, Number((prevZoom * factor).toFixed(3))));
  if (nextZoom === prevZoom) return;

  const rect = containerRef.value.getBoundingClientRect();
  const cursorX = e.clientX - (rect.left + rect.width / 2);
  const cursorY = e.clientY - (rect.top + rect.height / 2);
  const ratio = nextZoom / prevZoom;

  panX.value = cursorX - (cursorX - panX.value) * ratio;
  panY.value = cursorY - (cursorY - panY.value) * ratio;
  zoom.value = nextZoom;
}

function onPointerDown(e: PointerEvent) {
  if (e.button !== 0) return;
  if ((e.target as HTMLElement)?.closest("[data-topo-controls]")) return;
  if ((e.target as HTMLElement)?.closest("[data-topo-node]")) return;

  animateTransform.value = false;
  dragging.value = true;
  hoveredId.value = null;
  activePointerId = e.pointerId;
  dragStart.value = { x: e.clientX, y: e.clientY, panX: panX.value, panY: panY.value };
  try {
    containerRef.value?.setPointerCapture(e.pointerId);
  } catch {
    // Pointer capture optional fallback
  }
}

function onPointerMove(e: PointerEvent) {
  if (!dragging.value || e.pointerId !== activePointerId) return;
  pendingPan = {
    x: dragStart.value.panX + (e.clientX - dragStart.value.x),
    y: dragStart.value.panY + (e.clientY - dragStart.value.y),
  };
  if (rafId === null) {
    rafId = window.requestAnimationFrame(() => {
      rafId = null;
      if (pendingPan) {
        panX.value = pendingPan.x;
        panY.value = pendingPan.y;
      }
    });
  }
}

function onPointerUp(e: PointerEvent) {
  if (!dragging.value) return;
  if (activePointerId !== null && e.pointerId !== activePointerId) return;
  if (rafId !== null) {
    window.cancelAnimationFrame(rafId);
    rafId = null;
  }
  if (pendingPan) {
    panX.value = pendingPan.x;
    panY.value = pendingPan.y;
    pendingPan = null;
  }
  try {
    if (activePointerId !== null && containerRef.value?.hasPointerCapture(activePointerId)) {
      containerRef.value.releasePointerCapture(activePointerId);
    }
  } catch {
    // Ignore if already released
  }
  activePointerId = null;
  dragging.value = false;
}

function formatNum(n: number): string {
  return n.toLocaleString();
}
</script>

<template>
  <div
    ref="containerRef"
    class="relative h-[340px] sm:h-[430px] w-full overflow-hidden rounded-[8px] border border-[#27272A] bg-[#0B0B0E] select-none touch-none"
    :class="dragging || draggingNodeId ? 'cursor-grabbing' : 'cursor-grab'"
    @pointerdown="onPointerDown"
    @pointermove="onPointerMove"
    @pointerup="onPointerUp"
    @pointercancel="onPointerUp"
    @wheel.prevent="onWheel"
    @dblclick="resetView"
  >
    <!-- Live Routing Status Legend (Top-Left, minimal) -->
    <div
      v-if="activeLiveNodes.length > 0"
      class="pointer-events-none absolute left-3 top-3 z-30 flex items-center gap-2 rounded-[6px] border border-[#1E1E22] bg-[#0B0B0E]/85 px-2.5 py-1 font-mono text-[10px] backdrop-blur-sm"
    >
      <span class="inline-flex items-center gap-1.5 text-[#86EFAC]">
        <span class="h-1.5 w-1.5 rounded-full bg-[#22C55E] animate-pulse" />
        <span>
          routing live:
          {{
            activeLiveNodes
              .slice(0, 2)
              .map((n) => `${n.name}${n.activeModels[0] ? ` (${shortModelName(n.activeModels[0])})` : n.freshModel ? ` (${shortModelName(n.freshModel)})` : ""}`)
              .join(", ")
          }}
        </span>
      </span>
    </div>

    <!-- Interactive Pan/Zoom Stage -->
    <div
      :class="[
        'absolute left-1/2 top-1/2 will-change-transform',
        animateTransform ? 'transition-transform duration-200 ease-out' : '',
        dragging ? 'pointer-events-none' : '',
      ]"
      :style="{
        width: `${layout.worldW}px`,
        height: `${layout.worldH}px`,
        transform: `translate3d(calc(-50% + ${panX}px), calc(-50% + ${panY}px), 0) scale(${effectiveScale})`,
      }"
    >
      <div class="relative h-full w-full">
        <!-- Curved SVG Connection Wires & Ring Orbit Guide -->
        <svg
          :viewBox="`0 0 ${layout.worldW} ${layout.worldH}`"
          class="pointer-events-none absolute inset-0 h-full w-full overflow-visible"
        >
          <defs>
            <filter id="topo-glow" x="-30%" y="-30%" width="160%" height="160%">
              <feGaussianBlur stdDeviation="2.8" result="blur" />
              <feMerge>
                <feMergeNode in="blur" />
                <feMergeNode in="SourceGraphic" />
              </feMerge>
            </filter>
          </defs>

          <!-- Elliptical ring track shown softly while dragging a node -->
          <ellipse
            v-if="draggingNodeId && nodeDragMoved"
            :cx="layout.cx"
            :cy="layout.cy"
            :rx="layout.rx"
            :ry="layout.ry"
            fill="none"
            stroke="rgba(244, 244, 245, 0.22)"
            stroke-width="1"
            stroke-dasharray="4 6"
          />

          <!-- Idle wires stay quiet & subtle; ONLY live-request or inspected wires illuminate -->
          <path
            v-for="node in nodes"
            :key="`edge-base-${node.id}`"
            :d="node.pathD"
            fill="none"
            :stroke="
              isNodeLive(node)
                ? `rgba(${node.rgb}, 0.92)`
                : isNodeHighlighted(node)
                  ? `rgba(${node.rgb}, 0.72)`
                  : 'rgba(63, 63, 70, 0.34)'
            "
            :stroke-width="isNodeLive(node) ? 2.1 : isNodeHighlighted(node) ? 1.6 : 1"
            :filter="isWireLit(node) ? 'url(#topo-glow)' : undefined"
          />

          <!-- Animated energy stream ONLY on wires carrying an active/live request or traced hover -->
          <path
            v-for="node in nodes.filter((n) => isWireLit(n))"
            :key="`edge-flow-${node.id}`"
            :d="node.pathD"
            fill="none"
            :stroke="`rgba(${node.rgb}, 1)`"
            :stroke-width="isNodeLive(node) ? 2.3 : 1.7"
            stroke-dasharray="6 14"
            stroke-linecap="round"
            class="topo-flow-line"
          />

          <!-- Traveling luminous pulse orb along LIVE in-flight request wires -->
          <circle
            v-for="node in activeLiveNodes"
            :key="`edge-orb-${node.id}`"
            r="3.2"
            :fill="`rgb(${node.rgb})`"
            filter="url(#topo-glow)"
          >
            <animateMotion
              dur="1.15s"
              repeatCount="indefinite"
              :path="node.pathD"
            />
          </circle>
        </svg>

        <!-- Central Nexrouter Hub Node -->
        <div
          class="absolute z-20 -translate-x-1/2 -translate-y-1/2"
          :style="{
            left: `${layout.cx}px`,
            top: `${layout.cy}px`,
            width: `${HUB_W}px`,
            height: `${HUB_H}px`,
          }"
        >
          <div
            :class="[
              'flex h-full w-full items-center justify-center gap-2 rounded-[6px] border px-3 font-mono text-[12px] font-semibold tracking-tight transition-all duration-200',
              activeLiveNodes.length > 0
                ? 'cs-ambient-ok'
                : 'border-[#3F3F46] bg-[#111114] text-[#F4F4F5] shadow-[0_0_24px_-10px_rgba(250,250,250,0.16)]',
            ]"
          >
            <NexrouterLogo :size="17" />
            <span>Nexrouter</span>
            <span
              v-if="totalActiveRequests > 0"
              class="rounded-[4px] bg-[#22C55E]/20 px-1.5 py-0.5 text-[10px] text-[#86EFAC] tabular-nums"
            >
              {{ totalActiveRequests }} live
            </span>
          </div>
        </div>

        <!-- Outer Ring Provider Nodes (Ring-Snapped + Auto-Equalized Spacing) -->
        <button
          v-for="node in nodes"
          :key="`node-${node.id}`"
          data-topo-node
          type="button"
          :class="[
            'group absolute z-10 -translate-x-1/2 -translate-y-1/2 flex items-center gap-2 rounded-[6px] border px-2.5 py-1.5 text-left whitespace-nowrap',
            draggingNodeId === node.id
              ? 'z-30 cursor-grabbing transition-none'
              : 'cursor-grab transition-[left,top,border-color,box-shadow,background-color] duration-200 ease-out',
          ]"
          :style="{
            left: `${node.x}px`,
            top: `${node.y}px`,
            borderColor: isNodeLive(node)
              ? `rgba(${node.rgb}, 0.78)`
              : isNodeHighlighted(node)
                ? `rgba(${node.rgb}, 0.56)`
                : '#27272A',
            backgroundColor: '#111114',
            backgroundImage: isWireLit(node)
              ? `radial-gradient(120% 150% at 12% 0%, rgba(${node.rgb}, ${isNodeLive(node) ? 0.28 : 0.18}), transparent 74%)`
              : undefined,
            boxShadow: isNodeLive(node)
              ? `0 0 22px -4px rgba(${node.rgb}, 0.65)`
              : isNodeHighlighted(node)
                ? `0 0 16px -6px rgba(${node.rgb}, 0.45)`
                : undefined,
          }"
          @pointerdown.stop="onNodePointerDown($event, node)"
          @mouseenter="!draggingNodeId && (hoveredId = node.id)"
          @mouseleave="hoveredId = hoveredId === node.id ? null : hoveredId"
          @focus="!draggingNodeId && (hoveredId = node.id)"
          @blur="hoveredId = hoveredId === node.id ? null : hoveredId"
        >
          <span class="flex h-4 w-4 shrink-0 items-center justify-center">
            <ProviderIcon
              :provider-id="node.id"
              :name="node.name"
              :text-icon="node.textIcon"
              :color="node.color"
              :size="16"
              @ambient="(rgb) => { sampledColors[node.id] = rgb; }"
            />
          </span>
          <span class="max-w-[148px] truncate text-[11px] font-medium text-[#E4E4E7] group-hover:text-white">
            {{ node.name }}
          </span>
          <span
            v-if="isNodeLive(node)"
            class="h-1.5 w-1.5 shrink-0 rounded-full bg-[#22C55E] animate-pulse"
          />
          <span
            v-else-if="node.requests > 0"
            class="rounded-[3px] border border-[#27272A] bg-[#09090B] px-1 font-mono text-[9px] text-[#A1A1AA] tabular-nums"
          >
            {{ node.requests }}
          </span>
        </button>
      </div>
    </div>

    <!-- Empty topology hint when no providers exist -->
    <div
      v-if="nodes.length === 0"
      class="pointer-events-none absolute inset-x-0 bottom-5 text-center font-mono text-[11px] text-[#71717A]"
    >
      Tambahkan koneksi provider untuk melihat jalur routing di topologi.
    </div>

    <!-- Hover / Traced Provider Telemetry Tooltip -->
    <div
      v-if="hoveredNode && !dragging && !draggingNodeId"
      class="pointer-events-none absolute right-3 top-3 z-30 max-w-[calc(100%-24px)] sm:min-w-[215px] rounded-[6px] border border-[#27272A] bg-[#111114]/95 p-3 shadow-xl backdrop-blur-sm space-y-1.5"
    >
      <div class="flex items-center justify-between gap-2">
        <span class="text-[12px] font-semibold text-[#FAFAFA] truncate">{{ hoveredNode.name }}</span>
        <span
          :class="[
            'rounded-[4px] px-1.5 py-0.5 font-mono text-[10px]',
            isNodeLive(hoveredNode)
              ? 'cs-ambient-ok'
              : hoveredNode.requests > 0
                ? 'border border-[#27272A] bg-[#18181B] text-[#D4D4D8]'
                : 'cs-ambient-idle',
          ]"
        >
          {{
            isNodeLive(hoveredNode)
              ? `${hoveredNode.activeCount || 1} live`
              : hoveredNode.requests > 0
                ? `${hoveredNode.requests} req`
                : "standby"
          }}
        </span>
      </div>
      <div
        v-if="hoveredNode.activeModels[0] || hoveredNode.freshModel || props.highlightedModel"
        class="truncate rounded-[4px] border border-[#27272A] bg-[#09090B] px-2 py-1 font-mono text-[10px] text-[#86EFAC]"
      >
        model: {{ hoveredNode.activeModels[0] || hoveredNode.freshModel || props.highlightedModel }}
      </div>
      <div class="grid grid-cols-2 gap-x-3 gap-y-1 font-mono text-[11px] tabular-nums">
        <span class="text-[#71717A]">input</span>
        <span class="text-right text-[#FB923C]">{{ formatNum(hoveredNode.promptTokens) }}</span>
        <span class="text-[#71717A]">output</span>
        <span class="text-right text-[#4ADE80]">{{ formatNum(hoveredNode.completionTokens) }}</span>
        <span class="text-[#71717A]">est. cost</span>
        <span class="text-right text-[#FBBF24]">${{ hoveredNode.cost.toFixed(4) }}</span>
        <template v-if="hoveredNode.errors > 0">
          <span class="text-[#71717A]">errors</span>
          <span class="text-right text-[#FCA5A5]">{{ hoveredNode.errors }}</span>
        </template>
      </div>
    </div>

    <!-- Bottom-Left Zoom & Reset Arrangement Controls -->
    <div
      data-topo-controls
      class="absolute bottom-3 left-3 z-30 flex flex-col overflow-hidden rounded-[6px] border border-[#27272A] bg-[#111114]/95 shadow-md"
    >
      <button
        type="button"
        class="flex h-7 w-7 items-center justify-center text-[#A1A1AA] hover:bg-[#18181B] hover:text-[#FAFAFA] border-b border-[#1E1E22] cursor-pointer"
        aria-label="Zoom in"
        @click="zoomIn"
      >
        <Plus class="h-3.5 w-3.5" />
      </button>
      <button
        type="button"
        class="flex h-7 w-7 items-center justify-center text-[#A1A1AA] hover:bg-[#18181B] hover:text-[#FAFAFA] border-b border-[#1E1E22] cursor-pointer"
        aria-label="Zoom out"
        @click="zoomOut"
      >
        <Minus class="h-3.5 w-3.5" />
      </button>
      <button
        type="button"
        :class="[
          'flex h-7 w-7 items-center justify-center text-[#A1A1AA] hover:bg-[#18181B] hover:text-[#FAFAFA] cursor-pointer',
          hasCustomArrangement ? 'border-b border-[#1E1E22]' : '',
        ]"
        aria-label="Reset zoom"
        @click="resetView"
      >
        <Maximize2 class="h-3 w-3" />
      </button>
      <button
        v-if="hasCustomArrangement"
        type="button"
        class="flex h-7 w-7 items-center justify-center text-[#A1A1AA] hover:bg-[#18181B] hover:text-[#FAFAFA] cursor-pointer"
        title="Reset susunan provider"
        aria-label="Reset susunan provider"
        @click="resetArrangement"
      >
        <RotateCcw class="h-3 w-3" />
      </button>
    </div>
  </div>
</template>

<style scoped>
@keyframes topo-dash {
  from {
    stroke-dashoffset: 40;
  }
  to {
    stroke-dashoffset: 0;
  }
}

.topo-flow-line {
  animation: topo-dash 1.1s linear infinite;
}
</style>
