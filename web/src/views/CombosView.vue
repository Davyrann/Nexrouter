<script setup lang="ts">
import { computed, onMounted, reactive, ref } from "vue";
import { useRouter } from "vue-router";
import {
  AlertTriangle,
  ArrowRight,
  Check,
  ChevronDown,
  ChevronUp,
  Copy,
  GitBranch,
  Layers,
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
  type GatewaySettings,
  type ModelCatalogDTO,
  type ProviderConnectionDTO,
  type ProviderNodeDTO,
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

type StrategyTab = "all" | "fallback" | "round-robin" | "expiry-first" | "fusion";

const KIND_OPTIONS: SelectOption[] = [
  { value: "llm", label: "LLM (Chat / Reasoning)" },
  { value: "embedding", label: "Embedding" },
];

const STRATEGY_OPTIONS: SelectOption[] = [
  {
    value: "fallback",
    label: "Fallback (Priority Order)",
    description: "Try models sequentially from top to bottom on failure",
  },
  {
    value: "round-robin",
    label: "Round-Robin",
    description: "Rotate starting model every N requests (sticky limit)",
  },
  {
    value: "expiry-first",
    label: "Expiry-First (Health Ranked)",
    description: "Prefer healthy non-cooling providers before fallback",
  },
  {
    value: "fusion",
    label: "Fusion (Panel + Judge)",
    description: "Fan out to panel models in parallel and synthesize via judge",
  },
];

const router = useRouter();
const combos = ref<ComboDTO[]>([]);
const catalogModels = ref<ModelCatalogDTO[]>([]);
const connections = ref<ProviderConnectionDTO[]>([]);
const catalogProviders = ref<CatalogProviderDTO[]>([]);
const providerNodes = ref<ProviderNodeDTO[]>([]);
const settings = ref<GatewaySettings | null>(null);
const loading = ref(true);
const loadError = ref<string | null>(null);
const actionFeedback = ref<{ type: "success" | "error"; text: string } | null>(null);

const searchQuery = ref("");
const strategyTab = ref<StrategyTab>("all");
const copiedId = ref<string | null>(null);

// Modal state
const showModal = ref(false);
const editingCombo = ref<ComboDTO | null>(null);
const saving = ref(false);
const formError = ref<string | null>(null);
const manualModelInput = ref("");
const pickerMode = ref<"chain" | "judge" | null>(null);

const form = reactive({
  name: "",
  kind: "llm",
  strategy: "fallback",
  models: [] as string[],
  judgeModel: "",
  stickyLimit: 1,
  contextWindow: 0,
  capabilityAutoSwitch: true,
});

const confirmDeleteCombo = ref<ComboDTO | null>(null);
const deleting = ref(false);

async function refreshAll(silent: boolean) {
  if (!silent) {
    loading.value = true;
    loadError.value = null;
  }
  try {
    const [combosRes, modelsRes, settingsRes, providersRes, nodesRes] = await Promise.all([
      apiFetch<{ combos?: ComboDTO[] }>("/api/combos"),
      apiFetch<{ models?: ModelCatalogDTO[] }>("/api/models"),
      apiFetch<{ settings: GatewaySettings }>("/api/settings"),
      apiFetch<{ connections?: ProviderConnectionDTO[]; catalog?: CatalogProviderDTO[] }>("/api/providers"),
      apiFetch<{ nodes?: ProviderNodeDTO[] }>("/api/provider-nodes"),
    ]);
    combos.value = combosRes.combos ?? [];
    catalogModels.value = (modelsRes.models ?? []).filter((m) => !m.disabled);
    settings.value = settingsRes.settings;
    connections.value = providersRes.connections ?? [];
    catalogProviders.value = providersRes.catalog ?? [];
    providerNodes.value = nodesRes.nodes ?? [];
    loadError.value = null;
  } catch (err) {
    if (!silent) {
      loadError.value = err instanceof Error ? err.message : "Gagal memuat daftar combos";
    }
  } finally {
    if (!silent) {
      loading.value = false;
    }
  }
}

onMounted(() => refreshAll(false));
useLiveTopics(["combos", "models", "providers", "settings", "reconnect"], () => {
  void refreshAll(true);
});

const readyInfo = computed(() =>
  buildReadyProviderInfo({
    connections: connections.value,
    catalogProviders: catalogProviders.value,
    providerNodes: providerNodes.value,
  }),
);

const connectableCatalogModels = computed<ModelCatalogDTO[]>(() =>
  filterAvailableModels({
    models: catalogModels.value,
    connections: connections.value,
    catalogProviders: catalogProviders.value,
    providerNodes: providerNodes.value,
  }),
);

const connectableProviderCount = computed(() => readyInfo.value.readyKeys.size);

function validateComboModelInput(raw: string): string | null {
  return validateModelTarget({
    target: raw,
    availableModels: connectableCatalogModels.value,
    readyKeys: readyInfo.value.readyKeys,
    aliasToId: readyInfo.value.aliasToId,
  });
}

function goToProvidersPage() {
  pickerMode.value = null;
  showModal.value = false;
  void router.push("/providers");
}

const strategyCounts = computed(() => {
  const counts = {
    all: combos.value.length,
    fallback: 0,
    "round-robin": 0,
    "expiry-first": 0,
    fusion: 0,
  };
  for (const c of combos.value) {
    const st = (c.strategy || "fallback") as keyof typeof counts;
    if (st in counts && st !== "all") {
      counts[st]++;
    }
  }
  return counts;
});

const filteredCombos = computed(() => {
  const q = searchQuery.value.trim().toLowerCase();
  return combos.value.filter((c) => {
    if (strategyTab.value !== "all" && (c.strategy || "fallback") !== strategyTab.value) {
      return false;
    }
    if (!q) return true;
    return (
      c.name.toLowerCase().includes(q) ||
      (c.strategy || "").toLowerCase().includes(q) ||
      (c.judgeModel || "").toLowerCase().includes(q) ||
      (c.models || []).some((m) => m.toLowerCase().includes(q))
    );
  });
});

function strategyLabel(strategy: string): string {
  if (strategy === "round-robin") return "round-robin";
  if (strategy === "expiry-first") return "expiry-first";
  if (strategy === "fusion") return "fusion";
  return "fallback";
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

function openCreateModal() {
  editingCombo.value = null;
  formError.value = null;
  manualModelInput.value = "";
  form.name = "";
  form.kind = "llm";
  form.strategy = settings.value?.comboStrategy || "fallback";
  form.models = [];
  form.judgeModel = "";
  form.stickyLimit = settings.value?.comboStickyRoundRobinLimit || 1;
  form.contextWindow = 0;
  form.capabilityAutoSwitch = true;
  showModal.value = true;
}

function openEditModal(combo: ComboDTO) {
  editingCombo.value = combo;
  formError.value = null;
  manualModelInput.value = "";
  form.name = combo.name;
  form.kind = combo.kind || "llm";
  form.strategy = combo.strategy || "fallback";
  form.models = [...(combo.models || [])];
  form.judgeModel = combo.judgeModel || "";
  form.stickyLimit = combo.stickyLimit > 0 ? combo.stickyLimit : 1;
  form.contextWindow = combo.contextWindow || 0;
  form.capabilityAutoSwitch = Boolean(combo.capabilityAutoSwitch);
  showModal.value = true;
}

function cloneCombo(combo: ComboDTO) {
  editingCombo.value = null;
  formError.value = null;
  manualModelInput.value = "";
  form.name = `${combo.name}-copy`;
  form.kind = combo.kind || "llm";
  form.strategy = combo.strategy || "fallback";
  form.models = [...(combo.models || [])];
  form.judgeModel = combo.judgeModel || "";
  form.stickyLimit = combo.stickyLimit > 0 ? combo.stickyLimit : 1;
  form.contextWindow = combo.contextWindow || 0;
  form.capabilityAutoSwitch = Boolean(combo.capabilityAutoSwitch);
  showModal.value = true;
}

function addModelToChain(modelId: string) {
  const clean = modelId.trim();
  if (!clean) return;
  if (!form.models.includes(clean)) {
    form.models.push(clean);
  }
}

function addManualModel() {
  const clean = manualModelInput.value.trim();
  if (!clean) return;
  const err = validateComboModelInput(clean);
  if (err) {
    formError.value = err;
    return;
  }
  formError.value = null;
  addModelToChain(clean);
  manualModelInput.value = "";
}

function moveModel(index: number, delta: -1 | 1) {
  const target = index + delta;
  if (target < 0 || target >= form.models.length) return;
  const next = [...form.models];
  const [item] = next.splice(index, 1);
  next.splice(target, 0, item);
  form.models = next;
}

function removeModel(index: number) {
  form.models = form.models.filter((_, i) => i !== index);
}

async function submitCombo() {
  if (!form.name.trim()) {
    formError.value = "Nama combo wajib diisi.";
    return;
  }
  if (form.models.length === 0) {
    formError.value = "Tambahkan minimal 1 model ke routing chain.";
    return;
  }

  for (const m of form.models) {
    const err = validateComboModelInput(m);
    if (err) {
      formError.value = err;
      return;
    }
  }
  if (form.strategy === "fusion" && form.judgeModel.trim()) {
    const judgeErr = validateComboModelInput(form.judgeModel.trim());
    if (judgeErr) {
      formError.value = `Fusion Judge Model: ${judgeErr}`;
      return;
    }
  }

  saving.value = true;
  formError.value = null;
  actionFeedback.value = null;

  const payload = {
    name: form.name.trim(),
    kind: form.kind || "llm",
    strategy: form.strategy || "fallback",
    models: form.models,
    judgeModel: form.strategy === "fusion" ? form.judgeModel.trim() : "",
    stickyLimit: Math.max(1, Number(form.stickyLimit) || 1),
    contextWindow: Math.max(0, Number(form.contextWindow) || 0),
    capabilityAutoSwitch: form.capabilityAutoSwitch,
  };

  try {
    if (editingCombo.value) {
      await apiFetch(`/api/combos/${encodeURIComponent(editingCombo.value.id)}`, {
        method: "PUT",
        body: JSON.stringify(payload),
      });
      actionFeedback.value = { type: "success", text: `Combo "${payload.name}" diperbarui.` };
    } else {
      await apiFetch("/api/combos", {
        method: "POST",
        body: JSON.stringify(payload),
      });
      actionFeedback.value = { type: "success", text: `Combo "${payload.name}" berhasil dibuat.` };
    }
    showModal.value = false;
    await refreshAll(true);
  } catch (err) {
    formError.value = err instanceof Error ? err.message : "Gagal menyimpan combo";
  } finally {
    saving.value = false;
  }
}

async function deleteCombo() {
  if (!confirmDeleteCombo.value) return;
  deleting.value = true;
  actionFeedback.value = null;
  try {
    const targetName = confirmDeleteCombo.value.name;
    await apiFetch(`/api/combos/${encodeURIComponent(confirmDeleteCombo.value.id)}`, {
      method: "DELETE",
    });
    confirmDeleteCombo.value = null;
    actionFeedback.value = { type: "success", text: `Combo "${targetName}" dihapus.` };
    await refreshAll(true);
  } catch (err) {
    actionFeedback.value = {
      type: "error",
      text: err instanceof Error ? err.message : "Gagal menghapus combo",
    };
  } finally {
    deleting.value = false;
  }
}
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
            placeholder="Search combos by name, strategy, or member model..."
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

        <div class="flex flex-wrap items-center gap-2.5">
          <span class="hidden sm:inline-flex h-8 items-center gap-1.5 rounded-[5px] border border-[#27272A] bg-[#09090B] px-2.5 font-mono text-[11px] text-[#71717A]">
            <span>default:</span>
            <span class="text-[#D4D4D8]">{{ settings?.comboStrategy || "fallback" }}</span>
          </span>

          <button
            type="button"
            class="cs-btn cs-btn-primary h-9 px-3.5 text-[12px]"
            @click="openCreateModal"
          >
            <Plus class="h-3.5 w-3.5" />
            <span>Create Combo</span>
          </button>
        </div>
      </div>

      <!-- Strategy Segmented Tabs -->
      <div class="flex items-center gap-2 overflow-x-auto border-t border-[#1E1E22] pt-3.5 pb-1 text-[12px]">
        <button
          v-for="tab in (['all', 'fallback', 'round-robin', 'expiry-first', 'fusion'] as const)"
          :key="tab"
          type="button"
          :class="[
            'inline-flex h-8 shrink-0 items-center gap-2 rounded-[6px] border px-3 font-medium whitespace-nowrap transition-colors cursor-pointer',
            strategyTab === tab
              ? 'border-[#F4F4F5] bg-[#F4F4F5] text-[#09090B] font-semibold'
              : 'border-[#27272A] bg-[#09090B] text-[#A1A1AA] hover:border-[#3F3F46] hover:text-[#FAFAFA]',
          ]"
          @click="strategyTab = tab"
        >
          <Sparkles v-if="tab === 'fusion'" class="h-3.5 w-3.5" />
          <GitBranch v-else class="h-3.5 w-3.5" />
          <span>{{ tab === "all" ? "All Combos" : tab }}</span>
          <span class="font-mono text-[11px] opacity-75 tabular-nums">({{ strategyCounts[tab] }})</span>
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

    <!-- Loading / Error / Empty -->
    <div v-if="loading" class="rounded-[8px] border border-[#27272A] bg-[#111114] p-6 font-mono text-[12px] text-[#71717A]">
      Memuat daftar routing combos...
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

    <div
      v-else-if="combos.length === 0"
      class="rounded-[8px] border border-dashed border-[#27272A] bg-[#111114] px-6 py-12 text-center space-y-3"
    >
      <GitBranch class="mx-auto h-6 w-6 text-[#71717A]" />
      <div class="space-y-1">
        <div class="text-[14px] font-medium text-[#FAFAFA]">Belum ada routing combo</div>
        <p class="mx-auto max-w-md text-[12px] text-[#71717A]">
          Gabungkan beberapa model dari berbagai provider ke satu nama model virtual dengan fallback otomatis, round-robin, expiry-first, atau fusion panel.
        </p>
      </div>
      <div class="pt-1">
        <button type="button" class="cs-btn cs-btn-primary h-9 px-4 text-[12px]" @click="openCreateModal">
          <Plus class="h-3.5 w-3.5" />
          <span>Create First Combo</span>
        </button>
      </div>
    </div>

    <div
      v-else-if="filteredCombos.length === 0"
      class="rounded-[8px] border border-[#27272A] bg-[#111114] px-5 py-8 text-center font-mono text-[12px] text-[#71717A]"
    >
      Tidak ada combo yang cocok dengan filter saat ini.
    </div>

    <!-- Combos Stack -->
    <div v-else class="space-y-3">
      <article
        v-for="combo in filteredCombos"
        :key="combo.id"
        class="rounded-[8px] border border-[#27272A] bg-[#111114] p-4 sm:p-5 space-y-3.5"
      >
        <!-- Header Row -->
        <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-3">
          <div class="min-w-0 space-y-1.5">
            <div class="flex flex-wrap items-center gap-2">
              <span class="h-1.5 w-1.5 rounded-full bg-[#22C55E]" />
              <h2 class="font-mono text-[15px] font-semibold text-[#FAFAFA] truncate">
                {{ combo.name }}
              </h2>
              <button
                type="button"
                class="inline-flex h-6 items-center gap-1 rounded-[4px] border border-[#27272A] bg-[#09090B] px-2 font-mono text-[10px] text-[#A1A1AA] hover:border-[#3F3F46] hover:text-[#FAFAFA] cursor-pointer"
                title="Copy combo model name"
                @click="copyText(combo.name, `name:${combo.id}`)"
              >
                <Check v-if="copiedId === `name:${combo.id}`" class="h-3 w-3 text-[#22C55E]" />
                <Copy v-else class="h-3 w-3" />
                <span>{{ copiedId === `name:${combo.id}` ? "copied" : "copy id" }}</span>
              </button>
            </div>

            <div class="flex flex-wrap items-center gap-1.5 font-mono text-[11px]">
              <span class="rounded-[4px] border border-[#27272A] bg-[#18181B] px-2 py-0.5 text-[#E4E4E7]">
                strategy: {{ strategyLabel(combo.strategy) }}
              </span>
              <span class="rounded-[4px] border border-[#27272A] bg-[#09090B] px-2 py-0.5 text-[#A1A1AA]">
                kind: {{ combo.kind || "llm" }}
              </span>
              <span class="rounded-[4px] border border-[#27272A] bg-[#09090B] px-2 py-0.5 text-[#A1A1AA] tabular-nums">
                members: {{ combo.models?.length || 0 }}
              </span>
              <span
                v-if="combo.strategy === 'round-robin'"
                class="rounded-[4px] border border-[#27272A] bg-[#09090B] px-2 py-0.5 text-[#A1A1AA] tabular-nums"
              >
                sticky: {{ combo.stickyLimit || 1 }}
              </span>
              <span
                v-if="combo.contextWindow > 0"
                class="rounded-[4px] border border-[#27272A] bg-[#09090B] px-2 py-0.5 text-[#A1A1AA] tabular-nums"
              >
                ctx: {{ combo.contextWindow.toLocaleString() }}
              </span>
              <span class="rounded-[4px] border border-[#27272A] bg-[#09090B] px-2 py-0.5 text-[#A1A1AA]">
                cap-switch: {{ combo.capabilityAutoSwitch ? "on" : "off" }}
              </span>
            </div>
          </div>

          <div class="flex items-center gap-1.5 shrink-0">
            <button
              type="button"
              class="cs-btn cs-btn-ghost h-8 px-2.5 text-[12px]"
              @click="cloneCombo(combo)"
            >
              <Layers class="h-3.5 w-3.5 text-[#A1A1AA]" />
              <span>Clone</span>
            </button>
            <button
              type="button"
              class="cs-btn cs-btn-ghost h-8 px-2.5 text-[12px]"
              @click="openEditModal(combo)"
            >
              <Pencil class="h-3.5 w-3.5 text-[#A1A1AA]" />
              <span>Edit</span>
            </button>
            <button
              type="button"
              class="inline-flex h-8 w-8 items-center justify-center rounded-[6px] border border-[#27272A] text-[#71717A] hover:border-[#7F1D1D] hover:bg-[#450A0A]/40 hover:text-[#FCA5A5] cursor-pointer transition-colors"
              :aria-label="`Hapus ${combo.name}`"
              title="Delete combo"
              @click="confirmDeleteCombo = combo"
            >
              <Trash2 class="h-3.5 w-3.5" />
            </button>
          </div>
        </div>

        <!-- Routing Pipeline View -->
        <div class="rounded-[6px] border border-[#27272A] bg-[#09090B] p-3 space-y-2">
          <div class="flex items-center justify-between font-mono text-[10px] uppercase tracking-[0.06em] text-[#71717A]">
            <span>{{ combo.strategy === "fusion" ? "parallel panel" : "routing sequence" }}</span>
            <span v-if="combo.strategy === 'fusion'">
              judge: <strong class="text-[#D4D4D8]">{{ combo.judgeModel || combo.models?.[0] || "-" }}</strong>
            </span>
          </div>

          <div v-if="!combo.models?.length" class="font-mono text-[12px] text-[#71717A]">
            (no models configured)
          </div>

          <div v-else class="flex flex-wrap items-center gap-1.5">
            <template v-for="(m, idx) in combo.models" :key="`${combo.id}-${idx}-${m}`">
              <button
                type="button"
                class="inline-flex items-center gap-1.5 rounded-[5px] border border-[#27272A] bg-[#111114] px-2.5 py-1 font-mono text-[12px] text-[#E4E4E7] hover:border-[#3F3F46] hover:text-[#FAFAFA] cursor-pointer transition-colors"
                :title="`Copy ${m}`"
                @click="copyText(m, `member:${combo.id}:${idx}`)"
              >
                <span class="text-[#71717A] tabular-nums">{{ idx + 1 }}.</span>
                <span>{{ m }}</span>
                <Check v-if="copiedId === `member:${combo.id}:${idx}`" class="h-3 w-3 text-[#22C55E]" />
              </button>
              <ArrowRight
                v-if="combo.strategy !== 'fusion' && idx < combo.models.length - 1"
                class="h-3.5 w-3.5 text-[#52525B] shrink-0"
              />
            </template>
          </div>
        </div>
      </article>
    </div>

    <!-- Create / Edit Combo Modal -->
    <AppModal
      :open="showModal"
      :title="editingCombo ? `Edit Combo: ${editingCombo.name}` : 'Create Routing Combo'"
      subtitle="Definisikan virtual model name yang merutekan request ke beberapa model."
      size="lg"
      @close="showModal = false"
    >
      <template #icon>
        <div class="flex h-9 w-9 shrink-0 items-center justify-center rounded-[6px] border border-[#27272A] bg-[#18181B] text-[#FAFAFA]">
          <GitBranch class="h-4 w-4" />
        </div>
      </template>

      <form id="combo-form" class="space-y-4" @submit.prevent="submitCombo">
        <p v-if="formError" class="rounded-[6px] border border-[#7F1D1D] bg-[#450A0A]/40 px-3 py-2 text-[13px] text-[#FCA5A5]">
          {{ formError }}
        </p>

        <!-- Identity & Strategy -->
        <div class="rounded-[8px] border border-[#27272A] bg-[#09090B] p-4 space-y-3.5">
          <div class="grid gap-3 sm:grid-cols-3">
            <label class="sm:col-span-2 block space-y-1.5">
              <span class="text-[12px] font-medium text-[#D4D4D8]">Combo Name (Model ID) *</span>
              <input
                v-model="form.name"
                type="text"
                required
                placeholder="e.g. coding-smart, fast-fallback"
                class="cs-input h-9 w-full px-3 font-mono text-[13px] placeholder:text-[#52525B]"
              />
            </label>

            <div class="space-y-1.5">
              <span class="block text-[12px] font-medium text-[#D4D4D8]">Kind</span>
              <AppSelect
                v-model="form.kind"
                :options="KIND_OPTIONS"
                aria-label="Combo Kind"
                full-width
                surface="elevated"
              />
            </div>
          </div>

          <div class="grid gap-3 sm:grid-cols-2">
            <div class="space-y-1.5">
              <span class="block text-[12px] font-medium text-[#D4D4D8]">Routing Strategy</span>
              <AppSelect
                v-model="form.strategy"
                :options="STRATEGY_OPTIONS"
                aria-label="Routing Strategy"
                full-width
                surface="elevated"
              />
            </div>

            <label
              v-if="form.strategy === 'round-robin'"
              class="block space-y-1.5"
            >
              <span class="text-[12px] font-medium text-[#D4D4D8]">Sticky Limit (requests per turn)</span>
              <input
                v-model.number="form.stickyLimit"
                type="number"
                min="1"
                class="cs-input h-9 w-full px-3 font-mono text-[13px]"
              />
            </label>

            <div
              v-else-if="form.strategy === 'fusion'"
              class="space-y-1.5"
            >
              <span class="block text-[12px] font-medium text-[#D4D4D8]">Fusion Judge Model</span>
              <div class="flex gap-2">
                <input
                  v-model="form.judgeModel"
                  type="text"
                  placeholder="Auto (First panel model)"
                  class="cs-input h-9 flex-1 px-3 font-mono text-[12px] placeholder:text-[#52525B]"
                />
                <button
                  type="button"
                  class="cs-btn cs-btn-secondary h-9 px-3 text-[12px] shrink-0"
                  @click="pickerMode = 'judge'"
                >
                  <Layers class="h-3.5 w-3.5" />
                  <span>Browse</span>
                </button>
              </div>
            </div>

            <label v-else class="block space-y-1.5">
              <span class="text-[12px] font-medium text-[#D4D4D8]">Context Window Hint (0 = auto)</span>
              <input
                v-model.number="form.contextWindow"
                type="number"
                min="0"
                placeholder="0"
                class="cs-input h-9 w-full px-3 font-mono text-[13px]"
              />
            </label>
          </div>

          <div class="flex items-center justify-between gap-3 border-t border-[#1E1E22] pt-3">
            <div class="min-w-0">
              <div class="text-[12px] font-medium text-[#FAFAFA]">Capability Auto-Switch</div>
              <div class="text-[11px] text-[#71717A]">
                Otomatis melewati model yang tidak mendukung vision/tools/reasoning jika request membutuhkannya.
              </div>
            </div>
            <button
              type="button"
              role="switch"
              aria-label="Capability Auto-Switch"
              :aria-checked="form.capabilityAutoSwitch"
              :class="[
                'relative inline-flex h-5 w-9 shrink-0 items-center rounded-full ring-1 ring-inset transition-colors duration-150 focus:outline-none focus-visible:ring-2 focus-visible:ring-[#71717A] cursor-pointer',
                form.capabilityAutoSwitch ? 'ring-[#F4F4F5] bg-[#F4F4F5]' : 'ring-[#3F3F46] bg-[#18181B]',
              ]"
              @click="form.capabilityAutoSwitch = !form.capabilityAutoSwitch"
            >
              <span
                :class="[
                  'inline-block h-3.5 w-3.5 rounded-full transition-transform duration-150',
                  form.capabilityAutoSwitch ? 'translate-x-[18px] bg-[#09090B]' : 'translate-x-[3px] bg-[#71717A]',
                ]"
              />
            </button>
          </div>
        </div>

        <!-- Ordered Chain Builder -->
        <div class="rounded-[8px] border border-[#27272A] bg-[#09090B] p-4 space-y-3">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <div>
              <span class="font-mono text-[11px] font-semibold uppercase tracking-[0.06em] text-[#D4D4D8]">
                model chain ({{ form.models.length }})
              </span>
              <span class="ml-2 font-mono text-[11px] text-[#71717A]">
                {{ form.strategy === "fusion" ? "parallel panel" : "top -> bottom" }}
              </span>
              <span
                class="ml-2 inline-flex items-center gap-1 rounded-[4px] border border-[#27272A] bg-[#111114] px-1.5 py-0.5 font-mono text-[10px] text-[#A1A1AA] tabular-nums"
              >
                <span
                  :class="[
                    'h-1.5 w-1.5 rounded-full',
                    connectableProviderCount > 0 ? 'bg-[#22C55E]' : 'bg-[#71717A]',
                  ]"
                />
                {{ connectableProviderCount }} provider siap
              </span>
            </div>

            <button
              type="button"
              class="cs-btn cs-btn-secondary h-8 px-3 text-[12px]"
              @click="pickerMode = 'chain'"
            >
              <Layers class="h-3.5 w-3.5" />
              <span>Pick Models by Provider</span>
            </button>
          </div>

          <div
            v-if="connectableCatalogModels.length === 0"
            class="flex flex-wrap items-center justify-between gap-2 rounded-[6px] border border-[#27272A] bg-[#111114] px-3 py-2.5 text-[12px]"
          >
            <span class="text-[#A1A1AA]">
              Hanya model dari provider yang sudah di-setup &amp; aktif terkoneksi yang dapat dipilih.
            </span>
            <button
              type="button"
              class="cs-btn cs-btn-ghost h-7 px-2.5 text-[11px]"
              @click="goToProvidersPage"
            >
              <span>Setup Provider</span>
              <ArrowRight class="h-3 w-3" />
            </button>
          </div>

          <!-- Selected Chain Items -->
          <div
            v-if="form.models.length === 0"
            class="rounded-[6px] border border-dashed border-[#27272A] bg-[#111114] px-3 py-5 text-center space-y-2"
          >
            <p class="font-mono text-[12px] text-[#71717A]">
              {{
                connectableCatalogModels.length === 0
                  ? "Belum ada provider aktif yang terhubung. Setup provider dulu untuk memilih model."
                  : "Belum ada model di chain."
              }}
            </p>
            <button
              type="button"
              class="cs-btn cs-btn-ghost h-8 px-3 text-[12px]"
              @click="connectableCatalogModels.length === 0 ? goToProvidersPage() : (pickerMode = 'chain')"
            >
              <Plus v-if="connectableCatalogModels.length > 0" class="h-3.5 w-3.5" />
              <ArrowRight v-else class="h-3.5 w-3.5" />
              <span>{{ connectableCatalogModels.length === 0 ? "Buka Halaman Providers" : "Pilih Model per Provider" }}</span>
            </button>
          </div>

          <ul v-else class="divide-y divide-[#1E1E22] rounded-[6px] border border-[#27272A] bg-[#111114]">
            <li
              v-for="(m, idx) in form.models"
              :key="`${m}-${idx}`"
              class="flex items-center justify-between gap-2 px-3 py-2"
            >
              <div class="flex items-center gap-2.5 min-w-0">
                <span class="font-mono text-[11px] text-[#71717A] w-5 shrink-0 tabular-nums">{{ idx + 1 }}.</span>
                <code class="truncate font-mono text-[12px] text-[#FAFAFA]">{{ m }}</code>
              </div>

              <div class="flex items-center gap-1 shrink-0">
                <button
                  type="button"
                  class="inline-flex h-7 w-7 items-center justify-center rounded-[4px] text-[#71717A] hover:bg-[#18181B] hover:text-[#FAFAFA] disabled:opacity-30 cursor-pointer"
                  :disabled="idx === 0"
                  aria-label="Naikkan urutan"
                  @click="moveModel(idx, -1)"
                >
                  <ChevronUp class="h-3.5 w-3.5" />
                </button>
                <button
                  type="button"
                  class="inline-flex h-7 w-7 items-center justify-center rounded-[4px] text-[#71717A] hover:bg-[#18181B] hover:text-[#FAFAFA] disabled:opacity-30 cursor-pointer"
                  :disabled="idx === form.models.length - 1"
                  aria-label="Turunkan urutan"
                  @click="moveModel(idx, 1)"
                >
                  <ChevronDown class="h-3.5 w-3.5" />
                </button>
                <button
                  type="button"
                  class="inline-flex h-7 w-7 items-center justify-center rounded-[4px] text-[#71717A] hover:bg-[#450A0A]/40 hover:text-[#FCA5A5] cursor-pointer"
                  aria-label="Hapus model"
                  @click="removeModel(idx)"
                >
                  <X class="h-3.5 w-3.5" />
                </button>
              </div>
            </li>
          </ul>

          <!-- Manual Input -->
          <div class="flex gap-2 pt-1">
            <input
              v-model="manualModelInput"
              type="text"
              placeholder="Atau ketik manual: provider/model"
              class="cs-input h-9 flex-1 px-3 font-mono text-[12px] placeholder:text-[#52525B]"
              @keydown.enter.prevent="addManualModel"
            />
            <button
              type="button"
              class="cs-btn cs-btn-ghost h-9 px-3 text-[12px]"
              :disabled="!manualModelInput.trim()"
              @click="addManualModel"
            >
              <Plus class="h-3.5 w-3.5" />
              <span>Add</span>
            </button>
          </div>
        </div>
      </form>

      <template #footer>
        <div class="flex items-center justify-end gap-2.5">
          <button type="button" class="cs-btn cs-btn-ghost h-9 px-4 text-[12px]" @click="showModal = false">
            Cancel
          </button>
          <button type="submit" form="combo-form" class="cs-btn cs-btn-primary h-9 px-5 text-[12px]" :disabled="saving">
            {{ saving ? "Saving..." : editingCombo ? "Save Changes" : "Create Combo" }}
          </button>
        </div>
      </template>
    </AppModal>

    <!-- Provider-Categorized Model Picker Modal -->
    <ProviderModelPickerModal
      :open="pickerMode !== null"
      :mode="pickerMode === 'judge' ? 'single' : 'multi'"
      :title="pickerMode === 'judge' ? 'Select Fusion Judge Model' : 'Pick Models by Provider'"
      :subtitle="pickerMode === 'judge' ? 'Pilih model hakim dari provider terkoneksi atau free provider.' : 'Menampilkan model dari provider yang sudah di-setup & terkoneksi atau free provider.'"
      :model-value="form.judgeModel"
      :selected="form.models"
      :models="connectableCatalogModels"
      :custom-validator="validateComboModelInput"
      empty-title="Belum ada provider aktif / free yang tersedia"
      empty-description="Tambahkan dan aktifkan API key, OAuth, atau custom node di halaman Providers terlebih dahulu."
      empty-action-label="Setup Provider di Providers"
      :z-index="70"
      @empty-action="goToProvidersPage"
      @update:open="(val) => { if (!val) pickerMode = null; }"
      @update:model-value="(val) => { form.judgeModel = val; }"
      @update:selected="(list) => { form.models = list; }"
    />

    <!-- Delete Confirmation Modal -->
    <AppModal
      :open="confirmDeleteCombo !== null"
      title="Hapus Combo?"
      :subtitle="confirmDeleteCombo?.name"
      size="sm"
      tone="danger"
      @close="confirmDeleteCombo = null"
    >
      <template #icon>
        <div class="flex h-9 w-9 shrink-0 items-center justify-center rounded-[6px] border border-[#7F1D1D] bg-[#450A0A]/40 text-[#FCA5A5]">
          <AlertTriangle class="h-4 w-4" />
        </div>
      </template>

      <p class="text-[13px] text-[#D4D4D8]">
        Combo <strong>{{ confirmDeleteCombo?.name }}</strong> akan dihapus permanen. Request yang memakai nama combo ini tidak lagi dapat dirutekan.
      </p>

      <template #footer>
        <div class="flex justify-end gap-2">
          <button type="button" class="cs-btn cs-btn-ghost h-9 px-4 text-[12px]" @click="confirmDeleteCombo = null">
            Cancel
          </button>
          <button
            type="button"
            class="cs-btn h-9 border border-[#991B1B] bg-[#DC2626] px-4 text-[12px] text-white hover:bg-[#B91C1C]"
            :disabled="deleting"
            @click="deleteCombo"
          >
            {{ deleting ? "Deleting..." : "Delete" }}
          </button>
        </div>
      </template>
    </AppModal>
  </div>
</template>
