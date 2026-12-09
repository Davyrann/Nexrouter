<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from "vue";
import {
  Check,
  Copy,
  Download,
  FileText,
  Sparkles,
  Square,
  Trash2,
} from "@lucide/vue";
import { streamDashboardChat } from "@/lib/chatStream";
import ProviderModelPickerModal from "@/components/ProviderModelPickerModal.vue";

const STORAGE_KEY = "prd-builder-draft-v1";

interface PrdDraft {
  model: string;
  prompt: string;
  document: string;
  updatedAt: string | null;
}

function loadDraft(): PrdDraft | null {
  if (typeof window === "undefined") return null;
  try {
    const raw = window.localStorage.getItem(STORAGE_KEY);
    if (!raw) return null;
    const parsed = JSON.parse(raw) as Partial<PrdDraft>;
    if (!parsed || typeof parsed !== "object") return null;
    return {
      model: typeof parsed.model === "string" ? parsed.model : "",
      prompt: typeof parsed.prompt === "string" ? parsed.prompt : "",
      document: typeof parsed.document === "string" ? parsed.document : "",
      updatedAt: typeof parsed.updatedAt === "string" ? parsed.updatedAt : null,
    };
  } catch {
    return null;
  }
}

function saveDraft(draft: Omit<PrdDraft, "updatedAt">) {
  if (typeof window === "undefined") return;
  try {
    window.localStorage.setItem(
      STORAGE_KEY,
      JSON.stringify({
        ...draft,
        updatedAt: new Date().toISOString(),
      }),
    );
  } catch {
    // ignore storage quota errors
  }
}

function buildPrdPrompt(userPrompt: string): string {
  return [
    "You are writing a complete PRD (Product Requirements Document) in one pass.",
    "",
    "Request from the user:",
    userPrompt.trim() || "(no request given)",
    "",
    "Cover these sections, in this order, using headings:",
    "1. Overview - what is being built and why it matters now",
    "2. Problem & background - who hits this problem, how often, what they do today",
    "3. Goals - 3-5 measurable outcomes",
    "4. Users - who uses it, in what situation, with what alternative today",
    "5. Features - each feature as a bullet with a priority (Must / Should / Nice)",
    "6. Non-goals - explicitly out of scope, with a one-line reason each",
    "7. Technical constraints - platform, data, performance, security",
    "8. Success criteria - checkboxes someone else can verify without asking you",
    "9. Risks & open questions - what could block this, what still needs a decision",
    "",
    "Rules:",
    "- Write section titles and body in the same language as the user's request.",
    "- No preamble, no closing summary. Start at the Overview heading.",
    "- Do not invent requirements the user did not ask for; where a detail is missing, write it as an open question in section 9 instead of guessing.",
    "- Markdown only. No code fences except where a spec genuinely needs one.",
    "- Target 400-700 words: complete, not padded.",
  ].join("\n");
}

const restored = loadDraft();
const model = ref(restored?.model ?? "");
const prompt = ref(restored?.prompt ?? "");
const documentText = ref(restored?.document ?? "");
const showModelPicker = ref(false);
const generating = ref(false);
const error = ref<string | null>(null);
const copied = ref(false);

let activeController: AbortController | null = null;
let autosaveTimer: number | null = null;

const wordCount = computed(() => {
  const words = documentText.value.trim().split(/\s+/).filter(Boolean);
  return documentText.value.trim() ? words.length : 0;
});

watch([model, prompt, documentText], ([m, p, d]) => {
  if (autosaveTimer !== null) window.clearTimeout(autosaveTimer);
  if (!m && !p.trim() && !d.trim()) return;
  autosaveTimer = window.setTimeout(() => {
    saveDraft({ model: m, prompt: p, document: d });
  }, 600);
});

async function generatePrd() {
  error.value = null;
  if (!model.value.trim()) {
    error.value = "Pilih model terlebih dahulu.";
    return;
  }
  if (!prompt.value.trim()) {
    error.value = "Jelaskan ide produk/fitur yang ingin dibuatkan PRD terlebih dahulu.";
    return;
  }

  generating.value = true;
  documentText.value = "";
  const ctrl = new AbortController();
  activeController = ctrl;

  try {
    const res = await streamDashboardChat({
      model: model.value.trim(),
      messages: [{ role: "user", content: buildPrdPrompt(prompt.value) }],
      maxTokens: 3200,
      signal: ctrl.signal,
      onDelta: (chunk) => {
        documentText.value += chunk;
      },
    });
    if (res.text) {
      documentText.value = res.text;
    }
  } catch (err) {
    if (!(err instanceof Error && err.name === "AbortError")) {
      error.value = err instanceof Error ? err.message : "Gagal menghasilkan PRD dari model.";
    }
  } finally {
    if (activeController === ctrl) activeController = null;
    generating.value = false;
  }
}

function stopGeneration() {
  activeController?.abort();
}

async function copyMarkdown() {
  if (!documentText.value) return;
  try {
    await navigator.clipboard.writeText(documentText.value);
    copied.value = true;
    window.setTimeout(() => {
      copied.value = false;
    }, 1800);
  } catch {
    // ignore
  }
}

function downloadMarkdown() {
  if (!documentText.value) return;
  const slug =
    prompt.value
      .toLowerCase()
      .replace(/[^a-z0-9]+/g, "-")
      .replace(/^-+|-+$/g, "")
      .split("-")
      .slice(0, 6)
      .join("-")
      .slice(0, 48) || "prd";
  const blob = new Blob([documentText.value], { type: "text/markdown" });
  const url = URL.createObjectURL(blob);
  const a = window.document.createElement("a");
  a.href = url;
  a.download = `${slug}.md`;
  window.document.body.appendChild(a);
  a.click();
  window.document.body.removeChild(a);
  URL.revokeObjectURL(url);
}

function clearDraft() {
  if (typeof window !== "undefined") {
    try {
      window.localStorage.removeItem(STORAGE_KEY);
    } catch {
      // ignore
    }
  }
  prompt.value = "";
  documentText.value = "";
  error.value = null;
}

onBeforeUnmount(() => {
  activeController?.abort();
  if (autosaveTimer !== null) window.clearTimeout(autosaveTimer);
});
</script>

<template>
  <div class="space-y-4">
    <!-- Top Header & Controls -->
    <section class="rounded-[8px] border border-[#27272A] bg-[#111114] p-4 space-y-3">
      <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
        <div class="flex items-center gap-2">
          <FileText class="h-4 w-4 text-[#F97316]" />
          <div>
            <h3 class="font-display text-[15px] font-semibold text-[#FAFAFA]">PRD Builder</h3>
            <p class="text-[12px] text-[#71717A]">
              Susun dokumen PRD 9-bagian secara one-shot dengan streaming ke editor Markdown & autosave lokal.
            </p>
          </div>
        </div>

        <div class="flex flex-wrap items-center gap-2">
          <button
            type="button"
            class="flex h-8 w-full sm:w-auto sm:min-w-[200px] max-w-full items-center justify-between gap-2 rounded-[6px] border border-[#27272A] bg-[#0B0B0E] px-3 font-mono text-[11.5px] hover:border-[#3F3F46] cursor-pointer"
            @click="showModelPicker = true"
          >
            <span :class="['truncate', model ? 'text-[#FAFAFA]' : 'text-[#71717A]']">
              {{ model || "Pilih model atau combo..." }}
            </span>
            <span class="shrink-0 text-[10px] text-[#F97316]">Model</span>
          </button>

          <button
            v-if="generating"
            type="button"
            class="inline-flex h-8 items-center gap-1.5 rounded-[6px] border border-[#7F1D1D] bg-[#EF4444]/15 px-3 text-[12px] font-semibold text-[#FCA5A5] hover:bg-[#EF4444]/25 cursor-pointer"
            @click="stopGeneration"
          >
            <Square class="h-3 w-3 fill-current" />
            <span>Stop</span>
          </button>
          <button
            v-else
            type="button"
            :disabled="!model || !prompt.trim()"
            class="inline-flex h-8 items-center gap-1.5 rounded-[6px] bg-[#F97316] px-3.5 text-[12px] font-semibold text-[#09090B] hover:bg-[#FB923C] disabled:opacity-45 cursor-pointer"
            @click="generatePrd"
          >
            <Sparkles class="h-3.5 w-3.5" />
            <span>Generate PRD</span>
          </button>
        </div>
      </div>

      <div
        v-if="error"
        class="rounded-[6px] border border-[#7F1D1D] bg-[#450A0A]/40 px-3 py-2 text-[12px] text-[#FCA5A5]"
      >
        {{ error }}
      </div>
    </section>

    <!-- 2-Pane Split: Brief Prompt & Generated PRD Markdown -->
    <section class="grid grid-cols-1 gap-4 lg:grid-cols-12">
      <div class="flex flex-col rounded-[8px] border border-[#27272A] bg-[#111114] p-4 space-y-3 lg:col-span-5">
        <div class="flex items-center justify-between">
          <span class="font-mono text-[11px] uppercase tracking-wider text-[#A1A1AA]">
            Product Brief / Ide
          </span>
          <button
            type="button"
            class="inline-flex items-center gap-1 font-mono text-[11px] text-[#71717A] hover:text-[#FCA5A5] cursor-pointer"
            @click="clearDraft"
          >
            <Trash2 class="h-3 w-3" />
            <span>Reset Draft</span>
          </button>
        </div>

        <textarea
          v-model="prompt"
          rows="14"
          placeholder="Contoh: Buatkan sistem antrean webhook multi-tenant dengan retry exponential backoff, dead-letter inspector, dan dashboard metrik pengiriman..."
          class="flex-1 resize-y rounded-[6px] border border-[#27272A] bg-[#0B0B0E] p-3 text-[13px] leading-relaxed text-[#FAFAFA] placeholder:text-[#52525B] focus:border-[#F97316] focus:outline-none"
          @keydown.ctrl.enter.prevent="generatePrd"
        />

        <p class="font-mono text-[11px] text-[#71717A]">
          Bahasa output otomatis mengikuti bahasa prompt Anda (Ctrl+Enter untuk generate).
        </p>
      </div>

      <div class="flex flex-col rounded-[8px] border border-[#27272A] bg-[#111114] p-4 space-y-3 lg:col-span-7">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <div class="flex items-center gap-2">
            <span class="font-mono text-[11px] uppercase tracking-wider text-[#A1A1AA]">
              PRD Markdown Document
            </span>
            <span class="rounded-[4px] border border-[#27272A] bg-[#09090B] px-1.5 py-0.5 font-mono text-[10px] text-[#71717A]">
              {{ wordCount }} kata
            </span>
          </div>

          <div class="flex items-center gap-1.5">
            <button
              type="button"
              :disabled="!documentText"
              class="cs-btn cs-btn-ghost h-7 px-2.5 text-[11px]"
              @click="copyMarkdown"
            >
              <Check v-if="copied" class="h-3.5 w-3.5 text-[#4ADE80]" />
              <Copy v-else class="h-3.5 w-3.5" />
              <span>{{ copied ? "Disalin" : "Copy .md" }}</span>
            </button>
            <button
              type="button"
              :disabled="!documentText"
              class="cs-btn cs-btn-ghost h-7 px-2.5 text-[11px]"
              @click="downloadMarkdown"
            >
              <Download class="h-3.5 w-3.5" />
              <span>Download</span>
            </button>
          </div>
        </div>

        <textarea
          v-model="documentText"
          rows="16"
          :placeholder="generating ? 'Sedang menyusun dokumen PRD...' : 'Hasil PRD lengkap (9 bagian) akan mengalir langsung ke editor ini dan bisa diedit bebas.'"
          class="flex-1 resize-y rounded-[6px] border border-[#27272A] bg-[#09090B] p-3.5 font-mono text-[12px] leading-relaxed text-[#E4E4E7] placeholder:text-[#52525B] focus:border-[#F97316] focus:outline-none"
        />
      </div>
    </section>

    <ProviderModelPickerModal
      :open="showModelPicker"
      mode="single"
      :model-value="model"
      include-combos
      title="Pilih Model untuk PRD Builder"
      @update:open="(v: boolean) => { showModelPicker = v; }"
      @update:model-value="(val: string) => { model = val; }"
    />
  </div>
</template>
