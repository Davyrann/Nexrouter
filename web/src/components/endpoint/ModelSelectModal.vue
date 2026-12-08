<script setup lang="ts">
import { computed, ref, watch } from "vue";
import { Check, Layers, Search, X } from "@lucide/vue";
import {
  apiFetch,
  type CatalogProviderDTO,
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
}

const props = defineProps<{
  open: boolean;
  modelValue: string;
}>();

const emit = defineEmits<{
  "update:open": [value: boolean];
  "update:modelValue": [value: string];
}>();

const models = ref<ModelCatalogDTO[]>([]);
const loading = ref(false);
const error = ref<string | null>(null);
const search = ref("");
const activeProviderId = ref<string>("__all__");
const selectedSet = ref<Set<string>>(new Set());
const allowAll = ref(true);

const providerMetaById = computed(() => {
  const map = new Map<string, { name: string; textIcon: string; priority: number }>();
  for (const p of XROUTER_PROVIDERS) {
    map.set(p.id, { name: p.name, textIcon: p.textIcon, priority: p.priority });
  }
  return map;
});

function syncFromProps() {
  const raw = props.modelValue.trim();
  if (!raw || raw === "*") {
    allowAll.value = true;
    selectedSet.value = new Set();
    return;
  }
  allowAll.value = false;
  selectedSet.value = new Set(
    raw
      .split(",")
      .map((s) => s.trim())
      .filter((s) => s && s !== "*"),
  );
}

async function fetchModels() {
  loading.value = models.value.length === 0;
  error.value = null;
  try {
    const [modelsRes, provRes, nodesRes] = await Promise.all([
      apiFetch<{ models?: ModelCatalogDTO[] }>("/api/models"),
      apiFetch<{ connections?: ProviderConnectionDTO[]; catalog?: CatalogProviderDTO[] }>("/api/providers"),
      apiFetch<{ nodes?: ProviderNodeDTO[] }>("/api/provider-nodes"),
    ]);
    models.value = filterAvailableModels({
      models: modelsRes.models ?? [],
      connections: provRes.connections ?? [],
      catalogProviders: provRes.catalog ?? [],
      providerNodes: nodesRes.nodes ?? [],
    });
  } catch (err) {
    error.value = err instanceof Error ? err.message : "Gagal memuat daftar model";
  } finally {
    loading.value = false;
  }
}

watch(
  () => props.open,
  (isOpen) => {
    if (isOpen) {
      syncFromProps();
      search.value = "";
      activeProviderId.value = "__all__";
      void fetchModels();
    }
  },
  { immediate: true },
);

const filteredModels = computed(() => {
  const q = search.value.trim().toLowerCase();
  if (!q) return models.value;
  return models.value.filter(
    (m) =>
      m.id.toLowerCase().includes(q) ||
      m.name.toLowerCase().includes(q) ||
      m.provider.toLowerCase().includes(q) ||
      m.model.toLowerCase().includes(q),
  );
});

const providerBuckets = computed<ProviderBucket[]>(() => {
  const byProv = new Map<string, ModelCatalogDTO[]>();
  for (const m of filteredModels.value) {
    const arr = byProv.get(m.provider);
    if (arr) arr.push(m);
    else byProv.set(m.provider, [m]);
  }

  return Array.from(byProv.entries())
    .sort(([idA, listA], [idB, listB]) => {
      const metaA = providerMetaById.value.get(idA);
      const metaB = providerMetaById.value.get(idB);
      const pA = metaA?.priority ?? 999;
      const pB = metaB?.priority ?? 999;
      if (pA !== pB) return pA - pB;
      if (listA.length !== listB.length) return listB.length - listA.length;
      return (metaA?.name || idA).localeCompare(metaB?.name || idB);
    })
    .map(([provId, list]) => {
      const meta = providerMetaById.value.get(provId);
      return {
        id: provId,
        name: meta?.name || provId,
        textIcon: meta?.textIcon || provId.slice(0, 2).toUpperCase(),
        models: list,
      };
    });
});

watch(providerBuckets, (buckets) => {
  if (activeProviderId.value === "__all__") return;
  if (!buckets.some((b) => b.id === activeProviderId.value)) {
    activeProviderId.value = "__all__";
  }
});

const displayedBuckets = computed(() => {
  if (activeProviderId.value === "__all__") return providerBuckets.value;
  return providerBuckets.value.filter((b) => b.id === activeProviderId.value);
});

function bucketSelectedCount(bucket: ProviderBucket): number {
  return bucket.models.filter((m) => selectedSet.value.has(m.id)).length;
}

function toggleAll() {
  allowAll.value = !allowAll.value;
  if (allowAll.value) {
    selectedSet.value = new Set();
  }
}

function toggleModel(id: string) {
  allowAll.value = false;
  const next = new Set(selectedSet.value);
  if (next.has(id)) next.delete(id);
  else next.add(id);
  selectedSet.value = next;
}

function toggleBucketAll(bucket: ProviderBucket) {
  allowAll.value = false;
  const ids = bucket.models.map((m) => m.id);
  const allPicked = ids.every((id) => selectedSet.value.has(id));
  const next = new Set(selectedSet.value);
  if (allPicked) {
    for (const id of ids) next.delete(id);
  } else {
    for (const id of ids) next.add(id);
  }
  selectedSet.value = next;
}

function applySelection() {
  if (allowAll.value || selectedSet.value.size === 0) {
    emit("update:modelValue", "*");
  } else {
    emit("update:modelValue", Array.from(selectedSet.value).join(", "));
  }
  emit("update:open", false);
}
</script>

<template>
  <AppModal
    :open="props.open"
    title="Select Allowed Models"
    subtitle="Menampilkan model dari provider yang sudah di-setup & terkoneksi atau free provider (* untuk semua)."
    size="xl"
    :z-index="60"
    @close="emit('update:open', false)"
  >
    <template #icon>
      <div class="flex h-9 w-9 shrink-0 items-center justify-center rounded-[6px] border border-[#27272A] bg-[#18181B] text-[#FAFAFA]">
        <Layers class="h-4 w-4" />
      </div>
    </template>

    <div class="space-y-3">
      <button
        type="button"
        :class="[
          'flex w-full items-center justify-between rounded-[6px] border px-3.5 py-2.5 text-left transition-colors cursor-pointer',
          allowAll
            ? 'border-[#52525B] bg-[#18181B] text-[#FAFAFA]'
            : 'border-[#27272A] bg-[#09090B] text-[#D4D4D8] hover:border-[#3F3F46]',
        ]"
        @click="toggleAll"
      >
        <div>
          <div class="text-[13px] font-semibold">All Models (*)</div>
          <div class="text-[11px] text-[#71717A]">Izinkan akses ke seluruh model yang tersedia di gateway</div>
        </div>
        <span
          :class="[
            'flex h-5 w-5 items-center justify-center rounded-[4px] border',
            allowAll ? 'border-[#F4F4F5] bg-[#F4F4F5] text-[#09090B]' : 'border-[#3F3F46] bg-[#111114]',
          ]"
        >
          <Check v-if="allowAll" class="h-3.5 w-3.5" />
        </span>
      </button>

      <div class="relative">
        <Search class="pointer-events-none absolute left-3 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-[#71717A]" />
        <input
          v-model="search"
          type="text"
          placeholder="Cari model atau provider (mis. gpt-4o, claude, gemini)..."
          class="cs-input h-9 w-full pl-9 pr-8 font-mono text-[12px] placeholder:text-[#52525B]"
        />
        <button
          v-if="search"
          type="button"
          class="absolute right-2 top-1/2 -translate-y-1/2 rounded-[4px] p-1 text-[#71717A] hover:text-[#FAFAFA] cursor-pointer"
          aria-label="Hapus pencarian"
          @click="search = ''"
        >
          <X class="h-3.5 w-3.5" />
        </button>
      </div>

      <div
        v-if="loading"
        class="flex h-[320px] items-center justify-center rounded-[8px] border border-[#27272A] bg-[#09090B] font-mono text-[12px] text-[#71717A]"
      >
        Memuat daftar model...
      </div>
      <div v-else-if="error" class="rounded-[8px] border border-[#7F1D1D] bg-[#450A0A]/40 p-4 space-y-2 text-[13px] text-[#FCA5A5]">
        <div>{{ error }}</div>
        <button type="button" class="cs-btn cs-btn-ghost h-8 px-3 text-[12px]" @click="fetchModels">
          Coba lagi
        </button>
      </div>

      <div
        v-else-if="providerBuckets.length === 0"
        class="flex h-[320px] flex-col items-center justify-center rounded-[8px] border border-dashed border-[#27272A] bg-[#09090B] px-6 text-center"
      >
        <div class="text-[13px] font-medium text-[#FAFAFA]">
          {{ models.length === 0 && !search.trim() ? "Belum ada provider terkoneksi / free" : "Model tidak ditemukan" }}
        </div>
        <p class="mt-1 max-w-md text-[12px] text-[#71717A]">
          {{
            models.length === 0 && !search.trim()
              ? "Setup & aktifkan koneksi provider di halaman Providers terlebih dahulu, atau pilih All Models (*)."
              : "Tidak ada model aktif yang cocok dengan pencarian Anda."
          }}
        </p>
      </div>

      <div
        v-else
        class="overflow-hidden rounded-[8px] border border-[#27272A] bg-[#09090B] flex flex-col md:grid md:grid-cols-[220px_1fr] h-[360px]"
      >
        <!-- Mobile Provider Pills -->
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
            <span class="opacity-75">({{ filteredModels.length }})</span>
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

        <!-- Desktop Provider Category List -->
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
            <span class="font-mono text-[10px] text-[#71717A] tabular-nums">{{ filteredModels.length }}</span>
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
                <ProviderIcon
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
              <span class="font-mono text-[10px] text-[#71717A] tabular-nums">{{ bucket.models.length }}</span>
            </div>
          </button>
        </aside>

        <!-- Models List Grouped per Provider -->
        <div class="flex-1 overflow-y-auto bg-[#0C0C0F]">
          <div
            v-if="displayedBuckets.length === 0"
            class="flex h-full items-center justify-center p-4 font-mono text-[12px] text-[#71717A]"
          >
            Tidak ada model yang cocok.
          </div>

          <div v-else class="divide-y divide-[#1E1E22]">
            <section v-for="bucket in displayedBuckets" :key="`group-${bucket.id}`">
              <div class="sticky top-0 z-10 flex items-center justify-between gap-2 border-b border-[#1E1E22] bg-[#111114]/95 px-3.5 py-2 backdrop-blur-sm">
                <div class="flex items-center gap-2 min-w-0">
                  <span class="flex h-5 w-5 shrink-0 items-center justify-center rounded-[4px] border border-[#27272A] bg-[#18181B] p-0.5">
                    <ProviderIcon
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
                  <span class="font-mono text-[10px] text-[#71717A] tabular-nums">({{ bucket.models.length }})</span>
                </div>

                <button
                  type="button"
                  class="font-mono text-[10px] text-[#A1A1AA] hover:text-[#FAFAFA] cursor-pointer"
                  @click="toggleBucketAll(bucket)"
                >
                  {{ bucket.models.every((m) => selectedSet.has(m.id)) ? "deselect all" : "select all" }}
                </button>
              </div>

              <div class="divide-y divide-[#18181C]">
                <button
                  v-for="m in bucket.models"
                  :key="m.id"
                  type="button"
                  :class="[
                    'flex w-full items-center justify-between gap-3 px-3.5 py-2 text-left transition-colors cursor-pointer',
                    selectedSet.has(m.id) ? 'bg-[#18181B]' : 'hover:bg-[#141418]',
                  ]"
                  @click="toggleModel(m.id)"
                >
                  <div class="min-w-0">
                    <div class="truncate text-[12px] font-mono text-[#FAFAFA]">{{ m.model }}</div>
                    <div class="truncate text-[11px] text-[#71717A]">{{ m.id }} · {{ m.name }}</div>
                  </div>
                  <span
                    :class="[
                      'flex h-5 w-5 shrink-0 items-center justify-center rounded-[4px] border',
                      selectedSet.has(m.id)
                        ? 'border-[#F4F4F5] bg-[#F4F4F5] text-[#09090B]'
                        : 'border-[#3F3F46] bg-[#111114]',
                    ]"
                  >
                    <Check v-if="selectedSet.has(m.id)" class="h-3.5 w-3.5" />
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
          {{ allowAll || selectedSet.size === 0 ? "all models (*)" : `${selectedSet.size} selected` }}
        </span>
        <div class="flex items-center gap-2">
          <button
            type="button"
            class="cs-btn cs-btn-ghost h-9 px-4 text-[12px]"
            @click="emit('update:open', false)"
          >
            Batal
          </button>
          <button
            type="button"
            class="cs-btn cs-btn-primary h-9 px-4 text-[12px]"
            @click="applySelection"
          >
            Terapkan
          </button>
        </div>
      </div>
    </template>
  </AppModal>
</template>
