<script setup lang="ts">
import { computed, onMounted, ref, watch } from "vue";
import { useRoute, useRouter } from "vue-router";
import {
  Check,
  Cookie,
  Copy,
  Globe,
  KeyRound,
  Loader2,
  Play,
  Search,
  Server,
  ShieldCheck,
  Terminal,
  Trash2,
  X,
} from "@lucide/vue";
import { apiFetch, type ProviderConnectionDTO } from "@/lib/api";
import { useLiveTopics } from "@/lib/liveSync";
import {
  MEDIA_ENGINE_BY_ID,
  buildMediaCurlSnippet,
  getMediaEngineProviders,
  type MediaEngineId,
  type MediaProviderCatalogEntry,
} from "@/data/mediaEngines";
import AppModal from "@/components/AppModal.vue";
import AppSelect, { type SelectOption } from "@/components/AppSelect.vue";
import ProviderCard, {
  type ProviderCardItem,
  type ProviderCardStats,
} from "@/components/provider/ProviderCard.vue";

type CategoryTab = "all" | "oauth" | "apikey" | "free";
type StatusFilter = "all" | "active" | "error" | "disabled" | "unconfigured";
type WebSubFilter = "all" | "fetch" | "search";

const STATUS_OPTIONS: SelectOption<StatusFilter>[] = [
  { value: "all", label: "All Status" },
  { value: "active", label: "Active / Ready" },
  { value: "error", label: "Has Errors" },
  { value: "disabled", label: "Disabled" },
  { value: "unconfigured", label: "Unconfigured" },
];

const route = useRoute();
const router = useRouter();

const engineId = computed<MediaEngineId>(() => {
  const fromMeta = route.meta?.engineId as MediaEngineId | undefined;
  if (fromMeta && MEDIA_ENGINE_BY_ID[fromMeta]) return fromMeta;
  const seg = route.path.split("/").filter(Boolean)[1] as MediaEngineId | undefined;
  if (seg && MEDIA_ENGINE_BY_ID[seg]) return seg;
  return "embedding";
});

const engine = computed(() => MEDIA_ENGINE_BY_ID[engineId.value]);

const connections = ref<ProviderConnectionDTO[]>([]);
const loading = ref(true);
const hasLoaded = ref(false);
const loadError = ref<string | null>(null);

const searchQuery = ref("");
const statusFilter = ref<StatusFilter>("all");
const categoryTab = ref<CategoryTab>("all");
const webSubFilter = ref<WebSubFilter>("all");
const pruning = ref(false);
const copiedKey = ref<string | null>(null);

// Snippet & Quick Test Modal
const snippetModalOpen = ref(false);
const snippetProviderId = ref("");
const snippetModelId = ref("");
const testInput = ref("Nexroute unified AI gateway");
const testingLive = ref(false);
const testResult = ref<string | null>(null);
const testError = ref<string | null>(null);

let inFlightSilentRefresh: Promise<void> | null = null;

async function refreshData(silent: boolean) {
  if (silent && inFlightSilentRefresh) {
    return inFlightSilentRefresh;
  }
  const run = (async () => {
    if (!silent && !hasLoaded.value) {
      loading.value = true;
      loadError.value = null;
    }
    try {
      const provRes = await apiFetch<{ connections?: ProviderConnectionDTO[] }>("/api/providers");
      connections.value = provRes.connections ?? [];
      hasLoaded.value = true;
      loadError.value = null;
    } catch (err) {
      if (!silent || !hasLoaded.value) {
        loadError.value = err instanceof Error ? err.message : "Gagal memuat daftar provider";
      }
    } finally {
      if (!silent) {
        loading.value = false;
      }
    }
  })();

  if (silent) {
    inFlightSilentRefresh = run.finally(() => {
      inFlightSilentRefresh = null;
    });
    return inFlightSilentRefresh;
  }
  return run;
}

async function fetchData() {
  await refreshData(hasLoaded.value);
}

onMounted(() => refreshData(false));
useLiveTopics(["providers", "models", "reconnect"], () => {
  void refreshData(true);
});

watch(engineId, () => {
  searchQuery.value = "";
  statusFilter.value = "all";
  categoryTab.value = "all";
  webSubFilter.value = "all";
});

const engineProviders = computed<MediaProviderCatalogEntry[]>(() =>
  getMediaEngineProviders(engineId.value),
);

const engineProviderIds = computed(() => new Set(engineProviders.value.map((p) => p.id)));

function getStatsForProvider(providerId: string): ProviderCardStats {
  const list = connections.value.filter((c) => c.provider === providerId);
  const total = list.length;
  const allDisabled = total > 0 && list.every((c) => !c.isActive);
  const connected = list.filter(
    (c) => c.isActive && (c.testStatus === "active" || c.testStatus === "success" || c.testStatus === "unknown"),
  ).length;
  const error = list.filter(
    (c) => c.isActive && (c.testStatus === "error" || c.testStatus === "expired" || c.testStatus === "unavailable"),
  ).length;
  return { total, connected, error, allDisabled };
}

function getScopedModelsCount(p: MediaProviderCatalogEntry): number {
  if (engineId.value !== "web" || webSubFilter.value === "all") {
    return p.models.length;
  }
  return p.models.filter((m) => !m.subKind || m.subKind === webSubFilter.value).length;
}

function matchesSearch(p: MediaProviderCatalogEntry): boolean {
  const q = searchQuery.value.trim().toLowerCase();
  if (!q) return true;
  if (
    p.name.toLowerCase().includes(q) ||
    p.id.toLowerCase().includes(q) ||
    p.alias.toLowerCase().includes(q) ||
    p.wireFormat.toLowerCase().includes(q)
  ) {
    return true;
  }
  return p.models.some(
    (m) =>
      m.id.toLowerCase().includes(q) ||
      `${p.id}/${m.id}`.toLowerCase().includes(q) ||
      (m.tag?.toLowerCase().includes(q) ?? false) ||
      (m.note?.toLowerCase().includes(q) ?? false),
  );
}

function matchesStatus(stats: ProviderCardStats, noAuth?: boolean): boolean {
  if (statusFilter.value === "all") return true;
  if (statusFilter.value === "active") return !stats.allDisabled && (stats.connected > 0 || Boolean(noAuth));
  if (statusFilter.value === "error") return stats.error > 0;
  if (statusFilter.value === "disabled") return stats.allDisabled;
  if (statusFilter.value === "unconfigured") return stats.total === 0 && !noAuth;
  return true;
}

function matchesWebSubFilter(p: MediaProviderCatalogEntry): boolean {
  if (engineId.value !== "web" || webSubFilter.value === "all") return true;
  return p.models.some((m) => !m.subKind || m.subKind === webSubFilter.value);
}

function toCardItem(p: MediaProviderCatalogEntry): ProviderCardItem {
  const authLabel =
    p.category === "oauth"
      ? "OAuth 2.0"
      : p.category === "free" || p.noAuth
        ? "Free / Public"
        : p.category === "webCookie"
          ? "Session Cookie"
          : p.category === "freeTier"
            ? "Free Tier"
            : "API Key";
  return {
    id: p.id,
    name: p.name,
    color: p.color || "#A1A1AA",
    textIcon: p.textIcon || p.id.slice(0, 2).toUpperCase(),
    authLabel,
    wireFormat: p.wireFormat || engineId.value,
    noAuth: p.noAuth,
    modelsCount: getScopedModelsCount(p),
  };
}

function sortProviders(a: MediaProviderCatalogEntry, b: MediaProviderCatalogEntry): number {
  const ca = getStatsForProvider(a.id).total > 0 ? 0 : 1;
  const cb = getStatsForProvider(b.id).total > 0 ? 0 : 1;
  if (ca !== cb) return ca - cb;
  if (a.noAuth !== b.noAuth) return a.noAuth ? -1 : 1;
  return a.name.localeCompare(b.name);
}

const filteredBase = computed(() =>
  engineProviders.value.filter(
    (p) =>
      matchesWebSubFilter(p) &&
      matchesSearch(p) &&
      matchesStatus(getStatsForProvider(p.id), p.noAuth),
  ),
);

const oauthList = computed(() =>
  filteredBase.value.filter((p) => p.category === "oauth").sort(sortProviders),
);

const freeList = computed(() =>
  filteredBase.value
    .filter((p) => p.category === "free" || p.category === "freeTier")
    .sort(sortProviders),
);

const webCookieList = computed(() =>
  filteredBase.value.filter((p) => p.category === "webCookie").sort(sortProviders),
);

const apikeyList = computed(() =>
  filteredBase.value.filter((p) => p.category === "apikey").sort(sortProviders),
);

const counts = computed(() => {
  const oauth = oauthList.value.length;
  const free = freeList.value.length + webCookieList.value.length;
  const apikey = apikeyList.value.length;
  return {
    all: oauth + free + apikey,
    oauth,
    free,
    apikey,
  };
});

const hasDeadConnections = computed(() =>
  connections.value.some(
    (c) =>
      engineProviderIds.value.has(c.provider) &&
      (c.testStatus === "error" || c.testStatus === "expired"),
  ),
);

async function handleToggleProvider(providerId: string, nextActive: boolean) {
  const targetConns = connections.value.filter((c) => c.provider === providerId);
  if (targetConns.length === 0) return;

  connections.value = connections.value.map((c) =>
    c.provider === providerId ? { ...c, isActive: nextActive } : c,
  );
  const results = await Promise.allSettled(
    targetConns.map((c) =>
      apiFetch(`/api/providers/${encodeURIComponent(c.id)}`, {
        method: "PUT",
        body: JSON.stringify({ isActive: nextActive }),
      }),
    ),
  );
  if (results.some((r) => r.status === "rejected")) {
    await refreshData(true);
  }
}

async function pruneDead() {
  pruning.value = true;
  try {
    await apiFetch("/api/providers/prune-dead", { method: "POST" });
    await refreshData(true);
  } catch (err) {
    loadError.value = err instanceof Error ? err.message : "Gagal membersihkan koneksi mati";
  } finally {
    pruning.value = false;
  }
}

function openProviderDetail(id: string) {
  void router.push({
    path: `/provider/${encodeURIComponent(id)}`,
    query: { engine: engineId.value },
  });
}

async function copyText(text: string, key: string) {
  try {
    await navigator.clipboard.writeText(text);
    copiedKey.value = key;
    window.setTimeout(() => {
      if (copiedKey.value === key) copiedKey.value = null;
    }, 1600);
  } catch {
    // Ignore clipboard rejection in restricted contexts
  }
}

const snippetProviderOptions = computed<SelectOption<string>[]>(() =>
  engineProviders.value.map((p) => ({
    value: p.id,
    label: p.name,
    description: `${p.models.length} model`,
  })),
);

const activeSnippetProvider = computed(
  () => engineProviders.value.find((p) => p.id === snippetProviderId.value) ?? engineProviders.value[0] ?? null,
);

const snippetModelOptions = computed<SelectOption<string>[]>(() => {
  const models = activeSnippetProvider.value?.models ?? [];
  return models.map((m) => ({
    value: m.id,
    label: m.id,
    description: m.tag || m.note,
  }));
});

function openSnippetModal() {
  const first =
    engineProviders.value.find((p) => getStatsForProvider(p.id).connected > 0 || p.noAuth) ??
    engineProviders.value[0];
  snippetProviderId.value = first?.id ?? "";
  snippetModelId.value = first?.models[0]?.id ?? "";
  testResult.value = null;
  testError.value = null;
  testInput.value =
    engineId.value === "embedding"
      ? "Nexroute unified AI gateway"
      : "Respond with OK in one word.";
  snippetModalOpen.value = true;
}

watch(snippetProviderId, (nextId) => {
  const prov = engineProviders.value.find((p) => p.id === nextId);
  if (prov && !prov.models.some((m) => m.id === snippetModelId.value)) {
    snippetModelId.value = prov.models[0]?.id ?? "";
  }
  testResult.value = null;
  testError.value = null;
});

const activeCurlSnippet = computed(() => {
  if (!snippetProviderId.value || !snippetModelId.value) return "";
  return buildMediaCurlSnippet(engineId.value, snippetProviderId.value, snippetModelId.value);
});

const canRunLiveTest = computed(
  () => engineId.value === "embedding" || engineId.value === "system-one",
);

async function runLiveTest() {
  if (!snippetProviderId.value || !snippetModelId.value) return;
  const fullModel = `${snippetProviderId.value}/${snippetModelId.value}`;
  testingLive.value = true;
  testResult.value = null;
  testError.value = null;
  const started = performance.now();
  try {
    if (engineId.value === "embedding") {
      const res = await fetch("/v1/embeddings", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ model: fullModel, input: testInput.value }),
      });
      const json = await res.json();
      const ms = Math.round(performance.now() - started);
      if (!res.ok) {
        throw new Error(json?.error?.message || `HTTP ${res.status}`);
      }
      const dims = json?.data?.[0]?.embedding?.length ?? 0;
      testResult.value = `OK (${ms}ms) · vector dims: ${dims}`;
    } else if (engineId.value === "system-one") {
      const res = await fetch("/api/dashboard/chat/completions", {
        method: "POST",
        credentials: "include",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          model: fullModel,
          stream: false,
          messages: [{ role: "user", content: testInput.value }],
        }),
      });
      const json = await res.json();
      const ms = Math.round(performance.now() - started);
      if (!res.ok) {
        throw new Error(json?.error?.message || `HTTP ${res.status}`);
      }
      const content = json?.choices?.[0]?.message?.content || "OK";
      testResult.value = `OK (${ms}ms) · ${String(content).slice(0, 140)}`;
    }
  } catch (err) {
    testError.value = err instanceof Error ? err.message : "Test gagal";
  } finally {
    testingLive.value = false;
  }
}
</script>

<template>
  <div class="mx-auto w-full max-w-6xl space-y-5">
    <!-- Top Filter & Actions Toolbar (matches ProviderView) -->
    <section class="rounded-[8px] border border-[#27272A] bg-[#111114] p-4 space-y-3.5">
      <div class="flex flex-col gap-3 lg:flex-row lg:items-center lg:justify-between">
        <!-- Search Input -->
        <div class="relative flex-1 lg:max-w-md">
          <Search class="pointer-events-none absolute left-3 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-[#71717A]" />
          <input
            v-model="searchQuery"
            type="text"
            :placeholder="`Search ${engine.label.toLowerCase()} providers by name, model, or ID...`"
            class="cs-input h-9 w-full pl-9 pr-9 font-mono text-[12px] placeholder:text-[#52525B]"
          />
          <button
            v-if="searchQuery"
            type="button"
            class="absolute right-2 top-1/2 -translate-y-1/2 rounded-[4px] p-1 text-[#71717A] hover:text-[#FAFAFA] cursor-pointer"
            aria-label="Hapus pencarian"
            @click="searchQuery = ''"
          >
            <X class="h-3.5 w-3.5" />
          </button>
        </div>

        <!-- Status Filter + Prune + Wire Endpoints + Snippet -->
        <div class="flex flex-wrap items-center gap-2">
          <AppSelect
            v-model="statusFilter"
            :options="STATUS_OPTIONS"
            aria-label="Filter provider berdasarkan status"
          />

          <button
            v-if="hasDeadConnections"
            type="button"
            class="cs-btn cs-btn-ghost h-9 px-3 text-[12px]"
            :disabled="pruning"
            @click="pruneDead"
          >
            <Trash2 class="h-3.5 w-3.5 text-[#FCA5A5]" />
            <span>{{ pruning ? "Pruning..." : "Prune Dead" }}</span>
          </button>

          <button
            v-for="ep in engine.endpoints"
            :key="ep"
            type="button"
            class="cs-btn cs-btn-ghost h-9 px-3 font-mono text-[11px]"
            :title="`Salin endpoint ${ep}`"
            @click="copyText(ep, `ep:${ep}`)"
          >
            <Terminal class="h-3.5 w-3.5 text-[#71717A]" />
            <span>{{ ep }}</span>
            <Check v-if="copiedKey === `ep:${ep}`" class="h-3 w-3 text-[#4ADE80]" />
            <Copy v-else class="h-3 w-3 text-[#71717A]" />
          </button>

          <button
            v-if="engineProviders.length > 0"
            type="button"
            class="cs-btn cs-btn-secondary h-9 px-3 text-[12px]"
            @click="openSnippetModal"
          >
            <Terminal class="h-3.5 w-3.5 text-[#A1A1AA]" />
            <span>cURL / Test</span>
          </button>
        </div>
      </div>

      <!-- Category Segmented Tabs -->
      <div class="flex items-center gap-2 overflow-x-auto border-t border-[#1E1E22] pt-3.5 pb-1 text-[12px]">
        <button
          type="button"
          :class="[
            'inline-flex h-8 shrink-0 items-center gap-2 rounded-[6px] border px-3 font-medium whitespace-nowrap transition-colors cursor-pointer',
            categoryTab === 'all'
              ? 'border-[#F4F4F5] bg-[#F4F4F5] text-[#09090B] font-semibold'
              : 'border-[#27272A] bg-[#09090B] text-[#A1A1AA] hover:border-[#3F3F46] hover:text-[#FAFAFA]',
          ]"
          @click="categoryTab = 'all'"
        >
          <Server class="h-3.5 w-3.5" />
          <span>All Providers</span>
          <span class="font-mono text-[11px] opacity-75 tabular-nums">({{ counts.all }})</span>
        </button>

        <button
          type="button"
          :class="[
            'inline-flex h-8 shrink-0 items-center gap-2 rounded-[6px] border px-3 font-medium whitespace-nowrap transition-colors cursor-pointer',
            categoryTab === 'oauth'
              ? 'border-[#F4F4F5] bg-[#F4F4F5] text-[#09090B] font-semibold'
              : 'border-[#27272A] bg-[#09090B] text-[#A1A1AA] hover:border-[#3F3F46] hover:text-[#FAFAFA]',
          ]"
          @click="categoryTab = 'oauth'"
        >
          <ShieldCheck class="h-3.5 w-3.5" />
          <span>OAuth</span>
          <span class="font-mono text-[11px] opacity-75 tabular-nums">({{ counts.oauth }})</span>
        </button>

        <button
          type="button"
          :class="[
            'inline-flex h-8 shrink-0 items-center gap-2 rounded-[6px] border px-3 font-medium whitespace-nowrap transition-colors cursor-pointer',
            categoryTab === 'apikey'
              ? 'border-[#F4F4F5] bg-[#F4F4F5] text-[#09090B] font-semibold'
              : 'border-[#27272A] bg-[#09090B] text-[#A1A1AA] hover:border-[#3F3F46] hover:text-[#FAFAFA]',
          ]"
          @click="categoryTab = 'apikey'"
        >
          <KeyRound class="h-3.5 w-3.5" />
          <span>API Keys</span>
          <span class="font-mono text-[11px] opacity-75 tabular-nums">({{ counts.apikey }})</span>
        </button>

        <button
          type="button"
          :class="[
            'inline-flex h-8 shrink-0 items-center gap-2 rounded-[6px] border px-3 font-medium whitespace-nowrap transition-colors cursor-pointer',
            categoryTab === 'free'
              ? 'border-[#F4F4F5] bg-[#F4F4F5] text-[#09090B] font-semibold'
              : 'border-[#27272A] bg-[#09090B] text-[#A1A1AA] hover:border-[#3F3F46] hover:text-[#FAFAFA]',
          ]"
          @click="categoryTab = 'free'"
        >
          <Globe class="h-3.5 w-3.5" />
          <span>Free / No Auth</span>
          <span class="font-mono text-[11px] opacity-75 tabular-nums">({{ counts.free }})</span>
        </button>

        <!-- Web Fetch / Web Search Sub-Filter -->
        <template v-if="engineId === 'web'">
          <span class="mx-1 h-4 w-px shrink-0 bg-[#27272A]" />
          <button
            v-for="sub in ([
              { id: 'all', label: 'Fetch + Search' },
              { id: 'fetch', label: 'Web Fetch' },
              { id: 'search', label: 'Web Search' },
            ] as const)"
            :key="sub.id"
            type="button"
            :class="[
              'inline-flex h-8 shrink-0 items-center rounded-[6px] border px-3 font-mono text-[11px] font-medium whitespace-nowrap transition-colors cursor-pointer',
              webSubFilter === sub.id
                ? 'border-[#3F3F46] bg-[#18181B] text-[#FAFAFA]'
                : 'border-[#1E1E22] bg-[#09090B] text-[#71717A] hover:border-[#27272A] hover:text-[#D4D4D8]',
            ]"
            @click="webSubFilter = sub.id"
          >
            {{ sub.label }}
          </button>
        </template>
      </div>
    </section>

    <!-- Loading & Error States -->
    <div v-if="loading" class="rounded-[8px] border border-[#27272A] bg-[#111114] p-6 font-mono text-[12px] text-[#71717A]">
      Memuat katalog dan status koneksi provider...
    </div>

    <div
      v-else-if="loadError"
      class="flex items-center justify-between gap-3 rounded-[8px] border border-[#7F1D1D] bg-[#450A0A]/40 px-4 py-3 text-[13px] text-[#FCA5A5]"
    >
      <span>{{ loadError }}</span>
      <button type="button" class="cs-btn cs-btn-ghost h-8 px-3 text-[12px]" @click="fetchData">
        Coba lagi
      </button>
    </div>

    <template v-else>
      <div
        v-if="counts.all === 0"
        class="rounded-[8px] border border-dashed border-[#27272A] bg-[#111114] px-6 py-10 text-center space-y-2"
      >
        <p class="text-[14px] font-medium text-[#FAFAFA]">Tidak ada provider yang cocok dengan filter</p>
        <p class="text-[12px] text-[#71717A]">Coba bersihkan kata kunci pencarian atau pilih "All Status".</p>
      </div>

      <!-- 1. OAuth Providers -->
      <section v-if="oauthList.length > 0 && (categoryTab === 'all' || categoryTab === 'oauth')" class="space-y-3">
        <div class="flex items-center gap-2 border-b border-[#1E1E22] pb-2">
          <ShieldCheck class="h-3.5 w-3.5 text-[#A1A1AA]" />
          <h2 class="font-mono text-[12px] font-semibold uppercase tracking-[0.06em] text-[#FAFAFA]">oauth.providers</h2>
          <span class="font-mono text-[11px] text-[#71717A]">({{ oauthList.length }})</span>
        </div>

        <div class="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-4">
          <ProviderCard
            v-for="p in oauthList"
            :key="p.id"
            :item="toCardItem(p)"
            :stats="getStatsForProvider(p.id)"
            @select="openProviderDetail"
            @toggle="handleToggleProvider"
          />
        </div>
      </section>

      <!-- 2. Free Tier & Public Providers -->
      <section v-if="freeList.length > 0 && (categoryTab === 'all' || categoryTab === 'free')" class="space-y-3">
        <div class="flex items-center gap-2 border-b border-[#1E1E22] pb-2">
          <Globe class="h-3.5 w-3.5 text-[#A1A1AA]" />
          <h2 class="font-mono text-[12px] font-semibold uppercase tracking-[0.06em] text-[#FAFAFA]">free.providers</h2>
          <span class="font-mono text-[11px] text-[#71717A]">({{ freeList.length }})</span>
        </div>

        <div class="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-4">
          <ProviderCard
            v-for="p in freeList"
            :key="p.id"
            :item="toCardItem(p)"
            :stats="getStatsForProvider(p.id)"
            @select="openProviderDetail"
            @toggle="handleToggleProvider"
          />
        </div>
      </section>

      <!-- 3. Web Session Providers -->
      <section v-if="webCookieList.length > 0 && (categoryTab === 'all' || categoryTab === 'free')" class="space-y-3">
        <div class="flex items-center gap-2 border-b border-[#1E1E22] pb-2">
          <Cookie class="h-3.5 w-3.5 text-[#A1A1AA]" />
          <h2 class="font-mono text-[12px] font-semibold uppercase tracking-[0.06em] text-[#FAFAFA]">session.providers</h2>
          <span class="font-mono text-[11px] text-[#71717A]">({{ webCookieList.length }})</span>
        </div>

        <div class="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-4">
          <ProviderCard
            v-for="p in webCookieList"
            :key="p.id"
            :item="toCardItem(p)"
            :stats="getStatsForProvider(p.id)"
            @select="openProviderDetail"
            @toggle="handleToggleProvider"
          />
        </div>
      </section>

      <!-- 4. API Key Providers -->
      <section v-if="apikeyList.length > 0 && (categoryTab === 'all' || categoryTab === 'apikey')" class="space-y-3">
        <div class="flex items-center gap-2 border-b border-[#1E1E22] pb-2">
          <KeyRound class="h-3.5 w-3.5 text-[#A1A1AA]" />
          <h2 class="font-mono text-[12px] font-semibold uppercase tracking-[0.06em] text-[#FAFAFA]">apikey.providers</h2>
          <span class="font-mono text-[11px] text-[#71717A]">({{ apikeyList.length }})</span>
        </div>

        <div class="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-4">
          <ProviderCard
            v-for="p in apikeyList"
            :key="p.id"
            :item="toCardItem(p)"
            :stats="getStatsForProvider(p.id)"
            @select="openProviderDetail"
            @toggle="handleToggleProvider"
          />
        </div>
      </section>
    </template>

    <!-- Engine cURL & Live Test Modal -->
    <AppModal
      v-model:open="snippetModalOpen"
      :title="`${engine.label} · Wire Snippet`"
      :subtitle="engine.description"
      max-width-class="max-w-xl"
    >
      <div class="space-y-4">
        <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
          <label class="block space-y-1">
            <span class="font-mono text-[11px] text-[#A1A1AA]">Provider</span>
            <AppSelect
              v-model="snippetProviderId"
              :options="snippetProviderOptions"
              aria-label="Pilih provider"
            />
          </label>
          <label class="block space-y-1">
            <span class="font-mono text-[11px] text-[#A1A1AA]">Model</span>
            <AppSelect
              v-model="snippetModelId"
              :options="snippetModelOptions"
              aria-label="Pilih model"
            />
          </label>
        </div>

        <div class="space-y-1.5">
          <div class="flex items-center justify-between">
            <span class="font-mono text-[11px] uppercase tracking-[0.06em] text-[#71717A]">
              Contoh Request cURL
            </span>
            <button
              type="button"
              class="inline-flex items-center gap-1 rounded-[5px] border border-[#27272A] bg-[#18181B] px-2 py-1 font-mono text-[10px] text-[#E4E4E7] hover:border-[#52525B] cursor-pointer"
              @click="copyText(activeCurlSnippet, 'modal-curl')"
            >
              <Check v-if="copiedKey === 'modal-curl'" class="h-3 w-3 text-[#4ADE80]" />
              <Copy v-else class="h-3 w-3" />
              <span>{{ copiedKey === "modal-curl" ? "Copied" : "Copy cURL" }}</span>
            </button>
          </div>
          <pre class="overflow-x-auto rounded-[6px] border border-[#27272A] bg-[#09090B] p-3 font-mono text-[11px] leading-relaxed text-[#D4D4D8]">{{ activeCurlSnippet }}</pre>
        </div>

        <div v-if="canRunLiveTest" class="space-y-2 border-t border-[#1E1E22] pt-3">
          <div class="font-mono text-[11px] uppercase tracking-[0.06em] text-[#71717A]">
            Live Gateway Test
          </div>
          <div class="flex gap-2">
            <input
              v-model="testInput"
              type="text"
              class="cs-input h-9 flex-1 px-3 text-[12px]"
            />
            <button
              type="button"
              :disabled="testingLive"
              class="cs-btn cs-btn-primary h-9 px-3 text-[11px] font-mono"
              @click="runLiveTest"
            >
              <Loader2 v-if="testingLive" class="h-3.5 w-3.5 animate-spin" />
              <Play v-else class="h-3.5 w-3.5" />
              <span>Test</span>
            </button>
          </div>
          <div
            v-if="testResult"
            class="rounded-[6px] border border-[#22C55E]/35 bg-[#22C55E]/10 px-3 py-2 font-mono text-[11px] text-[#86EFAC]"
          >
            {{ testResult }}
          </div>
          <div
            v-if="testError"
            class="rounded-[6px] border border-[#EF4444]/35 bg-[#EF4444]/10 px-3 py-2 font-mono text-[11px] text-[#FCA5A5]"
          >
            {{ testError }}
          </div>
        </div>
      </div>
    </AppModal>
  </div>
</template>
