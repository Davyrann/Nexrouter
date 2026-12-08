<script setup lang="ts">
import { computed, ref, watch } from "vue";
import { Check, GitBranch, Layers, Plus, Search, X } from "@lucide/vue";
import {
  apiFetch,
  type CatalogProviderDTO,
  type ComboDTO,
  type ModelCatalogDTO,
  type ProviderConnectionDTO,
  type ProviderNodeDTO,
} from "@/lib/api";
import { filterAvailableModels } from "@/lib/modelAvailability";
import { XROUTER_PROVIDERS } from "@/data/xrouterProviders";
import AppModal from "@/components/AppModal.vue";
import ProviderIcon from "@/components/provider/ProviderIcon.vue";

interface ProviderBucket {
  id: string;
  name: string;
  textIcon: string;
  models: ModelCatalogDTO[];
  isComboBucket?: boolean;
}

const props = withDefaults(
  defineProps<{
    open: boolean;
    mode?: "single" | "multi";
    title?: string;
    subtitle?: string;
    modelValue?: string;
    selected?: string[];
    includeCombos?: boolean;
    zIndex?: number;
    models?: ModelCatalogDTO[];
    combos?: ComboDTO[];
    emptyTitle?: string;
    emptyDescription?: string;
    emptyActionLabel?: string;
    customValidator?: (value: string) => string | null;
  }>(),
  {
    mode: "single",
    title: "Select Model",
    subtitle: "Pilih model berdasarkan kategori provider atau cari langsung.",
    modelValue: "",
    selected: () => [],
    includeCombos: false,
    zIndex: 70,
    models: undefined,
    combos: undefined,
    emptyTitle: "Tidak ada model tersedia",
    emptyDescription: "Coba ubah kata kunci pencarian atau periksa konfigurasi provider.",
    emptyActionLabel: "",
    customValidator: undefined,
  },
);

const emit = defineEmits<{
  "update:open": [value: boolean];
  "update:modelValue": [value: string];
  "update:selected": [value: string[]];
  select: [value: string];
  "empty-action": [];
}>();

const fetchedModels = ref<ModelCatalogDTO[]>([]);
const fetchedCombos = ref<ComboDTO[]>([]);
const loading = ref(false);
const loadError = ref<string | null>(null);

const searchQuery = ref("");
const activeProviderId = ref<string>("__all__");
const draftSelected = ref<string[]>([]);
const customInput = ref("");
const customError = ref<string | null>(null);

const providerMetaById = computed(() => {
  const map = new Map<string, { name: string; textIcon: string; priority: number }>();
  for (const p of XROUTER_PROVIDERS) {
    map.set(p.id, { name: p.name, textIcon: p.textIcon, priority: p.priority });
  }
  return map;
});

const sourceModels = computed(() => {
  const list = props.models !== undefined ? props.models : fetchedModels.value;
  return list.filter((m) => !m.disabled);
});

const sourceCombos = computed(() => {
  if (!props.includeCombos) return [];
  return props.combos !== undefined ? props.combos : fetchedCombos.value;
});

async function ensureLoaded() {
  const needModels = props.models === undefined;
  const needCombos = props.includeCombos && props.combos === undefined;
  if (!needModels && (!needCombos || fetchedCombos.value.length > 0)) {
    return;
  }

  loading.value = true;
  loadError.value = null;
  try {
    const tasks: Promise<void>[] = [];
    if (needModels) {
      tasks.push(
        Promise.all([
          apiFetch<{ models?: ModelCatalogDTO[] }>("/api/models"),
          apiFetch<{ connections?: ProviderConnectionDTO[]; catalog?: CatalogProviderDTO[] }>("/api/providers"),
          apiFetch<{ nodes?: ProviderNodeDTO[] }>("/api/provider-nodes"),
        ]).then(([modelsRes, provRes, nodesRes]) => {
          fetchedModels.value = filterAvailableModels({
            models: modelsRes.models ?? [],
            connections: provRes.connections ?? [],
            catalogProviders: provRes.catalog ?? [],
            providerNodes: nodesRes.nodes ?? [],
          });
        }),
      );
    }
    if (needCombos && fetchedCombos.value.length === 0) {
      tasks.push(
        apiFetch<{ combos?: ComboDTO[] }>("/api/combos").then((res) => {
          fetchedCombos.value = res.combos ?? [];
        }),
      );
    }
    await Promise.all(tasks);
  } catch (err) {
    loadError.value = err instanceof Error ? err.message : "Gagal memuat daftar model";
  } finally {
    loading.value = false;
  }
}

watch(
  () => props.open,
  (isOpen) => {
    if (!isOpen) return;
    searchQuery.value = "";
    customInput.value = "";
    customError.value = null;
    draftSelected.value = [...(props.selected ?? [])];
    activeProviderId.value = "__all__";
    void ensureLoaded();
  },
  { immediate: true },
);

const matchingModels = computed(() => {
  const q = searchQuery.value.trim().toLowerCase();
  if (!q) return sourceModels.value;
  return sourceModels.value.filter(
    (m) =>
      m.id.toLowerCase().includes(q) ||
      m.name.toLowerCase().includes(q) ||
      m.provider.toLowerCase().includes(q) ||
      m.model.toLowerCase().includes(q),
  );
});

const matchingCombos = computed<ModelCatalogDTO[]>(() => {
  if (!props.includeCombos) return [];
  const q = searchQuery.value.trim().toLowerCase();
  return sourceCombos.value
    .filter(
      (c) =>
        !q ||
        c.name.toLowerCase().includes(q) ||
        (c.strategy || "").toLowerCase().includes(q),
    )
    .map((c) => ({
      id: c.name,
      provider: "__combos__",
      model: c.name,
      name: `${c.strategy || "fallback"} · ${c.models?.length || 0} models`,
      wireFormat: c.kind || "llm",
    }));
});

const providerBuckets = computed<ProviderBucket[]>(() => {
  const byProv = new Map<string, ModelCatalogDTO[]>();
  for (const m of matchingModels.value) {
    const arr = byProv.get(m.provider);
    if (arr) arr.push(m);
    else byProv.set(m.provider, [m]);
  }

  const buckets: ProviderBucket[] = [];

  if (matchingCombos.value.length > 0) {
    buckets.push({
      id: "__combos__",
      name: "Combos",
      textIcon: "CB",
      models: matchingCombos.value,
      isComboBucket: true,
    });
  }

  const sortedProviders = Array.from(byProv.entries()).sort(([idA, listA], [idB, listB]) => {
    const metaA = providerMetaById.value.get(idA);
    const metaB = providerMetaById.value.get(idB);
    const pA = metaA?.priority ?? 999;
    const pB = metaB?.priority ?? 999;
    if (pA !== pB) return pA - pB;
    if (listA.length !== listB.length) return listB.length - listA.length;
    return (metaA?.name || idA).localeCompare(metaB?.name || idB);
  });

  for (const [provId, list] of sortedProviders) {
    const meta = providerMetaById.value.get(provId);
    buckets.push({
      id: provId,
      name: meta?.name || provId,
      textIcon: meta?.textIcon || provId.slice(0, 2).toUpperCase(),
      models: list,
    });
  }

  return buckets;
});

// Keep activeProviderId valid when search narrows providers
watch(providerBuckets, (buckets) => {
  if (activeProviderId.value === "__all__") return;
  if (!buckets.some((b) => b.id === activeProviderId.value)) {
    activeProviderId.value = "__all__";
  }
});

const displayedBuckets = computed<ProviderBucket[]>(() => {
  if (activeProviderId.value === "__all__") {
    return providerBuckets.value;
  }
  return providerBuckets.value.filter((b) => b.id === activeProviderId.value);
});

const totalVisibleCount = computed(
  () => matchingModels.value.length + matchingCombos.value.length,
);

const draftSet = computed(() => new Set(draftSelected.value));

function bucketSelectedCount(bucket: ProviderBucket): number {
  if (props.mode === "single") {
    return bucket.models.some((m) => m.id === props.modelValue) ? 1 : 0;
  }
  return bucket.models.filter((m) => draftSet.value.has(m.id)).length;
}

function formatContext(ctx?: number): string {
  if (!ctx || ctx <= 0) return "";
  if (ctx >= 1_000_000) return `${(ctx / 1_000_000).toFixed(ctx % 1_000_000 === 0 ? 0 : 1)}M`;
  if (ctx >= 1_000) return `${Math.round(ctx / 1_000)}K`;
  return String(ctx);
}

function handleModelClick(id: string) {
  if (props.mode === "single") {
    emit("update:modelValue", id);
    emit("select", id);
    emit("update:open", false);
    return;
  }

  if (draftSet.value.has(id)) {
    draftSelected.value = draftSelected.value.filter((item) => item !== id);
  } else {
    draftSelected.value = [...draftSelected.value, id];
  }
}

function toggleBucketAll(bucket: ProviderBucket) {
  if (props.mode !== "multi") return;
  const ids = bucket.models.map((m) => m.id);
  const allPicked = ids.every((id) => draftSet.value.has(id));
  if (allPicked) {
    const removeSet = new Set(ids);
    draftSelected.value = draftSelected.value.filter((id) => !removeSet.has(id));
  } else {
    const next = [...draftSelected.value];
    for (const id of ids) {
      if (!draftSet.value.has(id)) next.push(id);
    }
    draftSelected.value = next;
  }
}

function submitCustomInput() {
  const clean = customInput.value.trim();
  if (!clean) return;
  customError.value = null;
  if (props.customValidator) {
    const validationErr = props.customValidator(clean);
    if (validationErr) {
      customError.value = validationErr;
      return;
    }
  }
  if (props.mode === "single") {
    emit("update:modelValue", clean);
    emit("select", clean);
    emit("update:open", false);
    return;
  }
  if (!draftSet.value.has(clean)) {
    draftSelected.value = [...draftSelected.value, clean];
  }
  customInput.value = "";
}

function applyMultiSelection() {
  emit("update:selected", [...draftSelected.value]);
  emit("update:open", false);
}
</script>

<template>
  <AppModal
    :open="props.open"
    :title="props.title"
    :subtitle="props.subtitle"
    size="xl"
    :z-index="props.zIndex"
    @close="emit('update:open', false)"
  >
    <template #icon>
      <div class="flex h-9 w-9 shrink-0 items-center justify-center rounded-[6px] border border-[#27272A] bg-[#18181B] text-[#FAFAFA]">
        <Layers class="h-4 w-4" />
      </div>
    </template>

    <div class="space-y-3">
      <!-- Top Search Bar -->
      <div class="flex flex-col sm:flex-row gap-2">
        <div class="relative flex-1">
          <Search class="pointer-events-none absolute left-3 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-[#71717A]" />
          <input
            v-model="searchQuery"
            type="text"
            autofocus
            placeholder="Cari model atau nama provider (mis. gpt-4o, claude, gemini, deepseek)..."
            class="cs-input h-9 w-full pl-9 pr-8 font-mono text-[12px] placeholder:text-[#52525B]"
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

        <div class="flex items-center gap-1.5">
          <input
            v-model="customInput"
            type="text"
            placeholder="Manual: provider/model"
            class="cs-input h-9 w-full sm:w-48 px-3 font-mono text-[12px] placeholder:text-[#52525B]"
            @input="customError = null"
            @keydown.enter.prevent="submitCustomInput"
          />
          <button
            type="button"
            class="cs-btn cs-btn-secondary h-9 px-3 text-[12px] shrink-0"
            :disabled="!customInput.trim()"
            @click="submitCustomInput"
          >
            <Plus class="h-3.5 w-3.5" />
            <span>{{ props.mode === "single" ? "Use" : "Add" }}</span>
          </button>
        </div>
      </div>

      <div
        v-if="customError"
        class="rounded-[6px] border border-[#7F1D1D] bg-[#450A0A]/40 px-3 py-2 text-[12px] text-[#FCA5A5]"
      >
        {{ customError }}
      </div>

      <!-- Loading / Error -->
      <div
        v-if="loading"
        class="flex h-[360px] items-center justify-center rounded-[8px] border border-[#27272A] bg-[#09090B] font-mono text-[12px] text-[#71717A]"
      >
        Memuat katalog model per provider...
      </div>

      <div
        v-else-if="loadError"
        class="rounded-[8px] border border-[#7F1D1D] bg-[#450A0A]/40 p-4 space-y-2 text-[13px] text-[#FCA5A5]"
      >
        <div>{{ loadError }}</div>
        <button type="button" class="cs-btn cs-btn-ghost h-8 px-3 text-[12px]" @click="ensureLoaded">
          Coba lagi
        </button>
      </div>

      <div
        v-else-if="providerBuckets.length === 0"
        class="flex h-[360px] flex-col items-center justify-center rounded-[8px] border border-dashed border-[#27272A] bg-[#09090B] px-6 text-center"
      >
        <div class="flex h-10 w-10 items-center justify-center rounded-[8px] border border-[#27272A] bg-[#111114] text-[#71717A] mb-3">
          <Layers class="h-4 w-4" />
        </div>
        <div class="text-[13px] font-medium text-[#FAFAFA]">
          {{ sourceModels.length === 0 && !searchQuery.trim() ? props.emptyTitle : "Model tidak ditemukan" }}
        </div>
        <p class="mt-1 max-w-md text-[12px] text-[#71717A]">
          {{
            sourceModels.length === 0 && !searchQuery.trim()
              ? props.emptyDescription
              : "Tidak ada model dari provider yang terhubung cocok dengan pencarian Anda."
          }}
        </p>
        <button
          v-if="sourceModels.length === 0 && !searchQuery.trim() && props.emptyActionLabel"
          type="button"
          class="cs-btn cs-btn-secondary mt-4 h-8 px-3.5 text-[12px]"
          @click="emit('empty-action')"
        >
          {{ props.emptyActionLabel }}
        </button>
      </div>

      <!-- Categorized Per-Provider Split Picker -->
      <div
        v-else
        class="overflow-hidden rounded-[8px] border border-[#27272A] bg-[#09090B] flex flex-col md:grid md:grid-cols-[224px_1fr] h-[420px]"
      >
        <!-- Mobile Horizontal Provider Pills -->
        <div class="flex md:hidden items-center gap-1.5 overflow-x-auto border-b border-[#1E1E22] bg-[#0C0C0F] px-2.5 py-2 shrink-0">
          <button
            type="button"
            :class="[
              'inline-flex h-7 shrink-0 items-center gap-1.5 rounded-[5px] border px-2.5 font-mono text-[11px] whitespace-nowrap cursor-pointer',
              activeProviderId === '__all__'
                ? 'border-[#F4F4F5] bg-[#F4F4F5] text-[#09090B] font-semibold'
                : 'border-[#27272A] bg-[#111114] text-[#A1A1AA]',
            ]"
            @click="activeProviderId = '__all__'"
          >
            <span>All</span>
            <span class="opacity-75">({{ totalVisibleCount }})</span>
          </button>
          <button
            v-for="bucket in providerBuckets"
            :key="`mob-${bucket.id}`"
            type="button"
            :class="[
              'inline-flex h-7 shrink-0 items-center gap-1.5 rounded-[5px] border px-2.5 font-mono text-[11px] whitespace-nowrap cursor-pointer',
              activeProviderId === bucket.id
                ? 'border-[#F4F4F5] bg-[#F4F4F5] text-[#09090B] font-semibold'
                : 'border-[#27272A] bg-[#111114] text-[#A1A1AA]',
            ]"
            @click="activeProviderId = bucket.id"
          >
            <span>{{ bucket.name }}</span>
            <span class="opacity-75">({{ bucket.models.length }})</span>
          </button>
        </div>

        <!-- Desktop Left Sidebar: Provider Categories -->
        <aside class="hidden md:flex flex-col border-r border-[#1E1E22] bg-[#09090B] overflow-y-auto p-1.5 space-y-0.5">
          <button
            type="button"
            :class="[
              'relative flex w-full items-center justify-between gap-2 rounded-[5px] px-2.5 py-2 text-left text-[12px] transition-colors cursor-pointer',
              activeProviderId === '__all__'
                ? 'bg-[#18181B] text-[#FAFAFA] font-semibold'
                : 'text-[#A1A1AA] hover:bg-[#141418] hover:text-[#FAFAFA]',
            ]"
            @click="activeProviderId = '__all__'"
          >
            <span
              v-if="activeProviderId === '__all__'"
              aria-hidden="true"
              class="absolute left-0 top-1.5 bottom-1.5 w-[2px] rounded-r bg-[#FAFAFA]"
            />
            <span class="truncate pl-1">All Providers</span>
            <span class="font-mono text-[10px] text-[#71717A] tabular-nums">{{ totalVisibleCount }}</span>
          </button>

          <div class="my-1 border-t border-[#1E1E22]" />

          <button
            v-for="bucket in providerBuckets"
            :key="bucket.id"
            type="button"
            :class="[
              'relative flex w-full items-center justify-between gap-2 rounded-[5px] px-2 py-1.5 text-left text-[12px] transition-colors cursor-pointer',
              activeProviderId === bucket.id
                ? 'bg-[#18181B] text-[#FAFAFA] font-semibold'
                : 'text-[#A1A1AA] hover:bg-[#141418] hover:text-[#FAFAFA]',
            ]"
            @click="activeProviderId = bucket.id"
          >
            <span
              v-if="activeProviderId === bucket.id"
              aria-hidden="true"
              class="absolute left-0 top-1.5 bottom-1.5 w-[2px] rounded-r bg-[#FAFAFA]"
            />
            <div class="flex items-center gap-2 min-w-0 pl-1">
              <span class="flex h-5 w-5 shrink-0 items-center justify-center rounded-[4px] border border-[#27272A] bg-[#111114] p-0.5">
                <GitBranch v-if="bucket.isComboBucket" class="h-3 w-3 text-[#FAFAFA]" />
                <ProviderIcon
                  v-else
                  :provider-id="bucket.id"
                  :name="bucket.name"
                  :text-icon="bucket.textIcon"
                  color="#A1A1AA"
                  :size="14"
                />
              </span>
              <span class="truncate">{{ bucket.name }}</span>
            </div>

            <div class="flex items-center gap-1.5 shrink-0">
              <span
                v-if="bucketSelectedCount(bucket) > 0"
                :class="[
                  'inline-flex h-[18px] min-w-[18px] items-center justify-center rounded-full bg-[#F4F4F5] font-sans text-[10px] font-bold leading-none text-[#09090B] tabular-nums',
                  bucketSelectedCount(bucket) > 9 ? 'px-1.5' : 'px-0',
                ]"
              >
                {{ bucketSelectedCount(bucket) }}
              </span>
              <span class="font-mono text-[10px] text-[#71717A] tabular-nums">
                {{ bucket.models.length }}
              </span>
            </div>
          </button>
        </aside>

        <!-- Right Pane: Models grouped by Provider -->
        <div class="flex-1 overflow-y-auto bg-[#0C0C0F]">
          <div
            v-if="displayedBuckets.length === 0"
            class="flex h-full items-center justify-center p-6 text-center font-mono text-[12px] text-[#71717A]"
          >
            Tidak ada model yang cocok dengan pencarian "{{ searchQuery }}".
          </div>

          <div v-else class="divide-y divide-[#1E1E22]">
            <section v-for="bucket in displayedBuckets" :key="`group-${bucket.id}`">
              <!-- Sticky Provider Category Header -->
              <div class="sticky top-0 z-10 flex items-center justify-between gap-2 border-b border-[#1E1E22] bg-[#111114]/95 px-3.5 py-2 backdrop-blur-sm">
                <div class="flex items-center gap-2 min-w-0">
                  <span class="flex h-5 w-5 shrink-0 items-center justify-center rounded-[4px] border border-[#27272A] bg-[#18181B] p-0.5">
                    <GitBranch v-if="bucket.isComboBucket" class="h-3 w-3 text-[#FAFAFA]" />
                    <ProviderIcon
                      v-else
                      :provider-id="bucket.id"
                      :name="bucket.name"
                      :text-icon="bucket.textIcon"
                      color="#A1A1AA"
                      :size="14"
                    />
                  </span>
                  <span class="font-mono text-[11px] font-semibold uppercase tracking-[0.05em] text-[#FAFAFA] truncate">
                    {{ bucket.name }}
                  </span>
                  <span class="font-mono text-[10px] text-[#71717A] tabular-nums">
                    ({{ bucket.models.length }})
                  </span>
                </div>

                <button
                  v-if="props.mode === 'multi'"
                  type="button"
                  class="font-mono text-[10px] text-[#A1A1AA] hover:text-[#FAFAFA] cursor-pointer"
                  @click="toggleBucketAll(bucket)"
                >
                  {{ bucket.models.every((m) => draftSet.has(m.id)) ? "deselect all" : "select all" }}
                </button>
              </div>

              <!-- Models in this Provider -->
              <div class="divide-y divide-[#18181C]">
                <button
                  v-for="m in bucket.models"
                  :key="m.id"
                  type="button"
                  :class="[
                    'flex w-full items-center justify-between gap-3 px-3.5 py-2.5 text-left transition-colors cursor-pointer',
                    (props.mode === 'single' ? props.modelValue === m.id : draftSet.has(m.id))
                      ? 'bg-[#18181B]'
                      : 'hover:bg-[#141418]',
                  ]"
                  @click="handleModelClick(m.id)"
                >
                  <div class="min-w-0 space-y-0.5">
                    <div class="flex flex-wrap items-center gap-2">
                      <code class="font-mono text-[12px] font-semibold text-[#FAFAFA] truncate">
                        {{ m.model }}
                      </code>
                      <span
                        v-if="!bucket.isComboBucket"
                        class="font-mono text-[10px] text-[#71717A] truncate"
                      >
                        {{ m.id }}
                      </span>
                    </div>
                    <div class="flex flex-wrap items-center gap-1.5 text-[11px] text-[#71717A]">
                      <span class="truncate">{{ m.name }}</span>
                      <span
                        v-if="formatContext(m.contextWindow)"
                        class="rounded-[3px] border border-[#27272A] bg-[#09090B] px-1 py-0.2 font-mono text-[9px] text-[#A1A1AA] tabular-nums"
                      >
                        {{ formatContext(m.contextWindow) }}
                      </span>
                      <span
                        v-if="m.capabilities?.vision"
                        class="rounded-[3px] border border-[#27272A] bg-[#09090B] px-1 font-mono text-[9px] text-[#A1A1AA]"
                      >
                        vision
                      </span>
                      <span
                        v-if="m.capabilities?.tools"
                        class="rounded-[3px] border border-[#27272A] bg-[#09090B] px-1 font-mono text-[9px] text-[#A1A1AA]"
                      >
                        tools
                      </span>
                      <span
                        v-if="m.capabilities?.reasoning"
                        class="rounded-[3px] border border-[#27272A] bg-[#09090B] px-1 font-mono text-[9px] text-[#A1A1AA]"
                      >
                        reasoning
                      </span>
                    </div>
                  </div>

                  <span
                    :class="[
                      'flex h-5 w-5 shrink-0 items-center justify-center rounded-[4px] border transition-colors',
                      (props.mode === 'single' ? props.modelValue === m.id : draftSet.has(m.id))
                        ? 'border-[#F4F4F5] bg-[#F4F4F5] text-[#09090B]'
                        : 'border-[#3F3F46] bg-[#111114]',
                    ]"
                  >
                    <Check
                      v-if="props.mode === 'single' ? props.modelValue === m.id : draftSet.has(m.id)"
                      class="h-3.5 w-3.5"
                    />
                  </span>
                </button>
              </div>
            </section>
          </div>
        </div>
      </div>
    </div>

    <template #footer>
      <div class="flex items-center justify-between gap-3">
        <span class="font-mono text-[11px] text-[#71717A]">
          <template v-if="props.mode === 'single'">
            {{ props.modelValue ? `selected: ${props.modelValue}` : "klik model untuk memilih" }}
          </template>
          <template v-else>
            {{ draftSelected.length }} model dipilih
          </template>
        </span>

        <div class="flex items-center gap-2">
          <button
            type="button"
            class="cs-btn cs-btn-ghost h-9 px-4 text-[12px]"
            @click="emit('update:open', false)"
          >
            {{ props.mode === "single" ? "Tutup" : "Batal" }}
          </button>
          <button
            v-if="props.mode === 'multi'"
            type="button"
            class="cs-btn cs-btn-primary h-9 px-4 text-[12px]"
            @click="applyMultiSelection"
          >
            Terapkan ({{ draftSelected.length }})
          </button>
        </div>
      </div>
    </template>
  </AppModal>
</template>
