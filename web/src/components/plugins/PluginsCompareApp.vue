<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from "vue";
import {
  Check,
  Copy,
  Play,
  Plus,
  Square,
  Swords,
  Trash2,
  Trophy,
} from "@lucide/vue";
import { apiFetch } from "@/lib/api";
import { streamDashboardChat, type ChatUsageDTO } from "@/lib/chatStream";
import ProviderModelPickerModal from "@/components/ProviderModelPickerModal.vue";

interface PricingEntry {
  inputPer1M: number;
  outputPer1M: number;
}

interface ArenaSlotResult {
  loading: boolean;
  ok: boolean;
  kind: "idle" | "text" | "thinking" | "empty" | "error";
  content: string;
  thinking: string;
  ms: number | null;
  ttftMs: number | null;
  usage: ChatUsageDTO | null;
  cost: number | null;
  stopped: boolean;
}

function emptyResult(): ArenaSlotResult {
  return {
    loading: false,
    ok: false,
    kind: "idle",
    content: "",
    thinking: "",
    ms: null,
    ttftMs: null,
    usage: null,
    cost: null,
    stopped: false,
  };
}

const MAX_SLOTS = 4;
const slots = ref<string[]>(["", ""]);
const results = ref<ArenaSlotResult[]>([emptyResult(), emptyResult()]);
const prompt = ref("");
const pickerSlotIndex = ref<number | null>(null);
const winnerIndex = ref<number | null>(null);
const copiedIndex = ref<number | null>(null);
const showThinkingMap = ref<Record<number, boolean>>({});
const pricingMap = ref<Record<string, Record<string, PricingEntry>>>({});

const controllers = new Map<number, AbortController>();
let currentRunId = 0;

const anyLoading = computed(() => results.value.some((r) => r.loading));
const hasAnySelectedModel = computed(() => slots.value.some((s) => s.trim().length > 0));

const gridColsClass = computed(() => {
  if (slots.value.length === 1) return "grid-cols-1";
  if (slots.value.length === 2) return "grid-cols-1 lg:grid-cols-2";
  if (slots.value.length === 3) return "grid-cols-1 md:grid-cols-2 xl:grid-cols-3";
  return "grid-cols-1 md:grid-cols-2";
});

function computeEstimatedCost(modelStr: string, usage: ChatUsageDTO | null): number | null {
  if (!usage) return null;
  const trimmed = modelStr.trim();
  const slashIdx = trimmed.indexOf("/");
  if (slashIdx <= 0) return null;
  const prov = trimmed.slice(0, slashIdx).toLowerCase();
  const mdl = trimmed.slice(slashIdx + 1).toLowerCase();
  const provPrices = pricingMap.value[prov];
  if (!provPrices) return null;
  const entry = provPrices[mdl] || provPrices["*"];
  if (!entry) return null;
  const inTok = usage.prompt_tokens ?? 0;
  const outTok = usage.completion_tokens ?? 0;
  return (inTok * entry.inputPer1M + outTok * entry.outputPer1M) / 1_000_000;
}

function formatCost(cost: number | null): string {
  if (cost === null || Number.isNaN(cost)) return "–";
  if (cost >= 0.01) return `$${cost.toFixed(2)}`;
  if (cost === 0) return "$0.00";
  if (cost < 0.0001) return `$${cost.toExponential(1)}`;
  return `$${cost.toFixed(4)}`;
}

function addSlot() {
  if (slots.value.length >= MAX_SLOTS || anyLoading.value) return;
  slots.value = [...slots.value, ""];
  results.value = [...results.value, emptyResult()];
}

function removeSlot(idx: number) {
  if (slots.value.length <= 1 || anyLoading.value) return;
  slots.value = slots.value.filter((_, i) => i !== idx);
  results.value = results.value.filter((_, i) => i !== idx);
  if (winnerIndex.value === idx) winnerIndex.value = null;
}

function stopBattle() {
  currentRunId += 1;
  for (const ctrl of controllers.values()) {
    ctrl.abort();
  }
  controllers.clear();
  results.value = results.value.map((r) =>
    r.loading
      ? {
          ...r,
          loading: false,
          ok: true,
          kind: r.content ? "text" : r.thinking ? "thinking" : "empty",
          stopped: true,
        }
      : r,
  );
}

async function runBattle() {
  if (!prompt.value.trim() || !hasAnySelectedModel.value || anyLoading.value) return;
  const runId = ++currentRunId;
  winnerIndex.value = null;
  showThinkingMap.value = {};
  results.value = slots.value.map((m) =>
    m.trim()
      ? {
          ...emptyResult(),
          loading: true,
          kind: "text",
        }
      : emptyResult(),
  );

  await Promise.all(
    slots.value.map(async (modelStr, idx) => {
      const targetModel = modelStr.trim();
      if (!targetModel) return;
      const ctrl = new AbortController();
      controllers.set(idx, ctrl);
      const started = Date.now();
      try {
        const res = await streamDashboardChat({
          model: targetModel,
          messages: [{ role: "user", content: prompt.value }],
          signal: ctrl.signal,
          onDelta: (chunk) => {
            if (currentRunId !== runId) return;
            const prev = results.value[idx];
            if (!prev) return;
            const next = [...results.value];
            next[idx] = {
              ...prev,
              kind: "text",
              content: prev.content + chunk,
            };
            results.value = next;
          },
          onThinking: (chunk) => {
            if (currentRunId !== runId) return;
            const prev = results.value[idx];
            if (!prev) return;
            const next = [...results.value];
            next[idx] = {
              ...prev,
              thinking: prev.thinking + chunk,
            };
            results.value = next;
          },
        });
        if (currentRunId !== runId) return;
        const next = [...results.value];
        next[idx] = {
          loading: false,
          ok: true,
          kind: res.kind,
          content: res.text,
          thinking: res.thinking,
          ms: res.ms,
          ttftMs: res.ttftMs,
          usage: res.usage,
          cost: computeEstimatedCost(targetModel, res.usage),
          stopped: false,
        };
        results.value = next;
      } catch (err) {
        if (currentRunId !== runId) return;
        const isAbort = err instanceof Error && err.name === "AbortError";
        const prev = results.value[idx] ?? emptyResult();
        const next = [...results.value];
        if (isAbort) {
          next[idx] = {
            ...prev,
            loading: false,
            ok: true,
            stopped: true,
            ms: Date.now() - started,
          };
        } else {
          next[idx] = {
            ...prev,
            loading: false,
            ok: false,
            kind: "error",
            content: err instanceof Error ? err.message : "Gagal menghubungi model.",
            ms: Date.now() - started,
          };
        }
        results.value = next;
      } finally {
        if (controllers.get(idx) === ctrl) {
          controllers.delete(idx);
        }
      }
    }),
  );
}

async function copyOutput(idx: number) {
  const txt = results.value[idx]?.content || results.value[idx]?.thinking || "";
  if (!txt) return;
  try {
    await navigator.clipboard.writeText(txt);
    copiedIndex.value = idx;
    window.setTimeout(() => {
      if (copiedIndex.value === idx) copiedIndex.value = null;
    }, 1800);
  } catch {
    // ignore
  }
}

onMounted(async () => {
  try {
    const res = await apiFetch<{ pricing?: Record<string, Record<string, PricingEntry>> }>("/api/pricing");
    pricingMap.value = res.pricing ?? {};
  } catch {
    // optional pricing overlay
  }
});

onBeforeUnmount(() => {
  for (const ctrl of controllers.values()) {
    ctrl.abort();
  }
  controllers.clear();
});
</script>

<template>
  <div class="space-y-4">
    <!-- Arena Prompt Input Header -->
    <section class="rounded-[8px] border border-[#27272A] bg-[#111114] p-4 space-y-3">
      <div class="flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between">
        <div class="flex items-center gap-2">
          <Swords class="h-4 w-4 text-[#F97316]" />
          <h3 class="font-display text-[15px] font-semibold text-[#FAFAFA]">Compare Models</h3>
          <span class="rounded-[4px] border border-[#27272A] bg-[#09090B] px-1.5 py-0.5 font-mono text-[10px] text-[#A1A1AA]">
            Hingga {{ MAX_SLOTS }} Model Paralel
          </span>
        </div>

        <div class="flex items-center gap-2">
          <button
            v-if="slots.length < MAX_SLOTS"
            type="button"
            class="cs-btn cs-btn-ghost h-8 px-2.5 text-[11.5px]"
            :disabled="anyLoading"
            @click="addSlot"
          >
            <Plus class="h-3.5 w-3.5" />
            <span>Tambah Slot ({{ slots.length }}/{{ MAX_SLOTS }})</span>
          </button>
        </div>
      </div>

      <div class="space-y-2">
        <textarea
          v-model="prompt"
          rows="3"
          placeholder="Tulis prompt untuk diuji ke semua slot model secara paralel... (Ctrl+Enter untuk menjalankan)"
          class="w-full resize-y rounded-[6px] border border-[#27272A] bg-[#0B0B0E] px-3 py-2.5 text-[13px] text-[#FAFAFA] placeholder:text-[#52525B] focus:border-[#F97316] focus:outline-none"
          @keydown.ctrl.enter.prevent="runBattle"
          @keydown.meta.enter.prevent="runBattle"
        />

        <div class="flex flex-wrap items-center justify-between gap-2">
          <p class="font-mono text-[11px] text-[#71717A]">
            Menggunakan streaming <code class="text-[#A1A1AA]">/api/dashboard/chat/completions</code> sehingga aktif bersama Plugin, Bypass, dan Usage Telemetry.
          </p>

          <div class="flex items-center gap-2">
            <button
              v-if="anyLoading"
              type="button"
              class="inline-flex h-8 items-center gap-1.5 rounded-[6px] border border-[#7F1D1D] bg-[#EF4444]/15 px-3 text-[12px] font-semibold text-[#FCA5A5] hover:bg-[#EF4444]/25 cursor-pointer"
              @click="stopBattle"
            >
              <Square class="h-3 w-3 fill-current" />
              <span>Stop Semua</span>
            </button>
            <button
              v-else
              type="button"
              :disabled="!prompt.trim() || !hasAnySelectedModel"
              class="inline-flex h-8 items-center gap-1.5 rounded-[6px] bg-[#F97316] px-4 text-[12px] font-semibold text-[#09090B] hover:bg-[#FB923C] disabled:opacity-45 cursor-pointer transition-colors"
              @click="runBattle"
            >
              <Play class="h-3.5 w-3.5 fill-current" />
              <span>Jalankan Compare</span>
            </button>
          </div>
        </div>
      </div>
    </section>

    <!-- Parallel Contender Cards -->
    <section :class="['grid gap-4', gridColsClass]">
      <article
        v-for="(modelStr, idx) in slots"
        :key="idx"
        :class="[
          'flex min-h-[300px] flex-col rounded-[8px] border bg-[#111114] p-3.5 transition-colors',
          winnerIndex === idx ? 'border-[#22C55E]' : 'border-[#27272A]',
        ]"
      >
        <!-- Slot Header / Model Picker -->
        <div class="flex items-center justify-between gap-2 border-b border-[#1E1E22] pb-2.5">
          <div class="flex min-w-0 flex-1 items-center gap-2">
            <span class="rounded-[4px] border border-[#27272A] bg-[#09090B] px-1.5 py-0.5 font-mono text-[10px] text-[#71717A]">
              #{{ idx + 1 }}
            </span>
            <button
              type="button"
              :disabled="anyLoading"
              class="flex min-w-0 flex-1 items-center justify-between rounded-[6px] border border-[#27272A] bg-[#0B0B0E] px-2.5 py-1.5 text-left font-mono text-[12px] hover:border-[#3F3F46] cursor-pointer disabled:opacity-60"
              @click="pickerSlotIndex = idx"
            >
              <span :class="['truncate', modelStr ? 'text-[#FAFAFA]' : 'text-[#71717A]']">
                {{ modelStr || "Pilih model atau combo..." }}
              </span>
              <span class="ml-2 shrink-0 text-[10px] text-[#F97316]">Pilih</span>
            </button>
          </div>

          <div class="flex items-center gap-1 shrink-0">
            <button
              v-if="results[idx]?.ok && results[idx]?.content"
              type="button"
              :class="[
                'inline-flex h-7 w-7 items-center justify-center rounded-[5px] border cursor-pointer transition-colors',
                winnerIndex === idx
                  ? 'border-[#22C55E]/40 bg-[#22C55E]/15 text-[#4ADE80]'
                  : 'border-[#27272A] bg-[#0B0B0E] text-[#71717A] hover:text-[#FAFAFA]',
              ]"
              title="Tandai sebagai jawaban terbaik"
              @click="winnerIndex = winnerIndex === idx ? null : idx"
            >
              <Trophy class="h-3.5 w-3.5" />
            </button>
            <button
              v-if="results[idx]?.content"
              type="button"
              class="inline-flex h-7 w-7 items-center justify-center rounded-[5px] border border-[#27272A] bg-[#0B0B0E] text-[#71717A] hover:text-[#FAFAFA] cursor-pointer"
              title="Salin jawaban"
              @click="copyOutput(idx)"
            >
              <Check v-if="copiedIndex === idx" class="h-3.5 w-3.5 text-[#4ADE80]" />
              <Copy v-else class="h-3.5 w-3.5" />
            </button>
            <button
              v-if="slots.length > 1"
              type="button"
              :disabled="anyLoading"
              class="inline-flex h-7 w-7 items-center justify-center rounded-[5px] border border-[#27272A] bg-[#0B0B0E] text-[#71717A] hover:text-[#FCA5A5] cursor-pointer disabled:opacity-40"
              title="Hapus slot"
              @click="removeSlot(idx)"
            >
              <Trash2 class="h-3.5 w-3.5" />
            </button>
          </div>
        </div>

        <!-- Thinking / Reasoning Drawer -->
        <div v-if="results[idx]?.thinking" class="mt-2.5 rounded-[6px] border border-[#27272A] bg-[#0B0B0E]">
          <button
            type="button"
            class="flex w-full items-center justify-between px-2.5 py-1.5 font-mono text-[10.5px] text-[#A1A1AA] hover:text-[#FAFAFA] cursor-pointer"
            @click="showThinkingMap[idx] = !showThinkingMap[idx]"
          >
            <span>Reasoning ({{ results[idx].thinking.length.toLocaleString() }} chars)</span>
            <span>{{ showThinkingMap[idx] ? "Tutup" : "Lihat" }}</span>
          </button>
          <pre
            v-if="showThinkingMap[idx]"
            class="max-h-40 overflow-y-auto border-t border-[#1E1E22] p-2.5 whitespace-pre-wrap font-mono text-[11px] text-[#71717A]"
          >{{ results[idx].thinking }}</pre>
        </div>

        <!-- Output Body -->
        <div class="mt-3 flex-1 overflow-y-auto rounded-[6px] border border-[#1E1E22] bg-[#09090B] p-3">
          <div
            v-if="results[idx]?.kind === 'error'"
            class="font-mono text-[12px] text-[#FCA5A5] whitespace-pre-wrap"
          >
            {{ results[idx].content }}
          </div>
          <div
            v-else-if="results[idx]?.content"
            class="text-[13px] leading-relaxed text-[#E4E4E7] whitespace-pre-wrap"
          >{{ results[idx].content }}</div>
          <div
            v-else-if="results[idx]?.loading"
            class="font-mono text-[12px] text-[#71717A] animate-pulse"
          >
            Menunggu respons stream dari {{ modelStr }}...
          </div>
          <div v-else class="font-mono text-[12px] text-[#52525B]">
            {{ modelStr ? "Siap diuji. Masukkan prompt di atas lalu jalankan Compare." : "Pilih model terlebih dahulu." }}
          </div>
        </div>

        <!-- Slot Footer Metrics -->
        <div class="mt-2.5 flex flex-wrap items-center justify-between gap-2 font-mono text-[10.5px] text-[#71717A] tabular-nums">
          <div class="flex items-center gap-3">
            <span>TTFT: {{ results[idx]?.ttftMs != null ? `${results[idx].ttftMs}ms` : "–" }}</span>
            <span>Total: {{ results[idx]?.ms != null ? `${results[idx].ms}ms` : "–" }}</span>
            <span v-if="results[idx]?.usage?.total_tokens">
              {{ results[idx].usage?.total_tokens?.toLocaleString() }} tok
            </span>
          </div>
          <div class="flex items-center gap-2">
            <span v-if="results[idx]?.stopped" class="text-[#FBBF24]">Stopped</span>
            <span>Cost: {{ formatCost(results[idx]?.cost ?? null) }}</span>
          </div>
        </div>
      </article>
    </section>

    <ProviderModelPickerModal
      :open="pickerSlotIndex !== null"
      mode="single"
      :model-value="pickerSlotIndex !== null ? slots[pickerSlotIndex] || '' : ''"
      include-combos
      title="Pilih Model untuk Slot Arena"
      @update:open="(v: boolean) => { if (!v) pickerSlotIndex = null; }"
      @update:model-value="(val: string) => { if (pickerSlotIndex !== null) slots[pickerSlotIndex] = val; }"
    />
  </div>
</template>
