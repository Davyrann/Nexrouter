<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from "vue";
import {
  AlertCircle,
  ArrowDown,
  ArrowUp,
  ArrowUpRight,
  BarChart3,
  Clock,
  FileText,
  RefreshCw,
  Search,
  Sparkles,
  Trophy,
  Wallet,
  X,
} from "@lucide/vue";
import {
  apiFetch,
  type CatalogProviderDTO,
  type ProviderConnectionDTO,
  type ProviderNodeDTO,
  type RequestDetailFullDTO,
  type RequestDetailSummaryDTO,
  type UsageBreakdownRowDTO,
  type UsageDailyPointDTO,
  type UsageRecentRequestDTO,
  type UsageStatsResponseDTO,
} from "@/lib/api";
import { XROUTER_PROVIDERS } from "@/data/xrouterProviders";
import { buildReadyProviderInfo } from "@/lib/modelAvailability";
import AppModal from "@/components/AppModal.vue";
import AppSelect, { type SelectOption } from "@/components/AppSelect.vue";
import ProviderTopologyGraph, {
  type TopologyProviderNodeInput,
} from "@/components/usage/ProviderTopologyGraph.vue";
import UsageTrendChart from "@/components/usage/UsageTrendChart.vue";
import UsageActivityHeatmap from "@/components/usage/UsageActivityHeatmap.vue";

type UsageTab = "overview" | "details" | "errors" | "leaderboard" | "savings";
type PeriodKey = "today" | "24h" | "7d" | "30d" | "60d" | "all";

const TABS: { id: UsageTab; label: string; icon: typeof BarChart3 }[] = [
  { id: "overview", label: "Overview", icon: BarChart3 },
  { id: "details", label: "Details", icon: FileText },
  { id: "errors", label: "Errors", icon: AlertCircle },
  { id: "leaderboard", label: "Leaderboard", icon: Trophy },
  { id: "savings", label: "Savings", icon: Sparkles },
];

const PERIODS: { id: PeriodKey; label: string }[] = [
  { id: "today", label: "Today" },
  { id: "24h", label: "24H" },
  { id: "7d", label: "7D" },
  { id: "30d", label: "30D" },
  { id: "60d", label: "60D" },
  { id: "all", label: "All" },
];

const DETAIL_STATUS_OPTIONS: SelectOption[] = [
  { value: "all", label: "Status: All" },
  { value: "success", label: "Status: Success" },
  { value: "error", label: "Status: Error" },
];

const activeTab = ref<UsageTab>("overview");
const period = ref<PeriodKey>("today");

const stats = ref<UsageStatsResponseDTO | null>(null);
const heatmapDays = ref<UsageDailyPointDTO[]>([]);
const loading = ref(true);
const loadError = ref<string | null>(null);

const connections = ref<ProviderConnectionDTO[]>([]);
const catalogProviders = ref<CatalogProviderDTO[]>([]);
const providerNodes = ref<ProviderNodeDTO[]>([]);

// Details & Errors tab state
const detailItems = ref<RequestDetailSummaryDTO[]>([]);
const detailTotal = ref(0);
const detailsLoading = ref(false);
const detailSearch = ref("");
const detailStatus = ref("all");

const errorItems = ref<RequestDetailSummaryDTO[]>([]);
const errorsLoading = ref(false);

// Request inspector modal
const inspectingId = ref<string | null>(null);
const inspectedDetail = ref<RequestDetailFullDTO | null>(null);
const inspectingLoading = ref(false);
const inspectingError = ref<string | null>(null);
const hoveredRecent = ref<UsageRecentRequestDTO | null>(null);

let usageStream: EventSource | null = null;
let detailSearchTimer: number | null = null;

async function fetchProvidersContext() {
  try {
    const [provRes, nodesRes] = await Promise.all([
      apiFetch<{ connections?: ProviderConnectionDTO[]; catalog?: CatalogProviderDTO[] }>("/api/providers"),
      apiFetch<{ nodes?: ProviderNodeDTO[] }>("/api/provider-nodes"),
    ]);
    connections.value = provRes.connections ?? [];
    catalogProviders.value = provRes.catalog ?? [];
    providerNodes.value = nodesRes.nodes ?? [];
  } catch {
    // Non-fatal: topology still renders providers from usage records
  }
}

async function fetchHeatmapHistory() {
  try {
    const res = await apiFetch<UsageStatsResponseDTO>("/api/usage/stats?period=all");
    heatmapDays.value = res.byDay ?? [];
  } catch {
    // Fallback to current period stats.byDay
  }
}

async function fetchStats(silent: boolean) {
  if (!silent && !stats.value) {
    loading.value = true;
  }
  try {
    const res = await apiFetch<UsageStatsResponseDTO>(
      `/api/usage/stats?period=${encodeURIComponent(period.value)}`,
    );
    stats.value = res;
    if (period.value === "all" && res.byDay) {
      heatmapDays.value = res.byDay;
    }
    loadError.value = null;
  } catch (err) {
    if (!silent) {
      loadError.value = err instanceof Error ? err.message : "Gagal memuat statistik penggunaan";
    }
  } finally {
    loading.value = false;
  }
}

function connectUsageStream() {
  disconnectUsageStream();
  if (typeof EventSource === "undefined") return;
  const es = new EventSource(
    `/api/usage/stream?period=${encodeURIComponent(period.value)}`,
    { withCredentials: true },
  );
  usageStream = es;

  es.onmessage = (ev) => {
    try {
      const payload = JSON.parse(ev.data) as UsageStatsResponseDTO & { _type?: string };
      if (payload._type === "pending") {
        if (stats.value) {
          stats.value = {
            ...stats.value,
            activeRequests: payload.activeRequests ?? [],
          };
        }
        return;
      }
      stats.value = payload;
      if (period.value === "all" && payload.byDay) {
        heatmapDays.value = payload.byDay;
      } else {
        void fetchHeatmapHistory();
      }
      loading.value = false;
      loadError.value = null;
    } catch {
      // Ignore malformed SSE event
    }
  };

  es.onerror = () => {
    // EventSource retries automatically; initial fetchStats handles immediate data
  };
}

function disconnectUsageStream() {
  if (usageStream) {
    usageStream.close();
    usageStream = null;
  }
}

async function fetchDetails() {
  detailsLoading.value = true;
  try {
    const params = new URLSearchParams({ limit: "60" });
    if (detailStatus.value !== "all") params.set("status", detailStatus.value);
    if (detailSearch.value.trim()) params.set("q", detailSearch.value.trim());
    const res = await apiFetch<{ items?: RequestDetailSummaryDTO[]; total?: number }>(
      `/api/usage/request-details?${params.toString()}`,
    );
    detailItems.value = res.items ?? [];
    detailTotal.value = res.total ?? detailItems.value.length;
  } catch {
    // Keep existing items on transient error
  } finally {
    detailsLoading.value = false;
  }
}

async function fetchErrors() {
  errorsLoading.value = true;
  try {
    const res = await apiFetch<{ items?: RequestDetailSummaryDTO[] }>(
      "/api/usage/request-details?status=error&limit=60",
    );
    errorItems.value = res.items ?? [];
  } catch {
    // Keep existing items
  } finally {
    errorsLoading.value = false;
  }
}

async function openInspector(id: string) {
  inspectingId.value = id;
  inspectedDetail.value = null;
  inspectingError.value = null;
  inspectingLoading.value = true;
  try {
    const res = await apiFetch<{ detail: RequestDetailFullDTO }>(
      `/api/usage/request-details/${encodeURIComponent(id)}`,
    );
    inspectedDetail.value = res.detail;
  } catch (err) {
    inspectingError.value = err instanceof Error ? err.message : "Detail request tidak tersedia";
  } finally {
    inspectingLoading.value = false;
  }
}

onMounted(() => {
  void fetchProvidersContext();
  void fetchStats(false);
  void fetchHeatmapHistory();
  connectUsageStream();
});

onBeforeUnmount(() => {
  disconnectUsageStream();
  if (detailSearchTimer !== null) {
    window.clearTimeout(detailSearchTimer);
  }
});

watch(period, () => {
  void fetchStats(true);
  connectUsageStream();
});

watch(activeTab, (tab) => {
  if (tab === "details") void fetchDetails();
  if (tab === "errors") void fetchErrors();
});

watch(detailStatus, () => {
  if (activeTab.value === "details") void fetchDetails();
});

watch(detailSearch, () => {
  if (activeTab.value !== "details") return;
  if (detailSearchTimer !== null) window.clearTimeout(detailSearchTimer);
  detailSearchTimer = window.setTimeout(() => {
    void fetchDetails();
  }, 220);
});

const totals = computed(() => {
  return (
    stats.value?.totals ?? {
      requests: 0,
      promptTokens: 0,
      completionTokens: 0,
      cachedTokens: 0,
      totalTokens: 0,
      cost: 0,
      errors: 0,
      avgLatencyMs: 0,
    }
  );
});

const cacheHitRate = computed(() => {
  const denom = totals.value.promptTokens + totals.value.cachedTokens;
  if (denom <= 0) return 0;
  return Math.round((totals.value.cachedTokens / denom) * 100);
});

const topologyProviders = computed<TopologyProviderNodeInput[]>(() => {
  const ready = buildReadyProviderInfo({
    connections: connections.value,
    catalogProviders: catalogProviders.value,
    providerNodes: providerNodes.value,
  });

  const metaById = new Map(XROUTER_PROVIDERS.map((p) => [p.id.toLowerCase(), p]));
  const nodeByKey = new Map<string, ProviderNodeDTO>();
  for (const node of providerNodes.value) {
    if (node.id) nodeByKey.set(node.id.toLowerCase(), node);
    if (node.prefix) nodeByKey.set(node.prefix.toLowerCase(), node);
  }
  const result: TopologyProviderNodeInput[] = [];
  const seen = new Set<string>();

  const pushProvider = (rawId: string, fallbackName?: string, fallbackColor?: string) => {
    const raw = rawId.trim().toLowerCase();
    if (!raw) return;
    const node = nodeByKey.get(raw);
    const meta = metaById.get(raw);
    // Canonicalize custom nodes to node.id so prefix & id never duplicate
    const canonicalId = (node?.id || meta?.id || raw).toLowerCase();
    if (seen.has(canonicalId)) return;
    seen.add(canonicalId);

    const displayName = meta?.name || node?.name || fallbackName || canonicalId;
    const iconText =
      meta?.textIcon ||
      (node?.prefix ? node.prefix.slice(0, 3).toUpperCase() : displayName.slice(0, 2).toUpperCase());
    const aliases = new Set<string>();
    if (node?.prefix) aliases.add(node.prefix.toLowerCase());
    if (meta?.alias) aliases.add(meta.alias.toLowerCase());
    for (const a of meta?.aliases ?? []) {
      aliases.add(a.toLowerCase());
    }

    result.push({
      id: canonicalId,
      name: displayName,
      textIcon: iconText,
      color: meta?.color || (node ? "#10A37F" : fallbackColor || "#A1A1AA"),
      aliases: Array.from(aliases),
      connected: ready.readyKeys.has(canonicalId) || Boolean(node),
    });
  };

  // First: providers currently running live requests
  for (const act of stats.value?.activeRequests ?? []) {
    pushProvider(act.provider);
  }
  // Second: providers with traffic in selected period
  for (const row of stats.value?.byProvider ?? []) {
    pushProvider(row.key, row.label);
  }
  // Third: active configured connections (deduplicated by canonical node/provider ID)
  for (const conn of connections.value) {
    if (!conn.isActive) continue;
    pushProvider(conn.provider, conn.name);
  }
  // Fourth: only pad with ready free/no-auth providers if fewer than 6 configured nodes exist
  if (result.length < 6) {
    for (const freeId of ready.freeNoAuthIds) {
      if (result.length >= 10) break;
      const meta = metaById.get(freeId);
      if (meta && meta.modelsCount > 0) {
        pushProvider(meta.id, meta.name, meta.color);
      }
    }
  }

  return result;
});

const recentRequests = computed<UsageRecentRequestDTO[]>(
  () => stats.value?.recentRequests ?? [],
);

const savings = computed(() => {
  const s = stats.value?.tokenSavings ?? {};
  const hits = s.hits ?? s.cacheHits ?? 0;
  const misses = s.misses ?? s.cacheMisses ?? 0;
  const totalLookups = hits + misses;
  const hitRate = totalLookups > 0 ? Math.round((hits / totalLookups) * 100) : 0;
  const promptSaved = s.savedPromptTokens ?? 0;
  const rtkSaved = s.rtkSavedTokens ?? 0;
  const pruneSaved = s.pruningSavedTokens ?? 0;
  return {
    enabled: Boolean(s.enabled),
    entries: s.entries ?? 0,
    maxEntries: s.maxEntries ?? 500,
    ttlSec: s.ttlSec ?? 300,
    hits,
    exactHits: s.exactHits ?? 0,
    semanticHits: s.semanticHits ?? 0,
    misses,
    hitRate,
    promptSaved,
    rtkSaved,
    pruneSaved,
    totalSaved: promptSaved + rtkSaved + pruneSaved,
  };
});

function formatInt(n: number): string {
  return (n || 0).toLocaleString();
}

function formatCost(c: number): string {
  if (!c || c <= 0) return "$0.00";
  if (c < 0.01) return `$${c.toFixed(4)}`;
  return `$${c.toFixed(2)}`;
}

function formatRelativeTime(iso: string): string {
  if (!iso) return "-";
  const ts = Date.parse(iso);
  if (Number.isNaN(ts)) return iso;
  const diffSec = Math.max(0, Math.floor((Date.now() - ts) / 1000));
  if (diffSec < 60) return `${diffSec}s ago`;
  const diffMin = Math.floor(diffSec / 60);
  if (diffMin < 60) return `${diffMin}m ago`;
  const diffHr = Math.floor(diffMin / 60);
  if (diffHr < 24) return `${diffHr}h ago`;
  const diffDay = Math.floor(diffHr / 24);
  return `${diffDay}d ago`;
}

function qualifiedModel(provider: string, model: string): string {
  if (!provider) return model || "-";
  if (!model) return provider;
  if (model.startsWith(`${provider}/`)) return model;
  return `${provider}/${model}`;
}

function leaderboardMaxTokens(rows: UsageBreakdownRowDTO[]): number {
  let max = 0;
  for (const r of rows) {
    if (r.totalTokens > max) max = r.totalTokens;
  }
  return max > 0 ? max : 1;
}

function formatJSON(val: unknown): string {
  if (val === null || val === undefined) return "";
  if (typeof val === "string") return val;
  try {
    return JSON.stringify(val, null, 2);
  } catch {
    return String(val);
  }
}
</script>

<template>
  <div class="mx-auto w-full max-w-6xl space-y-5">
    <!-- Top Control Bar: Tabs (Left) + Time Range Selector (Right) -->
    <div class="flex flex-col gap-3 lg:flex-row lg:items-center lg:justify-between">
      <div class="inline-flex max-w-full items-center gap-1 overflow-x-auto rounded-[8px] border border-[#27272A] bg-[#111114] p-1 text-[12px]">
        <button
          v-for="tab in TABS"
          :key="tab.id"
          type="button"
          :class="[
            'inline-flex h-8 shrink-0 items-center gap-1.5 rounded-[5px] px-3 font-medium whitespace-nowrap transition-colors cursor-pointer',
            activeTab === tab.id
              ? 'bg-[#F4F4F5] text-[#09090B] font-semibold'
              : 'text-[#A1A1AA] hover:bg-[#18181B] hover:text-[#FAFAFA]',
          ]"
          @click="activeTab = tab.id"
        >
          <component :is="tab.icon" class="h-3.5 w-3.5 shrink-0" />
          <span>{{ tab.label }}</span>
          <span
            v-if="tab.id === 'errors' && totals.errors > 0"
            :class="[
              'rounded-[4px] px-1.5 py-0.2 font-mono text-[10px] tabular-nums',
              activeTab === 'errors'
                ? 'bg-[#09090B]/15 text-[#09090B]'
                : 'cs-ambient-err',
            ]"
          >
            {{ totals.errors }}
          </span>
        </button>
      </div>

      <div class="inline-flex items-center gap-1 self-start lg:self-auto rounded-[8px] border border-[#27272A] bg-[#111114] p-1 text-[12px]">
        <button
          v-for="p in PERIODS"
          :key="p.id"
          type="button"
          :class="[
            'h-8 rounded-[5px] px-2.5 font-mono text-[11px] font-medium transition-colors cursor-pointer',
            period === p.id
              ? 'bg-[#F4F4F5] text-[#09090B] font-semibold'
              : 'text-[#A1A1AA] hover:bg-[#18181B] hover:text-[#FAFAFA]',
          ]"
          @click="period = p.id"
        >
          {{ p.label }}
        </button>
      </div>
    </div>

    <!-- Error Notice -->
    <div
      v-if="loadError"
      class="flex items-center justify-between gap-3 rounded-[8px] border border-[#7F1D1D] bg-[#450A0A]/40 px-4 py-3 text-[13px] text-[#FCA5A5]"
    >
      <span>{{ loadError }}</span>
      <button type="button" class="cs-btn cs-btn-ghost h-8 px-3 text-[12px]" @click="fetchStats(false)">
        Coba lagi
      </button>
    </div>

    <!-- 5 KPI Stat Cards (matching reference screenshot) -->
    <section class="grid grid-cols-2 gap-3 md:grid-cols-3 lg:grid-cols-5">
      <!-- Total Requests -->
      <div class="rounded-[8px] border border-[#27272A] bg-[#111114] p-4 flex flex-col justify-between min-h-[104px]">
        <div class="flex items-center justify-between gap-1.5 min-w-0">
          <span class="inline-flex items-center gap-1.5 min-w-0 font-mono text-[10px] font-medium uppercase tracking-[0.06em] text-[#71717A]">
            <ArrowUpRight class="h-3.5 w-3.5 shrink-0" />
            <span class="truncate">Total Requests</span>
          </span>
          <span
            v-if="(stats?.activeRequests?.length ?? 0) > 0"
            class="cs-ambient-ok shrink-0 whitespace-nowrap rounded-[4px] px-1.5 py-0.5 font-mono text-[9px] tabular-nums"
          >
            {{ stats?.activeRequests?.length }} live
          </span>
        </div>
        <div class="mt-2 font-mono text-[24px] font-semibold leading-none tracking-tight text-[#FAFAFA] tabular-nums">
          {{ loading ? "—" : formatInt(totals.requests) }}
        </div>
        <div class="mt-2 font-mono text-[10px] text-[#71717A] tabular-nums">
          {{ totals.avgLatencyMs > 0 ? `avg ${totals.avgLatencyMs}ms` : "avg latency —" }}
        </div>
      </div>

      <!-- Input Tokens -->
      <div class="rounded-[8px] border border-[#27272A] bg-[#111114] p-4 flex flex-col justify-between min-h-[104px]">
        <span class="inline-flex items-center gap-1.5 font-mono text-[10px] font-medium uppercase tracking-[0.06em] text-[#71717A]">
          <ArrowDown class="h-3.5 w-3.5" />
          <span>Input Tokens</span>
        </span>
        <div class="mt-2 font-mono text-[24px] font-semibold leading-none tracking-tight text-[#FB923C] tabular-nums">
          {{ loading ? "—" : formatInt(totals.promptTokens) }}
        </div>
        <div class="mt-2 font-mono text-[10px] text-[#71717A]">
          prompt tokens
        </div>
      </div>

      <!-- Cached Tokens -->
      <div class="rounded-[8px] border border-[#27272A] bg-[#111114] p-4 flex flex-col justify-between min-h-[104px]">
        <span class="inline-flex items-center gap-1.5 font-mono text-[10px] font-medium uppercase tracking-[0.06em] text-[#71717A]">
          <RefreshCw class="h-3.5 w-3.5" />
          <span>Cached Tokens</span>
        </span>
        <div class="mt-2 font-mono text-[24px] font-semibold leading-none tracking-tight text-[#60A5FA] tabular-nums">
          {{ loading ? "—" : formatInt(totals.cachedTokens) }}
        </div>
        <div class="mt-2 font-mono text-[10px] text-[#71717A] tabular-nums">
          {{ cacheHitRate }}% hit rate
        </div>
      </div>

      <!-- Output Tokens -->
      <div class="rounded-[8px] border border-[#27272A] bg-[#111114] p-4 flex flex-col justify-between min-h-[104px]">
        <span class="inline-flex items-center gap-1.5 font-mono text-[10px] font-medium uppercase tracking-[0.06em] text-[#71717A]">
          <ArrowUp class="h-3.5 w-3.5" />
          <span>Output Tokens</span>
        </span>
        <div class="mt-2 font-mono text-[24px] font-semibold leading-none tracking-tight text-[#4ADE80] tabular-nums">
          {{ loading ? "—" : formatInt(totals.completionTokens) }}
        </div>
        <div class="mt-2 font-mono text-[10px] text-[#71717A]">
          completion tokens
        </div>
      </div>

      <!-- Est. Cost -->
      <div class="col-span-2 md:col-span-1 rounded-[8px] border border-[#27272A] bg-[#111114] p-4 flex flex-col justify-between min-h-[104px]">
        <span class="inline-flex items-center gap-1.5 font-mono text-[10px] font-medium uppercase tracking-[0.06em] text-[#71717A]">
          <Wallet class="h-3.5 w-3.5" />
          <span>Est. Cost</span>
        </span>
        <div class="mt-2 font-mono text-[24px] font-semibold leading-none tracking-tight text-[#FBBF24] tabular-nums">
          {{ loading ? "—" : `~${formatCost(totals.cost)}` }}
        </div>
        <div class="mt-2 font-mono text-[10px] text-[#71717A]">
          est. billing
        </div>
      </div>
    </section>

    <!-- TAB 1: OVERVIEW (Topology Graph + Recent Requests + Trend Chart) -->
    <template v-if="activeTab === 'overview'">
      <section class="grid grid-cols-1 gap-4 xl:grid-cols-12">
        <!-- Left: Provider Routing Topology -->
        <div class="xl:col-span-8">
          <ProviderTopologyGraph
            :providers="topologyProviders"
            :by-provider="stats?.byProvider ?? []"
            :active-requests="stats?.activeRequests ?? []"
            :recent-requests="recentRequests"
            :highlighted-provider="hoveredRecent?.provider ?? null"
            :highlighted-model="hoveredRecent?.model ?? null"
          />
        </div>

        <!-- Right: Recent Requests Feed -->
        <aside class="xl:col-span-4 flex h-[360px] sm:h-[430px] flex-col overflow-hidden rounded-[8px] border border-[#27272A] bg-[#111114]">
          <div class="flex items-center justify-between border-b border-[#1E1E22] px-4 py-3">
            <h2 class="font-mono text-[11px] font-semibold uppercase tracking-[0.06em] text-[#A1A1AA]">
              Recent Requests
            </h2>
            <span class="font-mono text-[10px] text-[#71717A] tabular-nums">
              {{ recentRequests.length }} rows
            </span>
          </div>

          <div class="grid grid-cols-[1fr_auto_54px] gap-2 border-b border-[#1E1E22] bg-[#0C0C0F] px-3.5 py-2 font-mono text-[10px] text-[#71717A]">
            <span>Model</span>
            <span class="text-right">In / Out</span>
            <span class="text-right">When</span>
          </div>

          <div v-if="recentRequests.length === 0" class="flex flex-1 flex-col items-center justify-center px-5 text-center">
            <Clock class="h-5 w-5 text-[#52525B] mb-2" />
            <div class="font-mono text-[12px] text-[#71717A]">Belum ada request</div>
            <p class="mt-1 text-[11px] text-[#52525B]">
              Log request terbaru akan muncul real-time di sini.
            </p>
          </div>

          <div v-else class="flex-1 divide-y divide-[#18181B] overflow-y-auto">
            <div
              v-for="req in recentRequests"
              :key="req.id"
              class="grid grid-cols-[1fr_auto_54px] items-center gap-2 px-3.5 py-2 font-mono text-[11px] hover:bg-[#16161B] transition-colors cursor-pointer"
              @mouseenter="hoveredRecent = req"
              @mouseleave="hoveredRecent = hoveredRecent?.id === req.id ? null : hoveredRecent"
            >
              <div class="flex items-center gap-1.5 min-w-0">
                <span
                  :class="[
                    'shrink-0 rounded-[3px] px-1 py-0.2 text-[9px] font-semibold',
                    req.status >= 400 ? 'cs-ambient-err' : 'cs-ambient-ok',
                  ]"
                >
                  {{ req.status >= 400 ? "ERR" : "OK" }}
                </span>
                <span class="truncate text-[#E4E4E7]" :title="qualifiedModel(req.provider, req.model)">
                  {{ qualifiedModel(req.provider, req.model) }}
                </span>
              </div>

              <div class="flex items-center justify-end gap-1.5 whitespace-nowrap text-[10px] tabular-nums">
                <span class="text-[#FB923C]">{{ formatInt(req.promptTokens) }}↑</span>
                <span class="text-[#4ADE80]">{{ formatInt(req.completionTokens) }}↓</span>
              </div>

              <span class="text-right text-[10px] text-[#71717A] tabular-nums whitespace-nowrap">
                {{ formatRelativeTime(req.timestamp) }}
              </span>
            </div>
          </div>
        </aside>
      </section>

      <!-- Bottom Chart Panel (Tokens | Requests | Cost) -->
      <UsageTrendChart :points="stats?.byDay ?? []" />

      <!-- Activity Heatmap Calendar (52-week history) -->
      <UsageActivityHeatmap
        :points="heatmapDays.length > 0 ? heatmapDays : (stats?.byDay ?? [])"
        :weeks="52"
      />
    </template>

    <!-- TAB 2: DETAILS (Request Log Explorer) -->
    <template v-else-if="activeTab === 'details'">
      <section class="rounded-[8px] border border-[#27272A] bg-[#111114] p-4 space-y-3.5">
        <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-2.5">
          <div class="relative flex-1 sm:max-w-md">
            <Search class="pointer-events-none absolute left-3 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-[#71717A]" />
            <input
              v-model="detailSearch"
              type="text"
              placeholder="Filter request by model, provider, or error..."
              class="cs-input h-9 w-full pl-9 pr-8 font-mono text-[12px] placeholder:text-[#52525B]"
            />
            <button
              v-if="detailSearch"
              type="button"
              class="absolute right-2 top-1/2 -translate-y-1/2 rounded p-1 text-[#71717A] hover:text-[#FAFAFA] cursor-pointer"
              @click="detailSearch = ''"
            >
              <X class="h-3.5 w-3.5" />
            </button>
          </div>

          <div class="flex items-center gap-2">
            <AppSelect
              v-model="detailStatus"
              :options="DETAIL_STATUS_OPTIONS"
              aria-label="Filter status request"
            />
            <button
              type="button"
              class="cs-btn cs-btn-secondary h-9 px-3 text-[12px]"
              :disabled="detailsLoading"
              @click="fetchDetails"
            >
              <RefreshCw :class="['h-3.5 w-3.5', detailsLoading ? 'animate-spin' : '']" />
              <span>Refresh</span>
            </button>
          </div>
        </div>

        <div v-if="detailsLoading && detailItems.length === 0" class="py-10 text-center font-mono text-[12px] text-[#71717A]">
          Memuat detail request...
        </div>

        <div
          v-else-if="detailItems.length === 0"
          class="rounded-[6px] border border-dashed border-[#27272A] bg-[#09090B] py-10 text-center font-mono text-[12px] text-[#71717A]"
        >
          Tidak ada log request yang tercatat.
        </div>

        <div v-else class="overflow-x-auto rounded-[6px] border border-[#27272A] bg-[#09090B]">
          <table class="w-full text-left font-mono text-[11px]">
            <thead class="border-b border-[#1E1E22] bg-[#0C0C0F] text-[10px] uppercase tracking-[0.05em] text-[#71717A]">
              <tr>
                <th class="px-3.5 py-2.5">Status</th>
                <th class="px-3.5 py-2.5">Model</th>
                <th class="px-3.5 py-2.5 text-right">In / Out</th>
                <th class="px-3.5 py-2.5 text-right">Latency</th>
                <th class="px-3.5 py-2.5 text-right">Cost</th>
                <th class="px-3.5 py-2.5 text-right">When</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-[#18181B]">
              <tr
                v-for="item in detailItems"
                :key="item.id"
                class="hover:bg-[#141418] cursor-pointer transition-colors"
                @click="openInspector(item.id)"
              >
                <td class="px-3.5 py-2.5">
                  <span
                    :class="[
                      'inline-flex rounded-[4px] px-1.5 py-0.5 text-[10px] tabular-nums',
                      item.status >= 400 ? 'cs-ambient-err' : 'cs-ambient-ok',
                    ]"
                  >
                    {{ item.status }}
                  </span>
                </td>
                <td class="px-3.5 py-2.5 text-[#FAFAFA] max-w-[280px] truncate">
                  {{ qualifiedModel(item.provider, item.model) }}
                </td>
                <td class="px-3.5 py-2.5 text-right tabular-nums whitespace-nowrap">
                  <span class="text-[#FB923C]">{{ formatInt(item.promptTokens) }}↑</span>
                  <span class="ml-1.5 text-[#4ADE80]">{{ formatInt(item.completionTokens) }}↓</span>
                </td>
                <td class="px-3.5 py-2.5 text-right text-[#A1A1AA] tabular-nums whitespace-nowrap">
                  {{ item.latencyMs }}ms
                </td>
                <td class="px-3.5 py-2.5 text-right text-[#FBBF24] tabular-nums whitespace-nowrap">
                  {{ formatCost(item.cost) }}
                </td>
                <td class="px-3.5 py-2.5 text-right text-[#71717A] tabular-nums whitespace-nowrap">
                  {{ formatRelativeTime(item.timestamp) }}
                </td>
              </tr>
            </tbody>
          </table>
        </div>

        <div class="font-mono text-[11px] text-[#71717A] tabular-nums">
          showing {{ detailItems.length }} of {{ detailTotal }} captured requests · klik baris untuk melihat payload &amp; trace
        </div>
      </section>
    </template>

    <!-- TAB 3: ERRORS -->
    <template v-else-if="activeTab === 'errors'">
      <section class="rounded-[8px] border border-[#27272A] bg-[#111114] p-4 space-y-3.5">
        <div class="flex items-center justify-between">
          <div class="font-mono text-[12px] font-semibold uppercase tracking-[0.06em] text-[#FAFAFA]">
            upstream &amp; routing errors ({{ errorItems.length }})
          </div>
          <button
            type="button"
            class="cs-btn cs-btn-secondary h-8 px-3 text-[12px]"
            :disabled="errorsLoading"
            @click="fetchErrors"
          >
            <RefreshCw :class="['h-3.5 w-3.5', errorsLoading ? 'animate-spin' : '']" />
            <span>Refresh</span>
          </button>
        </div>

        <div
          v-if="errorItems.length === 0"
          class="rounded-[6px] border border-dashed border-[#27272A] bg-[#09090B] py-12 text-center space-y-1.5"
        >
          <span class="cs-ambient-ok inline-flex rounded-[4px] px-2.5 py-1 font-mono text-[11px]">
            0 errors recorded
          </span>
          <p class="text-[12px] text-[#71717A]">
            Tidak ada request gagal yang tercatat saat ini.
          </p>
        </div>

        <div v-else class="divide-y divide-[#1E1E22] rounded-[6px] border border-[#27272A] bg-[#09090B]">
          <button
            v-for="errRow in errorItems"
            :key="errRow.id"
            type="button"
            class="flex w-full flex-col sm:flex-row sm:items-center justify-between gap-2 px-4 py-3 text-left hover:bg-[#141418] cursor-pointer transition-colors"
            @click="openInspector(errRow.id)"
          >
            <div class="min-w-0 space-y-1">
              <div class="flex flex-wrap items-center gap-2 font-mono text-[12px]">
                <span class="cs-ambient-err rounded-[4px] px-1.5 py-0.5 text-[10px] tabular-nums">
                  HTTP {{ errRow.status }}
                </span>
                <span class="font-semibold text-[#FAFAFA] truncate">
                  {{ qualifiedModel(errRow.provider, errRow.model) }}
                </span>
              </div>
              <p class="truncate font-mono text-[11px] text-[#FCA5A5]">
                {{ errRow.error || "Upstream request failed" }}
              </p>
            </div>
            <div class="flex items-center gap-3 font-mono text-[11px] text-[#71717A] shrink-0 tabular-nums">
              <span>{{ errRow.latencyMs }}ms</span>
              <span>{{ formatRelativeTime(errRow.timestamp) }}</span>
            </div>
          </button>
        </div>
      </section>
    </template>

    <!-- TAB 4: LEADERBOARD -->
    <template v-else-if="activeTab === 'leaderboard'">
      <section class="grid grid-cols-1 gap-4 lg:grid-cols-3">
        <!-- By Model -->
        <div
          v-for="board in ([
            { title: 'Top Models', rows: stats?.byModel ?? [] },
            { title: 'Top Providers', rows: stats?.byProvider ?? [] },
            { title: 'Top API Keys', rows: stats?.byApiKey ?? [] },
          ] as const)"
          :key="board.title"
          class="rounded-[8px] border border-[#27272A] bg-[#111114] p-4 space-y-3"
        >
          <div class="flex items-center justify-between border-b border-[#1E1E22] pb-2.5">
            <h3 class="font-mono text-[11px] font-semibold uppercase tracking-[0.06em] text-[#FAFAFA]">
              {{ board.title }}
            </h3>
            <span class="font-mono text-[10px] text-[#71717A] tabular-nums">
              {{ board.rows.length }}
            </span>
          </div>

          <div v-if="board.rows.length === 0" class="py-8 text-center font-mono text-[11px] text-[#71717A]">
            Belum ada data
          </div>

          <div v-else class="space-y-3">
            <div
              v-for="(row, idx) in board.rows.slice(0, 10)"
              :key="row.key || idx"
              class="space-y-1.5"
            >
              <div class="flex items-center justify-between gap-2 font-mono text-[11px]">
                <span class="truncate text-[#E4E4E7]">
                  <span class="text-[#71717A] mr-1.5">{{ idx + 1 }}.</span>
                  {{ row.label || row.key }}
                </span>
                <span class="shrink-0 text-[#A1A1AA] tabular-nums">
                  {{ formatInt(row.requests) }} req
                </span>
              </div>
              <div class="h-1.5 w-full overflow-hidden rounded-full bg-[#18181B]">
                <div
                  class="h-full rounded-full bg-[#F4F4F5]/80"
                  :style="{ width: `${Math.max(4, Math.round((row.totalTokens / leaderboardMaxTokens(board.rows)) * 100))}%` }"
                />
              </div>
              <div class="flex items-center justify-between font-mono text-[10px] text-[#71717A] tabular-nums">
                <span>{{ formatInt(row.totalTokens) }} tok</span>
                <span class="text-[#FBBF24]">{{ formatCost(row.cost) }}</span>
              </div>
            </div>
          </div>
        </div>
      </section>
    </template>

    <!-- TAB 5: SAVINGS (Token Savers & Semantic Cache) -->
    <template v-else>
      <section class="grid grid-cols-1 gap-4 md:grid-cols-2 lg:grid-cols-4">
        <div class="rounded-[8px] border border-[#27272A] bg-[#111114] p-4 space-y-2">
          <div class="flex items-center justify-between">
            <span class="font-mono text-[10px] uppercase tracking-[0.06em] text-[#71717A]">Semantic Cache</span>
            <span
              :class="[
                'rounded-[4px] px-1.5 py-0.5 font-mono text-[10px]',
                savings.enabled ? 'cs-ambient-ok' : 'cs-ambient-idle',
              ]"
            >
              {{ savings.enabled ? "enabled" : "off" }}
            </span>
          </div>
          <div class="font-mono text-[22px] font-semibold text-[#FAFAFA] tabular-nums">
            {{ savings.hitRate }}%
          </div>
          <div class="font-mono text-[11px] text-[#71717A] tabular-nums">
            {{ formatInt(savings.hits) }} hits / {{ formatInt(savings.misses) }} misses
          </div>
        </div>

        <div class="rounded-[8px] border border-[#27272A] bg-[#111114] p-4 space-y-2">
          <span class="font-mono text-[10px] uppercase tracking-[0.06em] text-[#71717A]">Total Saved Tokens</span>
          <div class="font-mono text-[22px] font-semibold text-[#4ADE80] tabular-nums">
            {{ formatInt(savings.totalSaved) }}
          </div>
          <div class="font-mono text-[11px] text-[#71717A]">
            cache + RTK + pruning
          </div>
        </div>

        <div class="rounded-[8px] border border-[#27272A] bg-[#111114] p-4 space-y-2">
          <span class="font-mono text-[10px] uppercase tracking-[0.06em] text-[#71717A]">RTK Compression</span>
          <div class="font-mono text-[22px] font-semibold text-[#60A5FA] tabular-nums">
            {{ formatInt(savings.rtkSaved) }}
          </div>
          <div class="font-mono text-[11px] text-[#71717A]">
            tool output tokens saved
          </div>
        </div>

        <div class="rounded-[8px] border border-[#27272A] bg-[#111114] p-4 space-y-2">
          <span class="font-mono text-[10px] uppercase tracking-[0.06em] text-[#71717A]">Context Pruning</span>
          <div class="font-mono text-[22px] font-semibold text-[#FB923C] tabular-nums">
            {{ formatInt(savings.pruneSaved) }}
          </div>
          <div class="font-mono text-[11px] text-[#71717A] tabular-nums">
            cache entries: {{ savings.entries }} / {{ savings.maxEntries }}
          </div>
        </div>
      </section>
    </template>

    <!-- Request Detail Inspector Modal -->
    <AppModal
      :open="inspectingId !== null"
      title="Request Detail Inspector"
      :subtitle="inspectedDetail ? qualifiedModel(inspectedDetail.provider, inspectedDetail.model) : inspectingId || ''"
      size="xl"
      @close="inspectingId = null"
    >
      <div v-if="inspectingLoading" class="py-10 text-center font-mono text-[12px] text-[#71717A]">
        Memuat detail payload request...
      </div>

      <div
        v-else-if="inspectingError"
        class="rounded-[6px] border border-[#7F1D1D] bg-[#450A0A]/40 p-4 text-[13px] text-[#FCA5A5]"
      >
        {{ inspectingError }}
      </div>

      <div v-else-if="inspectedDetail" class="space-y-4 font-mono text-[12px]">
        <div class="flex flex-wrap items-center gap-2">
          <span
            :class="[
              'rounded-[4px] px-2 py-0.5 text-[11px]',
              inspectedDetail.status >= 400 ? 'cs-ambient-err' : 'cs-ambient-ok',
            ]"
          >
            HTTP {{ inspectedDetail.status }}
          </span>
          <span class="rounded-[4px] border border-[#27272A] bg-[#09090B] px-2 py-0.5 text-[#D4D4D8] tabular-nums">
            latency: {{ inspectedDetail.latencyMs }}ms
          </span>
          <span v-if="inspectedDetail.ttftMs" class="rounded-[4px] border border-[#27272A] bg-[#09090B] px-2 py-0.5 text-[#A1A1AA] tabular-nums">
            ttft: {{ inspectedDetail.ttftMs }}ms
          </span>
          <span class="rounded-[4px] border border-[#27272A] bg-[#09090B] px-2 py-0.5 text-[#FB923C] tabular-nums">
            in: {{ formatInt(inspectedDetail.promptTokens) }}
          </span>
          <span class="rounded-[4px] border border-[#27272A] bg-[#09090B] px-2 py-0.5 text-[#4ADE80] tabular-nums">
            out: {{ formatInt(inspectedDetail.completionTokens) }}
          </span>
        </div>

        <div v-if="inspectedDetail.routeTrace?.length" class="space-y-1.5">
          <div class="text-[10px] uppercase tracking-[0.06em] text-[#71717A]">Route Trace</div>
          <div class="flex flex-wrap gap-1.5">
            <span
              v-for="(step, idx) in inspectedDetail.routeTrace"
              :key="idx"
              class="rounded-[4px] border border-[#27272A] bg-[#09090B] px-2 py-0.5 text-[11px] text-[#D4D4D8]"
            >
              {{ step }}
            </span>
          </div>
        </div>

        <div v-if="inspectedDetail.error" class="rounded-[6px] border border-[#7F1D1D] bg-[#450A0A]/40 p-3 text-[#FCA5A5]">
          {{ inspectedDetail.error }}
        </div>

        <div v-if="inspectedDetail.requestBody" class="space-y-1.5">
          <div class="text-[10px] uppercase tracking-[0.06em] text-[#71717A]">Request Payload</div>
          <pre class="max-h-52 overflow-auto rounded-[6px] border border-[#27272A] bg-[#09090B] p-3 text-[11px] text-[#D4D4D8]">{{ formatJSON(inspectedDetail.requestBody) }}</pre>
        </div>

        <div v-if="inspectedDetail.responseBody || inspectedDetail.responseText" class="space-y-1.5">
          <div class="text-[10px] uppercase tracking-[0.06em] text-[#71717A]">Response</div>
          <pre class="max-h-52 overflow-auto rounded-[6px] border border-[#27272A] bg-[#09090B] p-3 text-[11px] text-[#D4D4D8]">{{ formatJSON(inspectedDetail.responseBody || inspectedDetail.responseText) }}</pre>
        </div>
      </div>

      <template #footer>
        <div class="flex justify-end">
          <button type="button" class="cs-btn cs-btn-ghost h-9 px-4 text-[12px]" @click="inspectingId = null">
            Tutup
          </button>
        </div>
      </template>
    </AppModal>
  </div>
</template>
