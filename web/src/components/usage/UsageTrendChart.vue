<script setup lang="ts">
import { computed, ref } from "vue";
import type { UsageDailyPointDTO } from "@/lib/api";

type MetricMode = "tokens" | "requests" | "cost";

const props = defineProps<{
  points: UsageDailyPointDTO[];
}>();

const metric = ref<MetricMode>("tokens");
const hoveredIndex = ref<number | null>(null);

const normalized = computed(() => {
  const list = [...(props.points || [])].sort((a, b) => a.date.localeCompare(b.date));
  return list;
});

const maxValue = computed(() => {
  let max = 0;
  for (const pt of normalized.value) {
    const val =
      metric.value === "tokens"
        ? pt.totalTokens
        : metric.value === "requests"
          ? pt.requests
          : pt.cost;
    if (val > max) max = val;
  }
  return max > 0 ? max : 1;
});

const hoveredPoint = computed(() => {
  if (hoveredIndex.value === null) return null;
  return normalized.value[hoveredIndex.value] ?? null;
});

function formatCompact(n: number): string {
  if (n >= 1_000_000) return `${(n / 1_000_000).toFixed(1)}M`;
  if (n >= 1_000) return `${(n / 1_000).toFixed(1)}K`;
  return String(Math.round(n));
}

function formatAxisLabel(val: number): string {
  if (metric.value === "cost") return `$${val.toFixed(val < 0.1 ? 3 : 2)}`;
  return formatCompact(val);
}

function formatShortDate(isoDate: string): string {
  if (!isoDate) return "";
  const parts = isoDate.split("-");
  if (parts.length === 3) return `${parts[1]}/${parts[2]}`;
  return isoDate;
}

function barHeightPct(pt: UsageDailyPointDTO): number {
  const val =
    metric.value === "tokens"
      ? pt.totalTokens
      : metric.value === "requests"
        ? pt.requests
        : pt.cost;
  if (val <= 0) return 0;
  return Math.max(4, Math.round((val / maxValue.value) * 100));
}
</script>

<template>
  <section class="rounded-[8px] border border-[#27272A] bg-[#111114] p-4 sm:p-5 space-y-4">
    <div class="flex flex-wrap items-center justify-between gap-3">
      <!-- Metric Switcher (Tokens | Requests | Cost) -->
      <div class="inline-flex items-center gap-1 rounded-[6px] border border-[#27272A] bg-[#09090B] p-1 text-[12px]">
        <button
          v-for="tab in ([
            { id: 'tokens', label: 'Tokens' },
            { id: 'requests', label: 'Requests' },
            { id: 'cost', label: 'Cost' },
          ] as const)"
          :key="tab.id"
          type="button"
          :class="[
            'h-7 rounded-[4px] px-3 font-medium transition-colors cursor-pointer',
            metric === tab.id
              ? 'bg-[#F4F4F5] text-[#09090B] font-semibold'
              : 'text-[#A1A1AA] hover:text-[#FAFAFA]',
          ]"
          @click="metric = tab.id"
        >
          {{ tab.label }}
        </button>
      </div>

      <!-- Hover Telemetry Readout -->
      <div v-if="hoveredPoint" class="flex flex-wrap items-center gap-3 font-mono text-[11px] tabular-nums">
        <span class="text-[#FAFAFA]">{{ hoveredPoint.date }}</span>
        <span class="text-[#A1A1AA]">req: <strong class="text-[#FAFAFA]">{{ hoveredPoint.requests.toLocaleString() }}</strong></span>
        <span class="text-[#FB923C]">in: {{ hoveredPoint.promptTokens.toLocaleString() }}</span>
        <span class="text-[#4ADE80]">out: {{ hoveredPoint.completionTokens.toLocaleString() }}</span>
        <span class="text-[#FBBF24]">${{ hoveredPoint.cost.toFixed(4) }}</span>
      </div>
      <div v-else class="font-mono text-[11px] text-[#71717A]">
        {{ normalized.length > 0 ? `${normalized.length} daily bucket(s)` : "belum ada data tren pada periode ini" }}
      </div>
    </div>

    <!-- Empty State -->
    <div
      v-if="normalized.length === 0"
      class="flex h-[180px] flex-col items-center justify-center rounded-[6px] border border-dashed border-[#27272A] bg-[#09090B] px-4 text-center"
    >
      <div class="font-mono text-[12px] text-[#71717A]">
        Belum ada histori penggunaan untuk grafik {{ metric }}.
      </div>
      <p class="mt-1 text-[11px] text-[#52525B]">
        Kirim request melalui <code class="font-mono text-[#A1A1AA]">/v1/chat/completions</code> atau tombol Test di Provider Detail.
      </p>
    </div>

    <!-- Console Bar Chart -->
    <div v-else class="rounded-[6px] border border-[#1E1E22] bg-[#09090B] p-4">
      <div class="grid grid-cols-[48px_1fr] gap-3">
        <!-- Y-Axis Scale -->
        <div class="flex h-[168px] flex-col justify-between text-right font-mono text-[10px] text-[#71717A] tabular-nums">
          <span>{{ formatAxisLabel(maxValue) }}</span>
          <span>{{ formatAxisLabel(maxValue * 0.5) }}</span>
          <span>0</span>
        </div>

        <!-- Bars Area -->
        <div class="relative flex h-[168px] items-end gap-1.5 border-b border-[#1E1E22] pb-0.5">
          <!-- Horizontal reference hairlines -->
          <span aria-hidden="true" class="pointer-events-none absolute inset-x-0 top-0 border-t border-dashed border-[#1E1E22]" />
          <span aria-hidden="true" class="pointer-events-none absolute inset-x-0 top-1/2 border-t border-dashed border-[#1E1E22]" />

          <div
            v-for="(pt, idx) in normalized"
            :key="pt.date"
            class="group relative flex h-full flex-1 flex-col items-center justify-end"
            @mouseenter="hoveredIndex = idx"
            @mouseleave="hoveredIndex = hoveredIndex === idx ? null : hoveredIndex"
          >
            <!-- Stacked Input/Output when Tokens mode, single bar otherwise -->
            <div
              v-if="metric === 'tokens'"
              class="flex w-full max-w-[36px] flex-col justify-end overflow-hidden rounded-t-[3px] transition-all duration-150"
              :style="{ height: `${barHeightPct(pt)}%` }"
            >
              <div
                class="w-full bg-[#4ADE80]/80 group-hover:bg-[#4ADE80]"
                :style="{
                  height: `${pt.totalTokens > 0 ? Math.round((pt.completionTokens / pt.totalTokens) * 100) : 0}%`,
                }"
              />
              <div
                class="w-full flex-1 bg-[#FB923C]/80 group-hover:bg-[#FB923C]"
              />
            </div>

            <div
              v-else
              :class="[
                'w-full max-w-[36px] rounded-t-[3px] transition-all duration-150',
                metric === 'cost'
                  ? 'bg-[#FBBF24]/75 group-hover:bg-[#FBBF24]'
                  : 'bg-[#E4E4E7]/80 group-hover:bg-[#FAFAFA]',
              ]"
              :style="{ height: `${barHeightPct(pt)}%` }"
            />
          </div>
        </div>
      </div>

      <!-- X-Axis Date Labels -->
      <div class="mt-2 grid grid-cols-[48px_1fr] gap-3">
        <span />
        <div class="flex items-center justify-between gap-1 font-mono text-[10px] text-[#71717A] tabular-nums">
          <span
            v-for="(pt, idx) in normalized"
            :key="`lbl-${pt.date}`"
            class="flex-1 truncate text-center"
          >
            {{ normalized.length <= 12 || idx % Math.ceil(normalized.length / 8) === 0 || idx === normalized.length - 1 ? formatShortDate(pt.date) : "" }}
          </span>
        </div>
      </div>
    </div>
  </section>
</template>
