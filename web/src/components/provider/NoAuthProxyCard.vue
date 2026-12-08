<script setup lang="ts">
import { computed, ref, watch } from "vue";
import { Unlock } from "@lucide/vue";
import AppSelect, { type SelectOption } from "@/components/AppSelect.vue";
import { apiFetch, type GatewaySettings, type ProxyPoolDTO } from "@/lib/api";

const NONE_POOL = "__none__";
const STRATEGY_OPTIONS: SelectOption[] = [
  { value: "none", label: "None (single pool)" },
  { value: "round-robin", label: "Round-robin" },
  { value: "random", label: "Random" },
];

const props = defineProps<{
  providerId: string;
  proxyPools: ProxyPoolDTO[];
  settings: GatewaySettings | null;
}>();

const emit = defineEmits<{
  updated: [settings: GatewaySettings];
}>();

const selectedPool = ref(NONE_POOL);
const rotateStrategy = ref("none");
const saving = ref(false);
const savedFlash = ref(false);

const activePools = computed(() => props.proxyPools.filter((p) => p.isActive));
const canRotate = computed(() => activePools.value.length >= 2);
const isRotation = computed(() => rotateStrategy.value !== "none");

const poolOptions = computed<SelectOption[]>(() => [
  { value: NONE_POOL, label: "None (direct)" },
  ...activePools.value.map((p) => ({ value: p.id, label: p.name, description: p.url })),
]);

watch(
  [() => props.providerId, () => props.settings],
  () => {
    const strat = props.settings?.providerStrategies?.[props.providerId];
    selectedPool.value = strat?.proxyPoolId || NONE_POOL;
    rotateStrategy.value = strat?.rotateStrategy || "none";
  },
  { immediate: true },
);

async function saveConfig(nextPool: string, nextStrategy: string) {
  selectedPool.value = nextPool;
  rotateStrategy.value = nextStrategy;
  saving.value = true;
  try {
    const current = { ...(props.settings?.providerStrategies || {}) };
    const entry = { ...(current[props.providerId] || {}) };
    if (nextPool === NONE_POOL) delete entry.proxyPoolId;
    else entry.proxyPoolId = nextPool;
    if (nextStrategy === "none") delete entry.rotateStrategy;
    else entry.rotateStrategy = nextStrategy;

    if (Object.keys(entry).length === 0) delete current[props.providerId];
    else current[props.providerId] = entry;

    const updated = await apiFetch<GatewaySettings>("/api/settings", {
      method: "PATCH",
      body: JSON.stringify({ providerStrategies: current }),
    });
    emit("updated", updated);
    savedFlash.value = true;
    window.setTimeout(() => {
      savedFlash.value = false;
    }, 1500);
  } finally {
    saving.value = false;
  }
}
</script>

<template>
  <section class="rounded-[8px] border border-[#27272A] bg-[#111114] p-4 sm:p-5 space-y-4">
    <div class="flex items-center gap-3">
      <div class="flex h-9 w-9 shrink-0 items-center justify-center rounded-[6px] border border-[#27272A] bg-[#18181B] text-[#22C55E]">
        <Unlock class="h-4 w-4" />
      </div>
      <div class="min-w-0 flex-1">
        <h3 class="font-display text-[14px] font-semibold text-[#FAFAFA]">No authentication required</h3>
        <p class="text-[12px] text-[#71717A]">
          This provider is ready to route requests immediately. Optionally attach a proxy pool or rotation strategy below.
        </p>
      </div>
      <span
        v-if="savedFlash"
        class="rounded-[4px] border border-[#27272A] bg-[#18181B] px-2 py-0.5 font-mono text-[11px] text-[#22C55E]"
      >
        saved
      </span>
    </div>

    <div class="grid gap-3 sm:grid-cols-2 rounded-[6px] border border-[#27272A] bg-[#09090B] p-3.5">
      <div class="space-y-1.5">
        <span class="block font-mono text-[11px] font-medium text-[#71717A]">
          proxy_pool
        </span>
        <AppSelect
          :model-value="selectedPool"
          :options="poolOptions"
          :disabled="saving || isRotation"
          full-width
          surface="elevated"
          @update:model-value="(val) => saveConfig(String(val), rotateStrategy)"
        />
        <p v-if="isRotation" class="text-[11px] text-[#71717A]">
          Pool selection is ignored while rotating across all active pools.
        </p>
      </div>

      <div class="space-y-1.5">
        <span class="block font-mono text-[11px] font-medium text-[#71717A]">
          rotation_strategy
        </span>
        <AppSelect
          :model-value="rotateStrategy"
          :options="STRATEGY_OPTIONS"
          :disabled="saving || !canRotate"
          full-width
          surface="elevated"
          @update:model-value="(val) => saveConfig(selectedPool, String(val))"
        />
        <p class="text-[11px] text-[#71717A]">
          {{
            canRotate
              ? isRotation
                ? `Rotating across ${activePools.length} active proxy pools.`
                : "Uses the single proxy pool selected on the left."
              : "Add at least 2 active proxy pools to enable rotation."
          }}
        </p>
      </div>
    </div>
  </section>
</template>
