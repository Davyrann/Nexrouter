<script setup lang="ts">
import { computed, onMounted, reactive, ref } from "vue";
import {
  AlertTriangle,
  ArrowRight,
  Check,
  Copy,
  Cpu,
  Layers,
  Link2,
  Pencil,
  Plus,
  Search,
  Sparkles,
  Trash2,
  X,
} from "@lucide/vue";
import {
  apiFetch,
  type CatalogProviderDTO,
  type ComboDTO,
  type ModelCatalogDTO,
  type ProviderConnectionDTO,
  type ProviderNodeDTO,
  type StudioModelDTO,
} from "@/lib/api";
import {
  buildReadyProviderInfo,
  filterAvailableModels,
  validateModelTarget,
} from "@/lib/modelAvailability";
import { useLiveTopics } from "@/lib/liveSync";
import AppModal from "@/components/AppModal.vue";
import AppSelect, { type SelectOption } from "@/components/AppSelect.vue";
import ProviderModelPickerModal from "@/components/ProviderModelPickerModal.vue";

type ModelsTab = "catalog" | "aliases" | "studio";
type StatusFilter = "all" | "enabled" | "disabled";
type CapabilityKey = "vision" | "tools" | "reasoning" | "pdf";

const INITIAL_CATALOG_VISIBLE = 60;

const STATUS_OPTIONS: SelectOption<StatusFilter>[] = [
  { value: "all", label: "All Status" },
  { value: "enabled", label: "Enabled Only" },
  { value: "disabled", label: "Disabled Only" },
];

const WIRE_OPTIONS: SelectOption[] = [
  { value: "all", label: "All Wire Formats" },
  { value: "openai", label: "OpenAI" },
  { value: "claude", label: "Anthropic Claude" },
  { value: "gemini", label: "Google Gemini" },
  { value: "openai-responses", label: "OpenAI Responses" },
  { value: "ollama", label: "Ollama" },
];

const activeTab = ref<ModelsTab>("catalog");
const catalogModels = ref<ModelCatalogDTO[]>([]);
const aliases = ref<Record<string, string>>({});
const studioModels = ref<StudioModelDTO[]>([]);
const combos = ref<ComboDTO[]>([]);
const connections = ref<ProviderConnectionDTO[]>([]);
const catalogProviders = ref<CatalogProviderDTO[]>([]);
const providerNodes = ref<ProviderNodeDTO[]>([]);

const loading = ref(true);
const loadError = ref<string | null>(null);
const actionFeedback = ref<{ type: "success" | "error"; text: string } | null>(null);

const searchQuery = ref("");
const providerFilter = ref("all");
const wireFilter = ref("all");
const statusFilter = ref<StatusFilter>("all");
const capabilityFilter = ref<Set<CapabilityKey>>(new Set());
const showAllCatalog = ref(false);
const togglingId = ref<string | null>(null);
const copiedId = ref<string | null>(null);

// Alias modal state
const showAliasModal = ref(false);
const savingAlias = ref(false);
const aliasError = ref<string | null>(null);
const aliasForm = reactive({
  alias: "",
  target: "",
});

// Studio Virtual Model modal state
const showStudioModal = ref(false);
const editingStudio = ref<StudioModelDTO | null>(null);
const savingStudio = ref(false);
const studioError = ref<string | null>(null);
const studioForm = reactive({
  id: "",
  name: "",
  target: "",
  description: "",
  systemPrompt: "",
  isActive: true,
});

const targetPickerFor = ref<"alias" | "studio" | null>(null);

const confirmDeleteStudio = ref<StudioModelDTO | null>(null);
const deletingStudio = ref(false);

async function refreshAll(silent: boolean) {
  if (!silent) {
    loading.value = true;
    loadError.value = null;
  }
  try {
    const [modelsRes, combosRes, providersRes, nodesRes] = await Promise.all([
      apiFetch<{
        models?: ModelCatalogDTO[];
        aliases?: Record<string, string>;
        studio?: StudioModelDTO[];
      }>("/api/models"),
      apiFetch<{ combos?: ComboDTO[] }>("/api/combos"),
      apiFetch<{ connections?: ProviderConnectionDTO[]; catalog?: CatalogProviderDTO[] }>("/api/providers"),
      apiFetch<{ nodes?: ProviderNodeDTO[] }>("/api/provider-nodes"),
    ]);
    catalogModels.value = modelsRes.models ?? [];
    aliases.value = modelsRes.aliases ?? {};
    studioModels.value = modelsRes.studio ?? [];
    combos.value = combosRes.combos ?? [];
    connections.value = providersRes.connections ?? [];
    catalogProviders.value = providersRes.catalog ?? [];
    providerNodes.value = nodesRes.nodes ?? [];
    loadError.value = null;
  } catch (err) {
    if (!silent) {
      loadError.value = err instanceof Error ? err.message : "Gagal memuat katalog model";
    }
  } finally {
    if (!silent) {
      loading.value = false;
    }
  }
}

onMounted(() => refreshAll(false));
useLiveTopics(["models", "nodes", "combos", "providers", "reconnect"], () => {
  void refreshAll(true);
});

const readyInfo = computed(() =>
  buildReadyProviderInfo({
    connections: connections.value,
    catalogProviders: catalogProviders.value,
    providerNodes: providerNodes.value,
  }),
);

const availableTargetModels = computed<ModelCatalogDTO[]>(() =>
  filterAvailableModels({
    models: catalogModels.value,
    connections: connections.value,
    catalogProviders: catalogProviders.value,
    providerNodes: providerNodes.value,
  }),
);

function validateTargetInput(raw: string): string | null {
  return validateModelTarget({
    target: raw,
    availableModels: availableTargetModels.value,
    readyKeys: readyInfo.value.readyKeys,
    aliasToId: readyInfo.value.aliasToId,
    allowCombos: true,
    combos: combos.value,
  });
}

const providerOptions = computed<SelectOption[]>(() => {
  const unique = Array.from(new Set(catalogModels.value.map((m) => m.provider))).sort();
  return [
    { value: "all", label: `All Providers (${unique.length})` },
    ...unique.map((p) => ({ value: p, label: p })),
  ];
});

const isFilteringCatalog = computed(
  () =>
    searchQuery.value.trim() !== "" ||
    providerFilter.value !== "all" ||
    wireFilter.value !== "all" ||
    statusFilter.value !== "all" ||
    capabilityFilter.value.size > 0,
);

const filteredCatalogModels = computed(() => {
  const q = searchQuery.value.trim().toLowerCase();
  return catalogModels.value.filter((m) => {
    if (providerFilter.value !== "all" && m.provider !== providerFilter.value) return false;
    if (wireFilter.value !== "all" && (m.wireFormat || "openai") !== wireFilter.value) return false;
    if (statusFilter.value === "enabled" && m.disabled) return false;
    if (statusFilter.value === "disabled" && !m.disabled) return false;

    for (const cap of capabilityFilter.value) {
      if (!m.capabilities?.[cap]) return false;
    }

    if (!q) return true;
    return (
      m.id.toLowerCase().includes(q) ||
      m.name.toLowerCase().includes(q) ||
      m.provider.toLowerCase().includes(q) ||
      m.model.toLowerCase().includes(q)
    );
  });
});

const visibleCatalogModels = computed(() =>
  isFilteringCatalog.value || showAllCatalog.value
    ? filteredCatalogModels.value
    : filteredCatalogModels.value.slice(0, INITIAL_CATALOG_VISIBLE),
);

const enabledCount = computed(() => catalogModels.value.filter((m) => !m.disabled).length);
const disabledCount = computed(() => catalogModels.value.filter((m) => m.disabled).length);

const aliasEntries = computed(() => {
  const q = searchQuery.value.trim().toLowerCase();
  return Object.entries(aliases.value)
    .sort(([a], [b]) => a.localeCompare(b))
    .filter(([alias, target]) => {
      if (!q) return true;
      return alias.toLowerCase().includes(q) || target.toLowerCase().includes(q);
    });
});

const filteredStudioModels = computed(() => {
  const q = searchQuery.value.trim().toLowerCase();
  if (!q) return studioModels.value;
  return studioModels.value.filter(
    (s) =>
      s.name.toLowerCase().includes(q) ||
      s.target.toLowerCase().includes(q) ||
      (s.description || "").toLowerCase().includes(q),
  );
});

function toggleCapability(cap: CapabilityKey) {
  const next = new Set(capabilityFilter.value);
  if (next.has(cap)) next.delete(cap);
  else next.add(cap);
  capabilityFilter.value = next;
}

function formatContext(ctx?: number): string {
  if (!ctx || ctx <= 0) return "";
  if (ctx >= 1_000_000) return `${(ctx / 1_000_000).toFixed(ctx % 1_000_000 === 0 ? 0 : 1)}M`;
  if (ctx >= 1_000) return `${Math.round(ctx / 1_000)}K`;
  return String(ctx);
}

function activeCapabilities(m: ModelCatalogDTO): string[] {
  const caps: string[] = [];
  if (m.capabilities?.vision) caps.push("vision");
  if (m.capabilities?.tools) caps.push("tools");
  if (m.capabilities?.reasoning) caps.push("reasoning");
  if (m.capabilities?.pdf) caps.push("pdf");
  return caps;
}

async function copyText(text: string, id: string) {
  try {
    await navigator.clipboard.writeText(text);
    copiedId.value = id;
    window.setTimeout(() => {
      if (copiedId.value === id) copiedId.value = null;
    }, 1600);
  } catch {
    // Clipboard unavailable
  }
}

async function toggleModelDisabled(m: ModelCatalogDTO) {
  togglingId.value = m.id;
  actionFeedback.value = null;
  try {
    await apiFetch("/api/models/disabled", {
      method: "POST",
      body: JSON.stringify({
        provider: m.provider,
        model: m.model,
        disabled: !m.disabled,
      }),
    });
    await refreshAll(true);
  } catch (err) {
    actionFeedback.value = {
      type: "error",
      text: err instanceof Error ? err.message : "Gagal mengubah status model",
    };
  } finally {
    togglingId.value = null;
  }
}

// --- Alias actions ---

function openAliasModal(prefillTarget = "", prefillAlias = "") {
  aliasError.value = null;
  aliasForm.alias = prefillAlias;
  aliasForm.target = prefillTarget;
  showAliasModal.value = true;
}

async function submitAlias() {
  if (!aliasForm.alias.trim() || !aliasForm.target.trim()) {
    aliasError.value = "Alias dan target model wajib diisi.";
    return;
  }
  const targetErr = validateTargetInput(aliasForm.target);
  if (targetErr) {
    aliasError.value = targetErr;
    return;
  }
  savingAlias.value = true;
  aliasError.value = null;
  try {
    const res = await apiFetch<{ aliases?: Record<string, string> }>("/api/models/alias", {
      method: "PUT",
      body: JSON.stringify({
        alias: aliasForm.alias.trim(),
        target: aliasForm.target.trim(),
      }),
    });
    if (res.aliases) aliases.value = res.aliases;
    actionFeedback.value = {
      type: "success",
      text: `Alias "${aliasForm.alias.trim()}" -> "${aliasForm.target.trim()}" disimpan.`,
    };
    showAliasModal.value = false;
  } catch (err) {
    aliasError.value = err instanceof Error ? err.message : "Gagal menyimpan alias";
  } finally {
    savingAlias.value = false;
  }
}

async function deleteAlias(aliasName: string) {
  actionFeedback.value = null;
  try {
    const res = await apiFetch<{ aliases?: Record<string, string> }>(
      `/api/models/alias?alias=${encodeURIComponent(aliasName)}`,
      { method: "DELETE" },
    );
    if (res.aliases) aliases.value = res.aliases;
    else await refreshAll(true);
    actionFeedback.value = { type: "success", text: `Alias "${aliasName}" dihapus.` };
  } catch (err) {
    actionFeedback.value = {
      type: "error",
      text: err instanceof Error ? err.message : "Gagal menghapus alias",
    };
  }
}

// --- Studio Virtual Model actions ---

function openCreateStudio() {
  editingStudio.value = null;
  studioError.value = null;
  studioForm.id = "";
  studioForm.name = "";
  studioForm.target = "";
  studioForm.description = "";
  studioForm.systemPrompt = "";
  studioForm.isActive = true;
  showStudioModal.value = true;
}

function openEditStudio(s: StudioModelDTO) {
  editingStudio.value = s;
  studioError.value = null;
  studioForm.id = s.id;
  studioForm.name = s.name;
  studioForm.target = s.target;
  studioForm.description = s.description || "";
  studioForm.systemPrompt = s.systemPrompt || "";
  studioForm.isActive = s.isActive;
  showStudioModal.value = true;
}

async function submitStudioModel() {
  if (!studioForm.name.trim() || !studioForm.target.trim()) {
    studioError.value = "Nama virtual model dan target wajib diisi.";
    return;
  }
  const targetErr = validateTargetInput(studioForm.target);
  if (targetErr) {
    studioError.value = targetErr;
    return;
  }
  savingStudio.value = true;
  studioError.value = null;
  try {
    const res = await apiFetch<{ studio?: StudioModelDTO[] }>("/api/model-editor", {
      method: "POST",
      body: JSON.stringify({
        id: studioForm.id || undefined,
        name: studioForm.name.trim(),
        target: studioForm.target.trim(),
        description: studioForm.description.trim(),
        systemPrompt: studioForm.systemPrompt,
        isActive: studioForm.isActive,
      }),
    });
    if (res.studio) studioModels.value = res.studio;
    else await refreshAll(true);
    actionFeedback.value = {
      type: "success",
      text: `Virtual model "${studioForm.name.trim()}" disimpan.`,
    };
    showStudioModal.value = false;
  } catch (err) {
    studioError.value = err instanceof Error ? err.message : "Gagal menyimpan virtual model";
  } finally {
    savingStudio.value = false;
  }
}

async function toggleStudioActive(s: StudioModelDTO) {
  actionFeedback.value = null;
  try {
    const res = await apiFetch<{ studio?: StudioModelDTO[] }>("/api/model-editor", {
      method: "POST",
      body: JSON.stringify({
        id: s.id,
        name: s.name,
        target: s.target,
        description: s.description || "",
        systemPrompt: s.systemPrompt || "",
        isActive: !s.isActive,
      }),
    });
    if (res.studio) studioModels.value = res.studio;
    else await refreshAll(true);
  } catch (err) {
    actionFeedback.value = {
      type: "error",
      text: err instanceof Error ? err.message : "Gagal mengubah status virtual model",
    };
  }
}

async function deleteStudioModel() {
  if (!confirmDeleteStudio.value) return;
  deletingStudio.value = true;
  actionFeedback.value = null;
  try {
    const targetName = confirmDeleteStudio.value.name;
    await apiFetch(`/api/model-editor?id=${encodeURIComponent(confirmDeleteStudio.value.id)}`, {
      method: "DELETE",
    });
    confirmDeleteStudio.value = null;
    await refreshAll(true);
    actionFeedback.value = { type: "success", text: `Virtual model "${targetName}" dihapus.` };
  } catch (err) {
    actionFeedback.value = {
      type: "error",
      text: err instanceof Error ? err.message : "Gagal menghapus virtual model",
    };
  } finally {
    deletingStudio.value = false;
  }
}
</script>

<template>
  <div class="mx-auto w-full max-w-6xl space-y-5">
    <!-- Top Search & Mode Tabs Toolbar -->
    <section class="rounded-[8px] border border-[#27272A] bg-[#111114] p-4 space-y-3.5">
      <div class="flex flex-col gap-3 lg:flex-row lg:items-center lg:justify-between">
        <div class="relative flex-1 lg:max-w-md">
          <Search class="pointer-events-none absolute left-3 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-[#71717A]" />
          <input
            v-model="searchQuery"
            type="text"
            placeholder="Search models, providers, aliases, or virtual studio..."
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

        <div class="flex flex-wrap items-center gap-2">
          <span class="hidden sm:inline-flex h-8 items-center gap-2 rounded-[5px] border border-[#27272A] bg-[#09090B] px-2.5 font-mono text-[11px] text-[#71717A] tabular-nums">
            <span class="text-[#22C55E]">{{ enabledCount }} active</span>
            <span class="text-[#3F3F46]">/</span>
            <span>{{ disabledCount }} disabled</span>
          </span>

          <button
            v-if="activeTab === 'studio'"
            type="button"
            class="cs-btn cs-btn-primary h-9 px-3.5 text-[12px] sm:min-w-[156px] justify-center"
            @click="openCreateStudio"
          >
            <Plus class="h-3.5 w-3.5" />
            <span>New Virtual Model</span>
          </button>

          <button
            v-else
            type="button"
            class="cs-btn cs-btn-primary h-9 px-3.5 text-[12px] sm:min-w-[156px] justify-center"
            @click="openAliasModal()"
          >
            <Plus class="h-3.5 w-3.5" />
            <span>Add Alias</span>
          </button>
        </div>
      </div>

      <!-- Segmented Mode Tabs -->
      <div class="flex items-center gap-2 overflow-x-auto border-t border-[#1E1E22] pt-3.5 pb-1 text-[12px]">
        <button
          type="button"
          :class="[
            'inline-flex h-8 shrink-0 items-center gap-2 rounded-[6px] border px-3 font-medium whitespace-nowrap transition-colors cursor-pointer',
            activeTab === 'catalog'
              ? 'border-[#F4F4F5] bg-[#F4F4F5] text-[#09090B] font-semibold'
              : 'border-[#27272A] bg-[#09090B] text-[#A1A1AA] hover:border-[#3F3F46] hover:text-[#FAFAFA]',
          ]"
          @click="activeTab = 'catalog'"
        >
          <Cpu class="h-3.5 w-3.5" />
          <span>Catalog</span>
          <span class="font-mono text-[11px] opacity-75 tabular-nums">({{ catalogModels.length }})</span>
        </button>

        <button
          type="button"
          :class="[
            'inline-flex h-8 shrink-0 items-center gap-2 rounded-[6px] border px-3 font-medium whitespace-nowrap transition-colors cursor-pointer',
            activeTab === 'aliases'
              ? 'border-[#F4F4F5] bg-[#F4F4F5] text-[#09090B] font-semibold'
              : 'border-[#27272A] bg-[#09090B] text-[#A1A1AA] hover:border-[#3F3F46] hover:text-[#FAFAFA]',
          ]"
          @click="activeTab = 'aliases'"
        >
          <Link2 class="h-3.5 w-3.5" />
          <span>Aliases</span>
          <span class="font-mono text-[11px] opacity-75 tabular-nums">({{ Object.keys(aliases).length }})</span>
        </button>

        <button
          type="button"
          :class="[
            'inline-flex h-8 shrink-0 items-center gap-2 rounded-[6px] border px-3 font-medium whitespace-nowrap transition-colors cursor-pointer',
            activeTab === 'studio'
              ? 'border-[#F4F4F5] bg-[#F4F4F5] text-[#09090B] font-semibold'
              : 'border-[#27272A] bg-[#09090B] text-[#A1A1AA] hover:border-[#3F3F46] hover:text-[#FAFAFA]',
          ]"
          @click="activeTab = 'studio'"
        >
          <Sparkles class="h-3.5 w-3.5" />
          <span>Virtual Studio</span>
          <span class="font-mono text-[11px] opacity-75 tabular-nums">({{ studioModels.length }})</span>
        </button>
      </div>
    </section>

    <!-- Feedback Banner -->
    <div
      v-if="actionFeedback"
      :class="[
        'rounded-[6px] border px-4 py-3 text-[13px] flex items-center justify-between gap-3',
        actionFeedback.type === 'success'
          ? 'border-[#27272A] bg-[#111114] text-[#D4D4D8]'
          : 'border-[#7F1D1D] bg-[#450A0A]/40 text-[#FCA5A5]',
      ]"
    >
      <span>{{ actionFeedback.text }}</span>
      <button
        type="button"
        class="text-[#71717A] hover:text-[#FAFAFA] cursor-pointer"
        aria-label="Tutup pesan"
        @click="actionFeedback = null"
      >
        <X class="h-4 w-4" />
      </button>
    </div>

    <!-- Loading / Error -->
    <div v-if="loading" class="rounded-[8px] border border-[#27272A] bg-[#111114] p-6 font-mono text-[12px] text-[#71717A]">
      Memuat katalog model, alias, dan studio...
    </div>

    <div
      v-else-if="loadError"
      class="flex items-center justify-between gap-3 rounded-[8px] border border-[#7F1D1D] bg-[#450A0A]/40 px-4 py-3 text-[13px] text-[#FCA5A5]"
    >
      <span>{{ loadError }}</span>
      <button type="button" class="cs-btn cs-btn-ghost h-8 px-3 text-[12px]" @click="refreshAll(false)">
        Coba lagi
      </button>
    </div>

    <!-- TAB 1: Catalog -->
    <template v-else-if="activeTab === 'catalog'">
      <section class="rounded-[8px] border border-[#27272A] bg-[#111114] p-4 space-y-3">
        <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-2.5">
          <div class="flex flex-wrap items-center gap-2">
            <AppSelect
              v-model="providerFilter"
              :options="providerOptions"
              aria-label="Filter provider"
            />
            <AppSelect
              v-model="wireFilter"
              :options="WIRE_OPTIONS"
              aria-label="Filter wire format"
            />
            <AppSelect
              v-model="statusFilter"
              :options="STATUS_OPTIONS"
              aria-label="Filter status model"
            />
          </div>

          <div class="flex flex-wrap items-center gap-1.5">
            <button
              v-for="cap in (['vision', 'tools', 'reasoning', 'pdf'] as const)"
              :key="cap"
              type="button"
              :class="[
                'h-7 rounded-[5px] border px-2.5 font-mono text-[11px] transition-colors cursor-pointer',
                capabilityFilter.has(cap)
                  ? 'border-[#F4F4F5] bg-[#F4F4F5] text-[#09090B] font-semibold'
                  : 'border-[#27272A] bg-[#09090B] text-[#71717A] hover:border-[#3F3F46] hover:text-[#D4D4D8]',
              ]"
              @click="toggleCapability(cap)"
            >
              {{ cap }}
            </button>
          </div>
        </div>

        <div class="flex items-center justify-between border-t border-[#1E1E22] pt-2.5 font-mono text-[11px] text-[#71717A]">
          <span>showing {{ visibleCatalogModels.length }} of {{ filteredCatalogModels.length }} matching models</span>
          <button
            v-if="isFilteringCatalog"
            type="button"
            class="text-[#A1A1AA] hover:text-[#FAFAFA] cursor-pointer"
            @click="
              searchQuery = '';
              providerFilter = 'all';
              wireFilter = 'all';
              statusFilter = 'all';
              capabilityFilter = new Set();
            "
          >
            reset filters
          </button>
        </div>
      </section>

      <div
        v-if="filteredCatalogModels.length === 0"
        class="rounded-[8px] border border-dashed border-[#27272A] bg-[#111114] px-6 py-10 text-center font-mono text-[12px] text-[#71717A]"
      >
        Tidak ada model yang cocok dengan filter saat ini.
      </div>

      <section v-else class="rounded-[8px] border border-[#27272A] bg-[#111114] divide-y divide-[#1E1E22]">
        <div
          v-for="m in visibleCatalogModels"
          :key="m.id"
          class="flex flex-col sm:flex-row sm:items-center justify-between gap-3 px-4 py-3 hover:bg-[#141418] transition-colors"
        >
          <div class="min-w-0 space-y-1">
            <div class="flex flex-wrap items-center gap-2">
              <code
                :class="[
                  'font-mono text-[13px] font-semibold truncate',
                  m.disabled ? 'text-[#71717A] line-through' : 'text-[#FAFAFA]',
                ]"
              >
                {{ m.id }}
              </code>
              <span
                :class="[
                  'inline-flex h-5 shrink-0 items-center rounded-[4px] px-1.5 font-mono text-[10px]',
                  m.disabled ? 'cs-ambient-idle' : 'cs-ambient-ok',
                ]"
              >
                {{ m.disabled ? "disabled" : "active" }}
              </span>
              <button
                type="button"
                class="inline-flex h-6 items-center gap-1 rounded-[4px] border border-[#27272A] bg-[#09090B] px-1.5 font-mono text-[10px] text-[#71717A] hover:border-[#3F3F46] hover:text-[#FAFAFA] cursor-pointer"
                title="Copy model ID"
                @click="copyText(m.id, `cat:${m.id}`)"
              >
                <Check v-if="copiedId === `cat:${m.id}`" class="h-3 w-3 text-[#22C55E]" />
                <Copy v-else class="h-3 w-3" />
              </button>
              <span class="text-[12px] text-[#A1A1AA] truncate">{{ m.name }}</span>
            </div>

            <div class="flex flex-wrap items-center gap-1.5 font-mono text-[10px] text-[#71717A]">
              <span class="rounded-[4px] border border-[#27272A] bg-[#09090B] px-1.5 py-0.5 text-[#D4D4D8]">
                {{ m.provider }}
              </span>
              <span class="rounded-[4px] border border-[#27272A] bg-[#09090B] px-1.5 py-0.5">
                {{ m.wireFormat || "openai" }}
              </span>
              <span
                v-if="formatContext(m.contextWindow)"
                class="rounded-[4px] border border-[#27272A] bg-[#09090B] px-1.5 py-0.5 tabular-nums"
              >
                ctx {{ formatContext(m.contextWindow) }}
              </span>
              <span
                v-for="cap in activeCapabilities(m)"
                :key="cap"
                class="rounded-[4px] border border-[#27272A] bg-[#18181B] px-1.5 py-0.5 text-[#A1A1AA]"
              >
                {{ cap }}
              </span>
              <span
                v-if="m.pricing && (m.pricing.inputPer1M || m.pricing.outputPer1M)"
                class="rounded-[4px] border border-[#27272A] bg-[#09090B] px-1.5 py-0.5 tabular-nums"
              >
                ${{ m.pricing.inputPer1M ?? 0 }} / ${{ m.pricing.outputPer1M ?? 0 }} per 1M
              </span>
            </div>
          </div>

          <div class="flex items-center justify-between sm:justify-end gap-2.5 shrink-0">
            <button
              type="button"
              class="cs-btn cs-btn-ghost h-7 px-2.5 text-[11px] font-mono"
              @click="openAliasModal(m.id)"
            >
              + alias
            </button>

            <button
              type="button"
              role="switch"
              :aria-label="`Toggle ${m.id}`"
              :aria-checked="!m.disabled"
              :disabled="togglingId === m.id"
              :class="[
                'relative inline-flex h-5 w-9 shrink-0 items-center rounded-full ring-1 ring-inset transition-colors duration-150 focus:outline-none focus-visible:ring-2 focus-visible:ring-[#71717A] cursor-pointer disabled:opacity-50',
                !m.disabled ? 'ring-[#F4F4F5] bg-[#F4F4F5]' : 'ring-[#3F3F46] bg-[#18181B]',
              ]"
              @click="toggleModelDisabled(m)"
            >
              <span
                :class="[
                  'inline-block h-3.5 w-3.5 rounded-full transition-transform duration-150',
                  !m.disabled ? 'translate-x-[18px] bg-[#09090B]' : 'translate-x-[3px] bg-[#71717A]',
                ]"
              />
            </button>
          </div>
        </div>
      </section>

      <div
        v-if="!isFilteringCatalog && filteredCatalogModels.length > INITIAL_CATALOG_VISIBLE"
        class="flex justify-center pt-1"
      >
        <button
          type="button"
          class="cs-btn cs-btn-ghost h-9 px-5 text-[12px]"
          @click="showAllCatalog = !showAllCatalog"
        >
          {{ showAllCatalog ? "Show fewer models" : `Show all ${filteredCatalogModels.length} models` }}
        </button>
      </div>
    </template>

    <!-- TAB 2: Aliases -->
    <template v-else-if="activeTab === 'aliases'">
      <div
        v-if="aliasEntries.length === 0"
        class="rounded-[8px] border border-dashed border-[#27272A] bg-[#111114] px-6 py-12 text-center space-y-3"
      >
        <Link2 class="mx-auto h-6 w-6 text-[#71717A]" />
        <div class="space-y-1">
          <div class="text-[14px] font-medium text-[#FAFAFA]">Belum ada model alias</div>
          <p class="mx-auto max-w-md text-[12px] text-[#71717A]">
            Petakan nama model singkat (mis. <code class="font-mono text-[#D4D4D8]">fast</code> atau <code class="font-mono text-[#D4D4D8]">gpt-4</code>) ke target model atau combo tertentu.
          </p>
        </div>
        <div class="pt-1">
          <button type="button" class="cs-btn cs-btn-primary h-9 px-4 text-[12px]" @click="openAliasModal()">
            <Plus class="h-3.5 w-3.5" />
            <span>Add Alias</span>
          </button>
        </div>
      </div>

      <section v-else class="rounded-[8px] border border-[#27272A] bg-[#111114] divide-y divide-[#1E1E22]">
        <div
          v-for="[aliasName, target] in aliasEntries"
          :key="aliasName"
          class="flex flex-col sm:flex-row sm:items-center justify-between gap-3 px-4 py-3"
        >
          <div class="flex flex-wrap items-center gap-2.5 min-w-0 font-mono text-[13px]">
            <span class="rounded-[4px] border border-[#27272A] bg-[#09090B] px-2.5 py-1 font-semibold text-[#FAFAFA]">
              {{ aliasName }}
            </span>
            <ArrowRight class="h-3.5 w-3.5 text-[#52525B] shrink-0" />
            <span class="truncate text-[#A1A1AA]">{{ target }}</span>
          </div>

          <div class="flex items-center gap-1.5 shrink-0">
            <button
              type="button"
              class="cs-btn cs-btn-ghost h-8 px-2.5 text-[12px]"
              @click="copyText(aliasName, `alias:${aliasName}`)"
            >
              <Check v-if="copiedId === `alias:${aliasName}`" class="h-3.5 w-3.5 text-[#22C55E]" />
              <Copy v-else class="h-3.5 w-3.5" />
              <span>{{ copiedId === `alias:${aliasName}` ? "Copied" : "Copy" }}</span>
            </button>
            <button
              type="button"
              class="cs-btn cs-btn-ghost h-8 px-2.5 text-[12px]"
              @click="openAliasModal(target, aliasName)"
            >
              <Pencil class="h-3.5 w-3.5" />
              <span>Edit</span>
            </button>
            <button
              type="button"
              class="inline-flex h-8 w-8 items-center justify-center rounded-[6px] border border-[#27272A] text-[#71717A] hover:border-[#7F1D1D] hover:bg-[#450A0A]/40 hover:text-[#FCA5A5] cursor-pointer"
              :aria-label="`Hapus alias ${aliasName}`"
              @click="deleteAlias(aliasName)"
            >
              <Trash2 class="h-3.5 w-3.5" />
            </button>
          </div>
        </div>
      </section>
    </template>

    <!-- TAB 3: Virtual Studio -->
    <template v-else>
      <div
        v-if="filteredStudioModels.length === 0"
        class="rounded-[8px] border border-dashed border-[#27272A] bg-[#111114] px-6 py-12 text-center space-y-3"
      >
        <Sparkles class="mx-auto h-6 w-6 text-[#71717A]" />
        <div class="space-y-1">
          <div class="text-[14px] font-medium text-[#FAFAFA]">Belum ada Virtual Studio model</div>
          <p class="mx-auto max-w-md text-[12px] text-[#71717A]">
            Buat preset virtual model dengan system prompt bawaan yang langsung diarahkan ke model upstream atau combo.
          </p>
        </div>
        <div class="pt-1">
          <button type="button" class="cs-btn cs-btn-primary h-9 px-4 text-[12px]" @click="openCreateStudio">
            <Plus class="h-3.5 w-3.5" />
            <span>Create Virtual Model</span>
          </button>
        </div>
      </div>

      <div v-else class="space-y-3">
        <article
          v-for="s in filteredStudioModels"
          :key="s.id"
          class="rounded-[8px] border border-[#27272A] bg-[#111114] p-4 sm:p-5 space-y-3"
        >
          <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-3">
            <div class="min-w-0 space-y-1">
              <div class="flex flex-wrap items-center gap-2">
                <h3 class="font-mono text-[14px] font-semibold text-[#FAFAFA] truncate">{{ s.name }}</h3>
                <span
                  :class="[
                    'inline-flex h-5 shrink-0 items-center rounded-[4px] px-1.5 font-mono text-[10px]',
                    s.isActive ? 'cs-ambient-ok' : 'cs-ambient-idle',
                  ]"
                >
                  {{ s.isActive ? "active" : "paused" }}
                </span>
                <button
                  type="button"
                  class="inline-flex h-6 items-center gap-1 rounded-[4px] border border-[#27272A] bg-[#09090B] px-2 font-mono text-[10px] text-[#A1A1AA] hover:text-[#FAFAFA] cursor-pointer"
                  @click="copyText(s.name, `studio:${s.id}`)"
                >
                  <Check v-if="copiedId === `studio:${s.id}`" class="h-3 w-3 text-[#22C55E]" />
                  <Copy v-else class="h-3 w-3" />
                  <span>{{ copiedId === `studio:${s.id}` ? "copied" : "copy id" }}</span>
                </button>
              </div>
              <div class="flex flex-wrap items-center gap-2 font-mono text-[12px] text-[#A1A1AA]">
                <span class="text-[#71717A]">target:</span>
                <span class="text-[#E4E4E7]">{{ s.target }}</span>
              </div>
              <p v-if="s.description" class="text-[12px] text-[#71717A]">
                {{ s.description }}
              </p>
            </div>

            <div class="flex items-center gap-2 shrink-0">
              <button
                type="button"
                role="switch"
                :aria-label="`Toggle ${s.name}`"
                :aria-checked="s.isActive"
                :class="[
                  'relative inline-flex h-5 w-9 shrink-0 items-center rounded-full ring-1 ring-inset transition-colors duration-150 focus:outline-none focus-visible:ring-2 focus-visible:ring-[#71717A] cursor-pointer',
                  s.isActive ? 'ring-[#F4F4F5] bg-[#F4F4F5]' : 'ring-[#3F3F46] bg-[#18181B]',
                ]"
                @click="toggleStudioActive(s)"
              >
                <span
                  :class="[
                    'inline-block h-3.5 w-3.5 rounded-full transition-transform duration-150',
                    s.isActive ? 'translate-x-[18px] bg-[#09090B]' : 'translate-x-[3px] bg-[#71717A]',
                  ]"
                />
              </button>

              <button
                type="button"
                class="cs-btn cs-btn-ghost h-8 px-2.5 text-[12px]"
                @click="openEditStudio(s)"
              >
                <Pencil class="h-3.5 w-3.5" />
                <span>Edit</span>
              </button>

              <button
                type="button"
                class="inline-flex h-8 w-8 items-center justify-center rounded-[6px] border border-[#27272A] text-[#71717A] hover:border-[#7F1D1D] hover:bg-[#450A0A]/40 hover:text-[#FCA5A5] cursor-pointer"
                :aria-label="`Hapus ${s.name}`"
                @click="confirmDeleteStudio = s"
              >
                <Trash2 class="h-3.5 w-3.5" />
              </button>
            </div>
          </div>

          <div
            v-if="s.systemPrompt"
            class="rounded-[6px] border border-[#27272A] bg-[#09090B] p-3 font-mono text-[11px] leading-[1.55] text-[#A1A1AA] whitespace-pre-wrap line-clamp-3"
          >
            {{ s.systemPrompt }}
          </div>
        </article>
      </div>
    </template>

    <!-- Alias Modal -->
    <AppModal
      :open="showAliasModal"
      title="Set Model Alias"
      subtitle="Arahkan nama model singkat ke target model atau combo."
      size="md"
      @close="showAliasModal = false"
    >
      <template #icon>
        <div class="flex h-9 w-9 shrink-0 items-center justify-center rounded-[6px] border border-[#27272A] bg-[#18181B] text-[#FAFAFA]">
          <Link2 class="h-4 w-4" />
        </div>
      </template>

      <form id="alias-form" class="space-y-4" @submit.prevent="submitAlias">
        <p v-if="aliasError" class="rounded-[6px] border border-[#7F1D1D] bg-[#450A0A]/40 px-3 py-2 text-[13px] text-[#FCA5A5]">
          {{ aliasError }}
        </p>

        <label class="block space-y-1.5">
          <span class="text-[12px] font-medium text-[#D4D4D8]">Alias Name *</span>
          <input
            v-model="aliasForm.alias"
            type="text"
            required
            placeholder="e.g. fast, coding-default, gpt-4"
            class="cs-input h-9 w-full px-3 font-mono text-[12px] placeholder:text-[#52525B]"
          />
        </label>

        <div class="space-y-1.5">
          <div class="flex items-center justify-between gap-2">
            <span class="text-[12px] font-medium text-[#D4D4D8]">Target Model / Combo *</span>
            <button
              type="button"
              class="cs-btn cs-btn-secondary h-7 px-2.5 text-[11px]"
              @click="targetPickerFor = 'alias'"
            >
              <Layers class="h-3 w-3" />
              <span>Pick by Provider</span>
            </button>
          </div>
          <input
            v-model="aliasForm.target"
            type="text"
            required
            placeholder="e.g. openai/gpt-4o-mini"
            class="cs-input h-9 w-full px-3 font-mono text-[12px] placeholder:text-[#52525B]"
          />
        </div>
      </form>

      <template #footer>
        <div class="flex justify-end gap-2">
          <button type="button" class="cs-btn cs-btn-ghost h-9 px-4 text-[12px]" @click="showAliasModal = false">
            Cancel
          </button>
          <button type="submit" form="alias-form" class="cs-btn cs-btn-primary h-9 px-4 text-[12px]" :disabled="savingAlias">
            {{ savingAlias ? "Saving..." : "Save Alias" }}
          </button>
        </div>
      </template>
    </AppModal>

    <!-- Studio Virtual Model Modal -->
    <AppModal
      :open="showStudioModal"
      :title="editingStudio ? `Edit Virtual Model: ${editingStudio.name}` : 'New Virtual Studio Model'"
      subtitle="Buat persona model dengan system prompt bawaan."
      size="lg"
      @close="showStudioModal = false"
    >
      <template #icon>
        <div class="flex h-9 w-9 shrink-0 items-center justify-center rounded-[6px] border border-[#27272A] bg-[#18181B] text-[#FAFAFA]">
          <Sparkles class="h-4 w-4" />
        </div>
      </template>

      <form id="studio-form" class="space-y-4" @submit.prevent="submitStudioModel">
        <p v-if="studioError" class="rounded-[6px] border border-[#7F1D1D] bg-[#450A0A]/40 px-3 py-2 text-[13px] text-[#FCA5A5]">
          {{ studioError }}
        </p>

        <div class="grid gap-3 sm:grid-cols-2">
          <label class="block space-y-1.5">
            <span class="text-[12px] font-medium text-[#D4D4D8]">Virtual Model Name *</span>
            <input
              v-model="studioForm.name"
              type="text"
              required
              placeholder="e.g. reviewer-strict"
              class="cs-input h-9 w-full px-3 font-mono text-[12px] placeholder:text-[#52525B]"
            />
          </label>

          <div class="space-y-1.5">
            <div class="flex items-center justify-between gap-2">
              <span class="text-[12px] font-medium text-[#D4D4D8]">Target Model / Combo *</span>
              <button
                type="button"
                class="cs-btn cs-btn-secondary h-7 px-2.5 text-[11px]"
                @click="targetPickerFor = 'studio'"
              >
                <Layers class="h-3 w-3" />
                <span>Pick by Provider</span>
              </button>
            </div>
            <input
              v-model="studioForm.target"
              type="text"
              required
              placeholder="e.g. anthropic/claude-sonnet-4-6"
              class="cs-input h-9 w-full px-3 font-mono text-[12px] placeholder:text-[#52525B]"
            />
          </div>
        </div>

        <label class="block space-y-1.5">
          <span class="text-[12px] font-medium text-[#D4D4D8]">Description (Optional)</span>
          <input
            v-model="studioForm.description"
            type="text"
            placeholder="Deskripsi singkat fungsi virtual model ini"
            class="cs-input h-9 w-full px-3 text-[13px] placeholder:text-[#52525B]"
          />
        </label>

        <label class="block space-y-1.5">
          <span class="text-[12px] font-medium text-[#D4D4D8]">System Prompt</span>
          <textarea
            v-model="studioForm.systemPrompt"
            rows="5"
            placeholder="You are a concise, strict code reviewer..."
            class="cs-input w-full p-3 font-mono text-[12px] placeholder:text-[#52525B]"
          />
        </label>

        <div class="flex items-center justify-between rounded-[6px] border border-[#27272A] bg-[#09090B] px-3.5 py-2.5">
          <span class="text-[12px] font-medium text-[#FAFAFA]">Active Status</span>
          <button
            type="button"
            role="switch"
            aria-label="Virtual Model Active"
            :aria-checked="studioForm.isActive"
            :class="[
              'relative inline-flex h-5 w-9 shrink-0 items-center rounded-full ring-1 ring-inset transition-colors duration-150 focus:outline-none focus-visible:ring-2 focus-visible:ring-[#71717A] cursor-pointer',
              studioForm.isActive ? 'ring-[#F4F4F5] bg-[#F4F4F5]' : 'ring-[#3F3F46] bg-[#18181B]',
            ]"
            @click="studioForm.isActive = !studioForm.isActive"
          >
            <span
              :class="[
                'inline-block h-3.5 w-3.5 rounded-full transition-transform duration-150',
                studioForm.isActive ? 'translate-x-[18px] bg-[#09090B]' : 'translate-x-[3px] bg-[#71717A]',
              ]"
            />
          </button>
        </div>
      </form>

      <template #footer>
        <div class="flex justify-end gap-2">
          <button type="button" class="cs-btn cs-btn-ghost h-9 px-4 text-[12px]" @click="showStudioModal = false">
            Cancel
          </button>
          <button type="submit" form="studio-form" class="cs-btn cs-btn-primary h-9 px-4 text-[12px]" :disabled="savingStudio">
            {{ savingStudio ? "Saving..." : "Save Virtual Model" }}
          </button>
        </div>
      </template>
    </AppModal>

    <!-- Provider-Categorized Target Model Picker Modal -->
    <ProviderModelPickerModal
      :open="targetPickerFor !== null"
      mode="single"
      title="Select Target Model or Combo"
      subtitle="Hanya menampilkan model dari provider aktif/terkoneksi, free provider, atau routing combo."
      :model-value="targetPickerFor === 'alias' ? aliasForm.target : studioForm.target"
      :include-combos="true"
      :models="availableTargetModels"
      :combos="combos"
      :custom-validator="validateTargetInput"
      :z-index="70"
      @update:open="(val) => { if (!val) targetPickerFor = null; }"
      @select="(val) => {
        if (targetPickerFor === 'alias') aliasForm.target = val;
        else if (targetPickerFor === 'studio') studioForm.target = val;
      }"
    />

    <!-- Delete Studio Confirmation Modal -->
    <AppModal
      :open="confirmDeleteStudio !== null"
      title="Hapus Virtual Model?"
      :subtitle="confirmDeleteStudio?.name"
      size="sm"
      tone="danger"
      @close="confirmDeleteStudio = null"
    >
      <template #icon>
        <div class="flex h-9 w-9 shrink-0 items-center justify-center rounded-[6px] border border-[#7F1D1D] bg-[#450A0A]/40 text-[#FCA5A5]">
          <AlertTriangle class="h-4 w-4" />
        </div>
      </template>

      <p class="text-[13px] text-[#D4D4D8]">
        Virtual model <strong>{{ confirmDeleteStudio?.name }}</strong> akan dihapus permanen.
      </p>

      <template #footer>
        <div class="flex justify-end gap-2">
          <button type="button" class="cs-btn cs-btn-ghost h-9 px-4 text-[12px]" @click="confirmDeleteStudio = null">
            Cancel
          </button>
          <button
            type="button"
            class="cs-btn h-9 border border-[#991B1B] bg-[#DC2626] px-4 text-[12px] text-white hover:bg-[#B91C1C]"
            :disabled="deletingStudio"
            @click="deleteStudioModel"
          >
            {{ deletingStudio ? "Deleting..." : "Delete" }}
          </button>
        </div>
      </template>
    </AppModal>
  </div>
</template>
