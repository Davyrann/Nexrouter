<script setup lang="ts">
import { computed, onMounted, ref } from "vue";
import { useRouter } from "vue-router";
import {
  Cookie,
  Globe,
  KeyRound,
  Plus,
  Search,
  Server,
  ShieldCheck,
  Terminal,
  Trash2,
  X,
} from "@lucide/vue";
import {
  apiFetch,
  type CatalogProviderDTO,
  type ProviderConnectionDTO,
  type ProviderNodeDTO,
} from "@/lib/api";
import { XROUTER_PROVIDERS, type XrouterProviderMeta } from "@/data/xrouterProviders";
import { useLiveTopics } from "@/lib/liveSync";
import AppSelect, { type SelectOption } from "@/components/AppSelect.vue";
import AppDropdown, { type DropdownActionItem } from "@/components/AppDropdown.vue";
import ProviderCard, { type ProviderCardItem, type ProviderCardStats } from "@/components/provider/ProviderCard.vue";
import AddCustomProviderModal, { type CustomVariant } from "@/components/provider/AddCustomProviderModal.vue";

type CategoryTab = "all" | "custom" | "oauth" | "apikey" | "free";
type StatusFilter = "all" | "active" | "error" | "disabled" | "unconfigured";

const APIKEY_INITIAL_VISIBLE = 20;

const STATUS_OPTIONS: SelectOption<StatusFilter>[] = [
  { value: "all", label: "All Status" },
  { value: "active", label: "Active / Ready" },
  { value: "error", label: "Has Errors" },
  { value: "disabled", label: "Disabled" },
  { value: "unconfigured", label: "Unconfigured" },
];

const CUSTOM_PROVIDER_MENU: DropdownActionItem[] = [
  {
    id: "openai",
    label: "OpenAI Compatible",
    description: "vLLM, LiteLLM, LM Studio",
    icon: Terminal,
  },
  {
    id: "anthropic",
    label: "Anthropic Compatible",
    description: "Messages API (/v1/messages)",
    icon: Terminal,
  },
  {
    id: "moonshot",
    label: "Moonshot Compatible",
    description: "Preset Moonshot / Kimi",
    icon: Terminal,
  },
];

const router = useRouter();
const connections = ref<ProviderConnectionDTO[]>([]);
const backendCatalog = ref<CatalogProviderDTO[]>([]);
const providerNodes = ref<ProviderNodeDTO[]>([]);
const loading = ref(true);
const hasLoaded = ref(false);
const loadError = ref<string | null>(null);

const searchQuery = ref("");
const statusFilter = ref<StatusFilter>("all");
const categoryTab = ref<CategoryTab>("all");
const showAllApikey = ref(false);

const customModalOpen = ref(false);
const customVariant = ref<CustomVariant>("openai");

const pruning = ref(false);

// Merge xrouter 150-provider registry with any extra entries from Go backend catalog
const allProviders = computed<XrouterProviderMeta[]>(() => {
  const byId = new Map<string, XrouterProviderMeta>();
  for (const p of XROUTER_PROVIDERS) {
    byId.set(p.id, p);
  }
  for (const bc of backendCatalog.value) {
    if (!byId.has(bc.id)) {
      byId.set(bc.id, {
        id: bc.id,
        name: bc.name,
        alias: bc.id,
        category: bc.authType === "oauth" ? "oauth" : bc.requiresKey ? "apikey" : "free",
        authType: bc.authType || "apikey",
        color: "#A1A1AA",
        textIcon: bc.id.slice(0, 2).toUpperCase(),
        website: "",
        apiKeyUrl: "",
        baseUrl: bc.baseUrl || bc.defaultBaseUrl || "",
        wireFormat: bc.wireFormat || "openai",
        priority: 999,
        noAuth: !bc.requiresKey,
        hidden: false,
        deprecated: false,
        serviceKinds: ["llm"],
        authHint: "",
        modelsCount: bc.models?.length || 0,
        sampleModels: (bc.models || []).slice(0, 6),
      });
    }
  }
  return Array.from(byId.values()).filter((p) => !p.hidden);
});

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
      const [provRes, nodesRes] = await Promise.all([
        apiFetch<{ connections?: ProviderConnectionDTO[]; catalog?: CatalogProviderDTO[] }>("/api/providers"),
        apiFetch<{ nodes?: ProviderNodeDTO[] }>("/api/provider-nodes"),
      ]);
      connections.value = provRes.connections ?? [];
      backendCatalog.value = provRes.catalog ?? [];
      providerNodes.value = nodesRes.nodes ?? [];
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

function matchesSearch(name: string, id: string, wireFormat: string): boolean {
  const q = searchQuery.value.trim().toLowerCase();
  if (!q) return true;
  return (
    name.toLowerCase().includes(q) ||
    id.toLowerCase().includes(q) ||
    wireFormat.toLowerCase().includes(q)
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

function toCardItem(p: XrouterProviderMeta): ProviderCardItem {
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
    wireFormat: p.wireFormat || "openai",
    noAuth: p.noAuth,
    modelsCount: p.modelsCount,
  };
}

function toCustomCardItem(node: ProviderNodeDTO): ProviderCardItem {
  const isAnthropic = node.type === "anthropic-compatible";
  const isMoonshot = /moonshot|kimi/i.test(node.name || "");
  return {
    id: node.id,
    iconId: isAnthropic ? "custom-anthropic" : isMoonshot ? "custom-moonshot" : "custom-openai",
    name: node.name,
    color: isAnthropic ? "#D97757" : isMoonshot ? "#6366F1" : "#10A37F",
    textIcon: isAnthropic ? "AC" : "OC",
    authLabel: isAnthropic ? "Anthropic Compatible" : isMoonshot ? "Moonshot Compatible" : "OpenAI Compatible",
    wireFormat: isAnthropic ? "claude" : node.apiType === "responses" ? "responses" : "openai",
    isCustom: true,
    modelsCount: node.models?.length || 0,
  };
}

const filteredCustomNodes = computed(() =>
  providerNodes.value.filter((n) => {
    const stats = getStatsForProvider(n.id);
    return (
      matchesSearch(n.name, n.prefix || n.id, n.type) &&
      matchesStatus(stats, false)
    );
  }),
);

const oauthList = computed(() =>
  allProviders.value
    .filter((p) => p.category === "oauth")
    .filter((p) => matchesSearch(p.name, p.id, p.wireFormat) && matchesStatus(getStatsForProvider(p.id), p.noAuth))
    .sort((a, b) => {
      const ca = getStatsForProvider(a.id).total > 0 ? 0 : 1;
      const cb = getStatsForProvider(b.id).total > 0 ? 0 : 1;
      if (ca !== cb) return ca - cb;
      return a.priority - b.priority || a.name.localeCompare(b.name);
    }),
);

const freeList = computed(() =>
  allProviders.value
    .filter((p) => p.category === "free" || p.category === "freeTier")
    .filter((p) => matchesSearch(p.name, p.id, p.wireFormat) && matchesStatus(getStatsForProvider(p.id), p.noAuth))
    .sort((a, b) => {
      const na = a.noAuth ? 0 : 1;
      const nb = b.noAuth ? 0 : 1;
      if (na !== nb) return na - nb;
      return a.priority - b.priority || a.name.localeCompare(b.name);
    }),
);

const webCookieList = computed(() =>
  allProviders.value
    .filter((p) => p.category === "webCookie")
    .filter((p) => matchesSearch(p.name, p.id, p.wireFormat) && matchesStatus(getStatsForProvider(p.id), p.noAuth))
    .sort((a, b) => a.priority - b.priority || a.name.localeCompare(b.name)),
);

const apikeyList = computed(() =>
  allProviders.value
    .filter((p) => p.category === "apikey")
    .filter((p) => matchesSearch(p.name, p.id, p.wireFormat) && matchesStatus(getStatsForProvider(p.id), p.noAuth))
    .sort((a, b) => {
      const ca = getStatsForProvider(a.id).total > 0 ? 0 : 1;
      const cb = getStatsForProvider(b.id).total > 0 ? 0 : 1;
      if (ca !== cb) return ca - cb;
      return a.name.localeCompare(b.name);
    }),
);

const isSearchingOrFiltered = computed(
  () => searchQuery.value.trim() !== "" || statusFilter.value !== "all",
);

const visibleApikeyList = computed(() =>
  isSearchingOrFiltered.value || showAllApikey.value
    ? apikeyList.value
    : apikeyList.value.slice(0, APIKEY_INITIAL_VISIBLE),
);

const counts = computed(() => {
  const custom = filteredCustomNodes.value.length;
  const oauth = oauthList.value.length;
  const free = freeList.value.length + webCookieList.value.length;
  const apikey = apikeyList.value.length;
  return {
    all: custom + oauth + free + apikey,
    custom,
    oauth,
    free,
    apikey,
  };
});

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

function openCustomModal(variant: CustomVariant) {
  customVariant.value = variant;
  customModalOpen.value = true;
}

function handleCustomMenuSelect(id: string) {
  if (id === "openai" || id === "anthropic" || id === "moonshot") {
    openCustomModal(id);
  }
}

function openProviderDetail(id: string) {
  router.push(`/provider/${encodeURIComponent(id)}`);
}

onMounted(() => refreshData(false));
useLiveTopics(["providers", "nodes", "models", "reconnect"], () => {
  void refreshData(true);
});
</script>

<template>
  <div class="mx-auto w-full max-w-6xl space-y-5">
    <!-- Top Filter & Actions Toolbar -->
    <section class="rounded-[8px] border border-[#27272A] bg-[#111114] p-4 space-y-3.5">
      <div class="flex flex-col gap-3 lg:flex-row lg:items-center lg:justify-between">
        <!-- Search Input -->
        <div class="relative flex-1 lg:max-w-md">
          <Search class="pointer-events-none absolute left-3 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-[#71717A]" />
          <input
            v-model="searchQuery"
            type="text"
            placeholder="Search providers by name, protocol, or ID..."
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

        <!-- Status Filter + Prune + Add Custom -->
        <div class="flex flex-wrap items-center gap-2">
          <AppSelect
            v-model="statusFilter"
            :options="STATUS_OPTIONS"
            aria-label="Filter provider berdasarkan status"
          />

          <button
            v-if="connections.some((c) => c.testStatus === 'error' || c.testStatus === 'expired')"
            type="button"
            class="cs-btn cs-btn-ghost h-9 px-3 text-[12px]"
            :disabled="pruning"
            @click="pruneDead"
          >
            <Trash2 class="h-3.5 w-3.5 text-[#FCA5A5]" />
            <span>{{ pruning ? "Pruning..." : "Prune Dead" }}</span>
          </button>

          <AppDropdown
            label="Add Custom"
            :icon="Plus"
            :items="CUSTOM_PROVIDER_MENU"
            @select="handleCustomMenuSelect"
          />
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
            categoryTab === 'custom'
              ? 'border-[#F4F4F5] bg-[#F4F4F5] text-[#09090B] font-semibold'
              : 'border-[#27272A] bg-[#09090B] text-[#A1A1AA] hover:border-[#3F3F46] hover:text-[#FAFAFA]',
          ]"
          @click="categoryTab = 'custom'"
        >
          <Terminal class="h-3.5 w-3.5" />
          <span>Custom</span>
          <span class="font-mono text-[11px] opacity-75 tabular-nums">({{ counts.custom }})</span>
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

      <!-- 1. Custom Endpoints -->
      <section v-if="categoryTab === 'all' || categoryTab === 'custom'" class="space-y-3">
        <div class="flex items-center gap-2 border-b border-[#1E1E22] pb-2">
          <Terminal class="h-3.5 w-3.5 text-[#A1A1AA]" />
          <h2 class="font-mono text-[12px] font-semibold uppercase tracking-[0.06em] text-[#FAFAFA]">custom.endpoints</h2>
          <span class="font-mono text-[11px] text-[#71717A]">({{ filteredCustomNodes.length }})</span>
        </div>

        <div
          v-if="filteredCustomNodes.length === 0"
          class="rounded-[8px] border border-dashed border-[#27272A] bg-[#111114]/60 px-4 py-6 text-center text-[12px] text-[#71717A]"
        >
          Belum ada custom endpoint. Gunakan tombol <strong class="text-[#D4D4D8]">Add Custom</strong> untuk menambahkan endpoint OpenAI / Anthropic / Moonshot Compatible.
        </div>

        <div v-else class="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-4">
          <ProviderCard
            v-for="node in filteredCustomNodes"
            :key="node.id"
            :item="toCustomCardItem(node)"
            :stats="getStatsForProvider(node.id)"
            @select="openProviderDetail"
            @toggle="handleToggleProvider"
          />
        </div>
      </section>

      <!-- 2. OAuth Providers -->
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

      <!-- 3. Free Tier & Public Providers -->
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

      <!-- 4. Web Session Providers -->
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

      <!-- 5. API Key Providers -->
      <section v-if="apikeyList.length > 0 && (categoryTab === 'all' || categoryTab === 'apikey')" class="space-y-3">
        <div class="flex items-center gap-2 border-b border-[#1E1E22] pb-2">
          <KeyRound class="h-3.5 w-3.5 text-[#A1A1AA]" />
          <h2 class="font-mono text-[12px] font-semibold uppercase tracking-[0.06em] text-[#FAFAFA]">apikey.providers</h2>
          <span class="font-mono text-[11px] text-[#71717A]">({{ apikeyList.length }})</span>
        </div>

        <div class="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-4">
          <ProviderCard
            v-for="p in visibleApikeyList"
            :key="p.id"
            :item="toCardItem(p)"
            :stats="getStatsForProvider(p.id)"
            @select="openProviderDetail"
            @toggle="handleToggleProvider"
          />
        </div>

        <div v-if="!isSearchingOrFiltered && apikeyList.length > APIKEY_INITIAL_VISIBLE" class="flex justify-center pt-2">
          <button
            type="button"
            class="cs-btn cs-btn-ghost h-9 px-5 text-[12px]"
            @click="showAllApikey = !showAllApikey"
          >
            {{ showAllApikey ? "Show fewer providers" : `Show all ${apikeyList.length} providers` }}
          </button>
        </div>
      </section>
    </template>

    <!-- Modals -->
    <AddCustomProviderModal
      :open="customModalOpen"
      :variant="customVariant"
      @close="customModalOpen = false"
      @created="fetchData"
    />
  </div>
</template>
