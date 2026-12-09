<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from "vue";
import { CalendarDays } from "@lucide/vue";
import type { UsageDailyPointDTO } from "@/lib/api";

type HeatmapMetric = "tokens" | "requests" | "cost";
type RangePreset = "14w" | "26w" | "52w";

interface DayCell {
  date: string;
  dayOfWeek: number;
  isFuture: boolean;
  requests: number;
  totalTokens: number;
  promptTokens: number;
  completionTokens: number;
  cost: number;
  value: number;
  level: 0 | 1 | 2 | 3 | 4;
}

interface WeekColumn {
  key: string;
  monthLabel: string;
  days: DayCell[];
}

const props = withDefaults(
  defineProps<{
    points: UsageDailyPointDTO[];
    weeks?: number;
  }>(),
  {
    weeks: 52,
  },
);

const metric = ref<HeatmapMetric>("tokens");
const hoveredCell = ref<DayCell | null>(null);
const selectedCell = ref<DayCell | null>(null);
const scrollContainerRef = ref<HTMLElement | null>(null);
const isMobileViewport = ref(typeof window !== "undefined" ? window.innerWidth < 640 : false);
const rangePreset = ref<RangePreset>(isMobileViewport.value ? "14w" : "52w");

const MONTH_NAMES = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];

function updateViewportFlag() {
  if (typeof window === "undefined") return;
  const mobile = window.innerWidth < 640;
  if (mobile !== isMobileViewport.value) {
    isMobileViewport.value = mobile;
    rangePreset.value = mobile ? "14w" : "52w";
  }
}

async function scrollToLatest() {
  await nextTick();
  const el = scrollContainerRef.value;
  if (!el) return;
  if (el.scrollWidth > el.clientWidth) {
    el.scrollLeft = el.scrollWidth - el.clientWidth;
  }
}

onMounted(() => {
  updateViewportFlag();
  if (typeof window !== "undefined") {
    window.addEventListener("resize", updateViewportFlag);
  }
  void scrollToLatest();
});

onBeforeUnmount(() => {
  if (typeof window !== "undefined") {
    window.removeEventListener("resize", updateViewportFlag);
  }
});

const visibleWeeks = computed(() => {
  const maxW = Math.max(1, props.weeks || 52);
  if (rangePreset.value === "14w") return Math.min(14, maxW);
  if (rangePreset.value === "26w") return Math.min(26, maxW);
  return maxW;
});

watch(visibleWeeks, () => {
  void scrollToLatest();
});

function toISODate(d: Date): string {
  const y = d.getFullYear();
  const m = String(d.getMonth() + 1).padStart(2, "0");
  const day = String(d.getDate()).padStart(2, "0");
  return `${y}-${m}-${day}`;
}

const pointByDate = computed(() => {
  const map = new Map<string, UsageDailyPointDTO>();
  for (const pt of props.points || []) {
    if (!pt.date) continue;
    const key = pt.date.slice(0, 10);
    const existing = map.get(key);
    if (existing) {
      map.set(key, {
        date: key,
        requests: existing.requests + pt.requests,
        totalTokens: existing.totalTokens + pt.totalTokens,
        promptTokens: existing.promptTokens + pt.promptTokens,
        completionTokens: existing.completionTokens + pt.completionTokens,
        cost: existing.cost + pt.cost,
      });
    } else {
      map.set(key, { ...pt, date: key });
    }
  }
  return map;
});

function metricValue(pt?: UsageDailyPointDTO): number {
  if (!pt) return 0;
  if (metric.value === "requests") return pt.requests || 0;
  if (metric.value === "cost") return pt.cost || 0;
  return pt.totalTokens || 0;
}

const gridData = computed(() => {
  const weeksCount = visibleWeeks.value;
  const today = new Date();
  today.setHours(0, 0, 0, 0);
  const todayKey = toISODate(today);

  // Align end of grid to the Sunday of the current week (Mon=0 .. Sun=6)
  const todayDowMon = (today.getDay() + 6) % 7;
  const endSunday = new Date(today);
  endSunday.setDate(today.getDate() + (6 - todayDowMon));

  const totalDays = weeksCount * 7;
  const startMonday = new Date(endSunday);
  startMonday.setDate(endSunday.getDate() - (totalDays - 1));

  // Compute max non-zero value across visible window for level quantization
  let maxVal = 0;
  const rawCells: Omit<DayCell, "level">[] = [];
  for (let i = 0; i < totalDays; i++) {
    const cur = new Date(startMonday);
    cur.setDate(startMonday.getDate() + i);
    const key = toISODate(cur);
    const isFuture = key > todayKey;
    const pt = isFuture ? undefined : pointByDate.value.get(key);
    const val = metricValue(pt);
    if (val > maxVal) maxVal = val;

    rawCells.push({
      date: key,
      dayOfWeek: i % 7,
      isFuture,
      requests: pt?.requests ?? 0,
      totalTokens: pt?.totalTokens ?? 0,
      promptTokens: pt?.promptTokens ?? 0,
      completionTokens: pt?.completionTokens ?? 0,
      cost: pt?.cost ?? 0,
      value: val,
    });
  }

  const quantize = (val: number): 0 | 1 | 2 | 3 | 4 => {
    if (val <= 0 || maxVal <= 0) return 0;
    const ratio = val / maxVal;
    if (ratio <= 0.2) return 1;
    if (ratio <= 0.48) return 2;
    if (ratio <= 0.76) return 3;
    return 4;
  };

  const columns: WeekColumn[] = [];
  let prevMonth = -1;
  let activeDays = 0;
  let peakCell: DayCell | null = null;

  for (let w = 0; w < weeksCount; w++) {
    const days: DayCell[] = [];
    for (let d = 0; d < 7; d++) {
      const raw = rawCells[w * 7 + d];
      const cell: DayCell = {
        ...raw,
        level: raw.isFuture ? 0 : quantize(raw.value),
      };
      if (!cell.isFuture && cell.requests > 0) {
        activeDays += 1;
      }
      if (!cell.isFuture && cell.value > 0 && (!peakCell || cell.value > peakCell.value)) {
        peakCell = cell;
      }
      days.push(cell);
    }

    const firstDate = new Date(`${days[0].date}T00:00:00`);
    const month = firstDate.getMonth();
    const showMonth = w === 0 ? firstDate.getDate() <= 18 : month !== prevMonth;
    prevMonth = month;

    columns.push({
      key: days[0].date,
      monthLabel: showMonth ? MONTH_NAMES[month] : "",
      days,
    });
  }

  // Compute current active streak ending today (or yesterday if today has 0 yet)
  let streak = 0;
  const check = new Date(today);
  if ((pointByDate.value.get(toISODate(check))?.requests ?? 0) === 0) {
    check.setDate(check.getDate() - 1);
  }
  while ((pointByDate.value.get(toISODate(check))?.requests ?? 0) > 0) {
    streak += 1;
    check.setDate(check.getDate() - 1);
  }

  return { columns, activeDays, streak, peakCell };
});

const inspectedCell = computed(() => hoveredCell.value ?? selectedCell.value);

function toggleCellSelect(cell: DayCell) {
  if (cell.isFuture) return;
  selectedCell.value = selectedCell.value?.date === cell.date ? null : cell;
}

function cellStyle(level: 0 | 1 | 2 | 3 | 4, isFuture: boolean): Record<string, string> {
  if (isFuture) {
    return {
      backgroundColor: "transparent",
      borderColor: "rgba(39, 39, 42, 0.25)",
    };
  }
  if (level === 0) {
    return {
      backgroundColor: "#141418",
      borderColor: "#1E1E22",
    };
  }

  const rgb = metric.value === "cost" ? "251, 191, 36" : "34, 197, 94";
  const alphas = [0, 0.24, 0.46, 0.72, 0.96];
  const borderAlphas = [0, 0.34, 0.56, 0.82, 1];
  const a = alphas[level];
  const ba = borderAlphas[level];

  return {
    backgroundColor: `rgba(${rgb}, ${a})`,
    borderColor: `rgba(${rgb}, ${ba})`,
    boxShadow: level >= 3 ? `0 0 10px -2px rgba(${rgb}, ${level === 4 ? 0.65 : 0.38})` : "none",
  };
}

function formatCompact(n: number): string {
  if (n >= 1_000_000) return `${(n / 1_000_000).toFixed(1)}M`;
  if (n >= 1_000) return `${(n / 1_000).toFixed(1)}K`;
  return String(n);
}

function formatMetricSummary(cell: DayCell): string {
  if (metric.value === "cost") return `$${cell.cost.toFixed(cell.cost < 0.01 ? 4 : 2)}`;
  if (metric.value === "requests") return `${cell.requests.toLocaleString()} req`;
  return `${formatCompact(cell.totalTokens)} tok`;
}
</script>

<template>
  <section class="rounded-[8px] border border-[#27272A] bg-[#111114] p-4 sm:p-5 space-y-3.5 sm:space-y-4">
    <!-- Header Row -->
    <div class="flex flex-col gap-3 lg:flex-row lg:items-center lg:justify-between">
      <div class="flex flex-wrap items-center gap-2">
        <CalendarDays class="h-4 w-4 text-[#A1A1AA] shrink-0" />
        <h3 class="font-mono text-[12px] font-semibold uppercase tracking-[0.06em] text-[#FAFAFA]">
          activity.heatmap
        </h3>
        <span class="rounded-[4px] border border-[#27272A] bg-[#09090B] px-2 py-0.5 font-mono text-[10px] text-[#A1A1AA] tabular-nums">
          {{ gridData.activeDays }} active {{ gridData.activeDays === 1 ? "day" : "days" }}
        </span>
        <span
          :class="[
            'rounded-[4px] px-2 py-0.5 font-mono text-[10px] tabular-nums',
            gridData.streak > 0 ? 'cs-ambient-ok' : 'cs-ambient-idle',
          ]"
        >
          streak: {{ gridData.streak }}d
        </span>
        <span
          v-if="gridData.peakCell"
          class="hidden sm:inline-flex rounded-[4px] border border-[#27272A] bg-[#09090B] px-2 py-0.5 font-mono text-[10px] text-[#A1A1AA] tabular-nums"
        >
          peak: {{ formatMetricSummary(gridData.peakCell) }} ({{ gridData.peakCell.date }})
        </span>
      </div>

      <!-- Controls: Range Switcher + Metric Switcher -->
      <div class="flex flex-wrap items-center gap-2">
        <div class="inline-flex items-center gap-1 rounded-[6px] border border-[#27272A] bg-[#09090B] p-1 text-[11px]">
          <button
            v-for="rng in ([
              { id: '14w', label: '14W' },
              { id: '26w', label: '6M' },
              { id: '52w', label: '1Y' },
            ] as const)"
            :key="rng.id"
            type="button"
            :class="[
              'h-7 sm:h-6 rounded-[4px] px-2 font-mono font-medium transition-colors cursor-pointer',
              rangePreset === rng.id
                ? 'bg-[#27272A] text-[#FAFAFA] font-semibold'
                : 'text-[#71717A] hover:text-[#FAFAFA]',
            ]"
            @click="rangePreset = rng.id"
          >
            {{ rng.label }}
          </button>
        </div>

        <div class="inline-flex items-center gap-1 rounded-[6px] border border-[#27272A] bg-[#09090B] p-1 text-[11px]">
          <button
            v-for="tab in ([
              { id: 'tokens', label: 'Tokens' },
              { id: 'requests', label: 'Requests' },
              { id: 'cost', label: 'Cost' },
            ] as const)"
            :key="tab.id"
            type="button"
            :class="[
              'h-7 sm:h-6 rounded-[4px] px-2.5 font-mono font-medium transition-colors cursor-pointer',
              metric === tab.id
                ? 'bg-[#F4F4F5] text-[#09090B] font-semibold'
                : 'text-[#A1A1AA] hover:text-[#FAFAFA]',
            ]"
            @click="metric = tab.id"
          >
            {{ tab.label }}
          </button>
        </div>
      </div>
    </div>

    <!-- Responsive Calendar Heatmap Grid (Fixed Day Gutter + Scrollable Week Columns) -->
    <div class="rounded-[6px] border border-[#1E1E22] bg-[#09090B] p-3 sm:p-3.5">
      <div class="mx-auto flex w-full max-w-fit items-start gap-2.5">
        <!-- Fixed Left Day-of-Week Gutter (never floats over scrolled squares) -->
        <div class="flex shrink-0 flex-col gap-1.5 select-none">
          <div class="h-[14px] font-mono text-[10px] leading-[14px]" aria-hidden="true">&nbsp;</div>
          <div class="grid grid-rows-7 gap-[3px] sm:gap-[4px] font-mono text-[10px] text-[#71717A]">
            <span class="flex h-[14px] sm:h-[13px] items-center leading-none">Mon</span>
            <span class="h-[14px] sm:h-[13px]" aria-hidden="true" />
            <span class="flex h-[14px] sm:h-[13px] items-center leading-none">Wed</span>
            <span class="h-[14px] sm:h-[13px]" aria-hidden="true" />
            <span class="flex h-[14px] sm:h-[13px] items-center leading-none">Fri</span>
            <span class="h-[14px] sm:h-[13px]" aria-hidden="true" />
            <span class="flex h-[14px] sm:h-[13px] items-center leading-none">Sun</span>
          </div>
        </div>

        <!-- Scrollable Month Labels + Weekly Columns -->
        <div
          ref="scrollContainerRef"
          class="min-w-0 flex-1 overflow-x-auto pb-1"
          @mouseleave="hoveredCell = null"
        >
          <div class="flex w-fit flex-col gap-1.5">
            <!-- Month Labels -->
            <div class="flex h-[14px] items-center gap-[3px] sm:gap-[4px] font-mono text-[10px] leading-[14px] text-[#71717A]">
              <span
                v-for="col in gridData.columns"
                :key="`m-${col.key}`"
                class="w-[14px] sm:w-[13px] shrink-0 overflow-visible whitespace-nowrap"
              >
                {{ col.monthLabel }}
              </span>
            </div>

            <!-- Weekly Columns -->
            <div class="flex gap-[3px] sm:gap-[4px]">
              <div
                v-for="col in gridData.columns"
                :key="col.key"
                class="grid shrink-0 grid-rows-7 gap-[3px] sm:gap-[4px]"
              >
                <button
                  v-for="cell in col.days"
                  :key="cell.date"
                  type="button"
                  :disabled="cell.isFuture"
                  :style="cellStyle(cell.level, cell.isFuture)"
                  :aria-label="`${cell.date}: ${cell.requests} requests, ${cell.totalTokens} tokens`"
                  :class="[
                    'h-[14px] w-[14px] sm:h-[13px] sm:w-[13px] rounded-[2.5px] border transition-transform duration-100 hover:scale-125 focus:outline-none focus-visible:ring-1 focus-visible:ring-[#FAFAFA] disabled:pointer-events-none cursor-pointer',
                    selectedCell?.date === cell.date ? 'ring-1 ring-[#FAFAFA] scale-110' : '',
                  ]"
                  @click="toggleCellSelect(cell)"
                  @mouseenter="hoveredCell = cell"
                  @focus="hoveredCell = cell"
                  @blur="hoveredCell = hoveredCell?.date === cell.date ? null : hoveredCell"
                />
              </div>
            </div>
          </div>
        </div>
      </div>
    </div>

    <!-- Bottom Bar: Fixed-height Single-line on Desktop (no wrapping glitch when hovering cells) -->
    <div class="flex flex-col gap-2 sm:flex-row sm:flex-nowrap sm:items-center sm:justify-between sm:gap-4 font-mono text-[11px]">
      <div class="min-w-0 flex-1 min-h-[20px] flex items-center">
        <div
          v-if="inspectedCell && !inspectedCell.isFuture"
          class="flex flex-wrap sm:flex-nowrap items-center gap-x-3 gap-y-1 truncate tabular-nums"
        >
          <span class="shrink-0 font-semibold text-[#FAFAFA]">{{ inspectedCell.date }}</span>
          <span class="shrink-0 text-[#A1A1AA]">
            req: <strong class="text-[#FAFAFA]">{{ inspectedCell.requests.toLocaleString() }}</strong>
          </span>
          <span class="shrink-0 text-[#FB923C]">in: {{ formatCompact(inspectedCell.promptTokens) }}</span>
          <span class="shrink-0 text-[#4ADE80]">out: {{ formatCompact(inspectedCell.completionTokens) }}</span>
          <span class="shrink-0 text-[#FBBF24]">${{ inspectedCell.cost.toFixed(4) }}</span>
        </div>
        <div v-else class="truncate text-[#71717A]">
          Ketuk atau arahkan kursor ke kotak tanggal ({{ visibleWeeks }} minggu).
        </div>
      </div>

      <div class="flex shrink-0 items-center gap-1.5 self-end sm:self-auto text-[10px] text-[#71717A] whitespace-nowrap">
        <span>Less</span>
        <span
          v-for="lvl in ([0, 1, 2, 3, 4] as const)"
          :key="`leg-${lvl}`"
          class="inline-block h-[11px] w-[11px] rounded-[2px] border"
          :style="cellStyle(lvl, false)"
        />
        <span>More</span>
      </div>
    </div>
  </section>
</template>
