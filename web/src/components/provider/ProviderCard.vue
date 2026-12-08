<script setup lang="ts">
import { computed, ref } from "vue";
import { PauseCircle, PlusCircle } from "@lucide/vue";
import ProviderIcon from "@/components/provider/ProviderIcon.vue";
import { parseHexAmbient } from "@/lib/providerAmbient";

export interface ProviderCardItem {
  id: string;
  iconId?: string;
  name: string;
  color: string;
  textIcon: string;
  authLabel: string;
  wireFormat: string;
  noAuth?: boolean;
  isCustom?: boolean;
  modelsCount?: number;
}

export interface ProviderCardStats {
  total: number;
  connected: number;
  error: number;
  allDisabled: boolean;
}

const props = defineProps<{
  item: ProviderCardItem;
  stats: ProviderCardStats;
}>();

const emit = defineEmits<{
  select: [id: string];
  toggle: [id: string, nextActive: boolean];
}>();

const isReadyOrActive = computed(
  () => !props.stats.allDisabled && (props.stats.connected > 0 || Boolean(props.item.noAuth)),
);

const sampledRgb = ref<string | null>(null);
const ambientRgb = computed(() => sampledRgb.value || parseHexAmbient(props.item.color).rgb);

const cardAmbientStyle = computed(() => {
  const rgb = ambientRgb.value;
  if (props.stats.allDisabled) {
    return {
      backgroundImage: `radial-gradient(150px circle at 28px 24px, rgba(${rgb}, 0.045), transparent 72%)`,
    };
  }
  const peak = isReadyOrActive.value ? 0.14 : 0.1;
  return {
    backgroundImage: `radial-gradient(160px circle at 28px 24px, rgba(${rgb}, ${peak}), rgba(${rgb}, 0.025) 55%, transparent 100%)`,
    borderColor: isReadyOrActive.value ? `rgba(${rgb}, 0.24)` : undefined,
  };
});

const iconSocketStyle = computed(() => {
  const rgb = ambientRgb.value;
  if (props.stats.allDisabled) {
    return {
      borderColor: `rgba(${rgb}, 0.14)`,
      backgroundImage: `radial-gradient(circle at 50% 50%, rgba(${rgb}, 0.08), rgba(24, 24, 27, 0.94))`,
    };
  }
  return {
    borderColor: `rgba(${rgb}, 0.34)`,
    backgroundImage: `radial-gradient(circle at 50% 50%, rgba(${rgb}, 0.2), rgba(24, 24, 27, 0.92))`,
    boxShadow: `0 0 18px -5px rgba(${rgb}, 0.48)`,
  };
});

const topEdgeGlowStyle = computed(() => ({
  background: `radial-gradient(150px circle at 22px 0px, rgba(${ambientRgb.value}, ${props.stats.allDisabled ? 0.18 : 0.58}), rgba(${ambientRgb.value}, ${props.stats.allDisabled ? 0.04 : 0.14}) 48%, transparent 78%)`,
  WebkitMask: "linear-gradient(#000 0 0) content-box, linear-gradient(#000 0 0)",
  WebkitMaskComposite: "xor",
  mask: "linear-gradient(#000 0 0) content-box, linear-gradient(#000 0 0)",
  maskComposite: "exclude",
}));
</script>

<template>
  <article
    role="button"
    tabindex="0"
    :style="cardAmbientStyle"
    :class="[
      'group relative flex min-h-[112px] flex-col justify-between overflow-hidden rounded-[6px] border p-3.5 text-left transition-[border-color,background-color,box-shadow] duration-150 cursor-pointer focus:outline-none focus-visible:ring-2 focus-visible:ring-[#71717A]',
      props.stats.allDisabled
        ? 'border-[#1E1E22] bg-[#09090B] hover:border-[#3F3F46] hover:bg-[#111114]'
        : isReadyOrActive
          ? 'border-[#27272A] bg-[#111114] hover:border-[#52525B] hover:bg-[#16161A]'
          : 'border-[#27272A] bg-[#0C0C0F] hover:border-[#3F3F46] hover:bg-[#111114]',
    ]"
    @click="emit('select', props.item.id)"
    @keydown.enter.prevent="emit('select', props.item.id)"
    @keydown.space.prevent="emit('select', props.item.id)"
  >
    <!-- Curved inner ambient highlight following rounded-[6px] border cleanly -->
    <span
      aria-hidden="true"
      class="pointer-events-none absolute inset-0 rounded-[5px] p-[1px] opacity-85 transition-opacity duration-200 group-hover:opacity-100"
      :style="topEdgeGlowStyle"
    />
    <span
      aria-hidden="true"
      class="pointer-events-none absolute inset-0 opacity-0 transition-opacity duration-200 group-hover:opacity-100"
      :style="{
        backgroundImage: `radial-gradient(200px circle at 28px 24px, rgba(${ambientRgb}, ${props.stats.allDisabled ? 0.08 : 0.16}), transparent 72%)`,
      }"
    />

    <!-- Top Row: Ambient Icon Socket + Name/Protocol + Toggle -->
    <div class="relative z-10 flex items-start justify-between gap-3 min-w-0">
      <div class="flex items-center gap-3 min-w-0">
        <div
          :style="iconSocketStyle"
          :class="[
            'flex h-9 w-9 shrink-0 items-center justify-center rounded-[6px] border bg-[#18181B] p-1.5 transition-all duration-150',
            props.stats.allDisabled ? 'opacity-50 group-hover:opacity-100' : '',
          ]"
        >
          <ProviderIcon
            :provider-id="props.item.iconId || props.item.id"
            :name="props.item.name"
            :text-icon="props.item.textIcon"
            :color="props.item.color"
            :size="22"
            @ambient="(rgb) => { sampledRgb = rgb; }"
          />
        </div>

        <div class="min-w-0">
          <h3
            :class="[
              'truncate text-[13px] font-semibold leading-snug',
              props.stats.allDisabled ? 'text-[#71717A] group-hover:text-[#F4F4F5]' : 'text-[#FAFAFA]',
            ]"
          >
            {{ props.item.name }}
          </h3>
          <div class="mt-0.5 flex items-center gap-1.5 text-[11px] font-mono text-[#71717A] truncate">
            <span class="truncate">{{ props.item.authLabel }}</span>
            <span class="text-[#3F3F46]">/</span>
            <span class="text-[#A1A1AA] truncate">{{ props.item.wireFormat }}</span>
          </div>
        </div>
      </div>

      <!-- Monochrome Hardware Toggle Switch -->
      <button
        v-if="props.stats.total > 0"
        type="button"
        role="switch"
        :aria-label="props.stats.allDisabled ? `Aktifkan ${props.item.name}` : `Nonaktifkan ${props.item.name}`"
        :aria-checked="!props.stats.allDisabled"
        :class="[
          'relative inline-flex h-5 w-9 shrink-0 items-center rounded-full ring-1 ring-inset transition-colors duration-150 focus:outline-none focus-visible:ring-2 focus-visible:ring-[#71717A] cursor-pointer',
          !props.stats.allDisabled
            ? 'ring-[#F4F4F5] bg-[#F4F4F5]'
            : 'ring-[#3F3F46] bg-[#18181B]',
        ]"
        @click.stop="emit('toggle', props.item.id, props.stats.allDisabled)"
      >
        <span
          :class="[
            'inline-block h-3.5 w-3.5 rounded-full transition-transform duration-150',
            !props.stats.allDisabled ? 'translate-x-[18px] bg-[#09090B]' : 'translate-x-[3px] bg-[#71717A]',
          ]"
        />
      </button>
    </div>

    <!-- Bottom Row: Connection Status + Model Count -->
    <div class="relative z-10 mt-3 flex items-center justify-between gap-2 text-[11px]">
      <div class="flex flex-wrap items-center gap-1.5 min-w-0">
        <span
          v-if="props.stats.allDisabled"
          class="inline-flex items-center gap-1 rounded-[4px] border border-[#27272A] bg-[#18181B] px-2 py-0.5 font-mono text-[10px] text-[#71717A]"
        >
          <PauseCircle class="h-3 w-3" />
          <span>disabled</span>
        </span>

        <template v-else-if="props.stats.total > 0">
          <span
            v-if="props.stats.connected > 0"
            class="inline-flex items-center gap-1.5 rounded-[4px] border border-[#27272A] bg-[#18181B] px-2 py-0.5 font-mono text-[10px] text-[#D4D4D8]"
          >
            <span class="h-1.5 w-1.5 rounded-full bg-[#22C55E]" />
            <span>{{ props.stats.connected }} active</span>
          </span>
          <span
            v-if="props.stats.error > 0"
            class="inline-flex items-center gap-1.5 rounded-[4px] border border-[#7F1D1D] bg-[#450A0A]/40 px-2 py-0.5 font-mono text-[10px] text-[#FCA5A5]"
          >
            <span class="h-1.5 w-1.5 rounded-full bg-[#EF4444]" />
            <span>{{ props.stats.error }} error</span>
          </span>
          <span
            v-if="props.stats.connected === 0 && props.stats.error === 0"
            class="inline-flex items-center gap-1.5 rounded-[4px] border border-[#27272A] bg-[#18181B] px-2 py-0.5 font-mono text-[10px] text-[#D4D4D8]"
          >
            <span>{{ props.stats.total }} configured</span>
          </span>
        </template>

        <span
          v-else-if="props.item.noAuth"
          class="inline-flex items-center gap-1.5 rounded-[4px] border border-[#27272A] bg-[#18181B] px-2 py-0.5 font-mono text-[10px] text-[#D4D4D8]"
        >
          <span class="h-1.5 w-1.5 rounded-full bg-[#22C55E]" />
          <span>ready</span>
        </span>

        <span
          v-else
          class="inline-flex items-center gap-1 font-mono text-[11px] text-[#71717A] group-hover:text-[#FAFAFA] transition-colors"
        >
          <PlusCircle class="h-3 w-3" />
          <span>setup</span>
        </span>
      </div>

      <span
        v-if="props.item.modelsCount && props.item.modelsCount > 0"
        class="shrink-0 font-mono text-[10px] text-[#71717A] tabular-nums"
      >
        {{ props.item.modelsCount }}m
      </span>
    </div>
  </article>
</template>
