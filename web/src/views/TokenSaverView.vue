<script setup lang="ts">
import { onMounted, ref } from "vue";
import {
  Database,
  Flame,
  PiggyBank,
  Plus,
  RefreshCw,
  Scissors,
  ShieldAlert,
  Terminal,
  Trash2,
  Zap,
} from "@lucide/vue";
import { apiFetch, type GatewaySettings } from "@/lib/api";

interface CacheStatsDTO {
  hits?: number;
  exactHits?: number;
  semanticHits?: number;
  misses?: number;
  cacheHits?: number;
  cacheMisses?: number;
  entries?: number;
  size?: number;
  savedPromptTokens?: number;
  rtkSavedTokens?: number;
  pruningSavedTokens?: number;
}

interface GuardrailPolicyDTO {
  id: string;
  name: string;
  action: string;
  detector: string;
  pattern?: string;
  label?: string;
  enabled: boolean;
}

const PRUNING_PRESETS = [
  { id: "aggressive", label: "Aggressive", maxMessages: 10, desc: "Simpan 10 pesan terakhir" },
  { id: "balanced", label: "Balanced", maxMessages: 20, desc: "Simpan 20 pesan terakhir" },
  { id: "full", label: "Full", maxMessages: 40, desc: "Simpan 40 pesan terakhir" },
];

const LEVEL_OPTIONS = [
  { id: "lite", label: "Lite", desc: "Ringan, mempertahankan struktur kalimat" },
  { id: "full", label: "Full", desc: "Kompresi standar hemat token" },
  { id: "ultra", label: "Ultra", desc: "Sangat ringkas & telegrafis" },
];

const loading = ref(true);
const saving = ref(false);
const error = ref<string | null>(null);
const settings = ref<Partial<GatewaySettings>>({
  rtkEnabled: true,
  contextPruningEnabled: false,
  contextPruningLevel: "full",
  maxMessagesLimit: 40,
  semanticCacheEnabled: false,
  semanticCacheTtlSec: 300,
  semanticCacheMaxEntries: 500,
  cavemanEnabled: false,
  cavemanLevel: "full",
  ponytailEnabled: false,
  ponytailLevel: "full",
  guardrailsEnabled: false,
});
const cacheStats = ref<CacheStatsDTO>({});
const guardrails = ref<GuardrailPolicyDTO[]>([]);
const newPolicy = ref({ name: "", detector: "pii", action: "mask", pattern: "" });
const addingPolicy = ref(false);
const clearingCache = ref(false);

async function loadAll() {
  loading.value = true;
  error.value = null;
  try {
    const [sRes, cRes, gRes] = await Promise.all([
      apiFetch<{ settings: GatewaySettings }>("/api/settings"),
      apiFetch<CacheStatsDTO>("/api/token-saver/cache-stats").catch(() => ({})),
      apiFetch<{ policies?: GuardrailPolicyDTO[] }>("/api/guardrails").catch(() => ({ policies: [] })),
    ]);
    settings.value = sRes.settings;
    cacheStats.value = cRes;
    guardrails.value = gRes.policies ?? [];
  } catch (err) {
    error.value = err instanceof Error ? err.message : "Gagal memuat pengaturan Token Saver";
  } finally {
    loading.value = false;
  }
}

async function patchSettings(patch: Partial<GatewaySettings>) {
  settings.value = { ...settings.value, ...patch };
  saving.value = true;
  error.value = null;
  try {
    const res = await apiFetch<{ settings: GatewaySettings }>("/api/settings", {
      method: "PATCH",
      body: JSON.stringify(patch),
    });
    settings.value = res.settings;
  } catch (err) {
    error.value = err instanceof Error ? err.message : "Gagal memperbarui pengaturan";
  } finally {
    saving.value = false;
  }
}

async function refreshCacheStats() {
  try {
    cacheStats.value = await apiFetch<CacheStatsDTO>("/api/token-saver/cache-stats");
  } catch {
    // ignore transient stats error
  }
}

async function clearCache() {
  clearingCache.value = true;
  try {
    const res = await apiFetch<{ stats?: CacheStatsDTO }>("/api/token-saver/cache-stats", {
      method: "POST",
      body: JSON.stringify({ action: "clear" }),
    });
    if (res.stats) cacheStats.value = res.stats;
    else await refreshCacheStats();
  } catch (err) {
    error.value = err instanceof Error ? err.message : "Gagal membersihkan semantic cache";
  } finally {
    clearingCache.value = false;
  }
}

async function addGuardrail() {
  if (!newPolicy.value.name.trim() || addingPolicy.value) return;
  addingPolicy.value = true;
  try {
    const res = await apiFetch<{ policies?: GuardrailPolicyDTO[] }>("/api/guardrails", {
      method: "POST",
      body: JSON.stringify({
        name: newPolicy.value.name.trim(),
        detector: newPolicy.value.detector,
        action: newPolicy.value.action,
        pattern: newPolicy.value.pattern.trim(),
        enabled: true,
      }),
    });
    guardrails.value = res.policies ?? guardrails.value;
    newPolicy.value = { name: "", detector: "pii", action: "mask", pattern: "" };
  } catch (err) {
    error.value = err instanceof Error ? err.message : "Gagal menambah policy guardrail";
  } finally {
    addingPolicy.value = false;
  }
}

async function toggleGuardrail(g: GuardrailPolicyDTO) {
  try {
    const res = await apiFetch<{ policies?: GuardrailPolicyDTO[] }>("/api/guardrails", {
      method: "POST",
      body: JSON.stringify({ id: g.id, enabled: !g.enabled }),
    });
    guardrails.value = res.policies ?? guardrails.value;
  } catch (err) {
    error.value = err instanceof Error ? err.message : "Gagal memperbarui guardrail";
  }
}

async function deleteGuardrail(id: string) {
  try {
    const res = await apiFetch<{ policies?: GuardrailPolicyDTO[] }>(
      `/api/guardrails?id=${encodeURIComponent(id)}`,
      { method: "DELETE" },
    );
    guardrails.value = res.policies ?? guardrails.value.filter((g) => g.id !== id);
  } catch (err) {
    error.value = err instanceof Error ? err.message : "Gagal menghapus guardrail";
  }
}

onMounted(() => {
  void loadAll();
});
</script>

<template>
  <div class="mx-auto w-full max-w-6xl space-y-5">
    <!-- Top Header & Savings Summary -->
    <section class="rounded-[8px] border border-[#27272A] bg-[#111114] p-4 space-y-4">
      <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
        <div class="flex items-center gap-3">
          <div class="flex h-9 w-9 shrink-0 items-center justify-center rounded-[7px] border border-[#27272A] bg-[#0B0B0E] text-[#F97316]">
            <PiggyBank class="h-4 w-4" />
          </div>
          <div>
            <h2 class="font-display text-[17px] font-semibold tracking-tight text-[#FAFAFA]">
              Token Saver
            </h2>
            <p class="text-[12px] text-[#71717A]">
              Optimalkan efisiensi token melalui Semantic Cache, Context Pruning, RTK, Caveman, Ponytail, dan Guardrails.
            </p>
          </div>
        </div>

        <button
          type="button"
          class="cs-btn cs-btn-ghost h-8 px-3 text-[12px]"
          :disabled="loading"
          @click="loadAll"
        >
          <RefreshCw :class="['h-3.5 w-3.5', loading ? 'animate-spin' : '']" />
          <span>Refresh</span>
        </button>
      </div>

      <div class="grid grid-cols-2 gap-3 sm:grid-cols-4">
        <div class="rounded-[6px] border border-[#1E1E22] bg-[#0B0B0E] p-3">
          <div class="font-mono text-[10.5px] text-[#71717A]">Saved Prompt Tokens</div>
          <div class="mt-1 font-mono text-[18px] font-semibold text-[#4ADE80] tabular-nums">
            {{ (cacheStats.savedPromptTokens || 0).toLocaleString() }}
          </div>
        </div>
        <div class="rounded-[6px] border border-[#1E1E22] bg-[#0B0B0E] p-3">
          <div class="font-mono text-[10.5px] text-[#71717A]">RTK Saved Tokens</div>
          <div class="mt-1 font-mono text-[18px] font-semibold text-[#FAFAFA] tabular-nums">
            {{ (cacheStats.rtkSavedTokens || 0).toLocaleString() }}
          </div>
        </div>
        <div class="rounded-[6px] border border-[#1E1E22] bg-[#0B0B0E] p-3">
          <div class="font-mono text-[10.5px] text-[#71717A]">Pruning Saved Tokens</div>
          <div class="mt-1 font-mono text-[18px] font-semibold text-[#FAFAFA] tabular-nums">
            {{ (cacheStats.pruningSavedTokens || 0).toLocaleString() }}
          </div>
        </div>
        <div class="rounded-[6px] border border-[#1E1E22] bg-[#0B0B0E] p-3">
          <div class="font-mono text-[10.5px] text-[#71717A]">Cache Hits / Misses</div>
          <div class="mt-1 font-mono text-[18px] font-semibold text-[#FDBA74] tabular-nums">
            {{ (cacheStats.cacheHits ?? cacheStats.hits ?? 0).toLocaleString() }}
            <span class="text-[12px] text-[#71717A]">/ {{ (cacheStats.cacheMisses ?? cacheStats.misses ?? 0).toLocaleString() }}</span>
          </div>
        </div>
      </div>
    </section>

    <div
      v-if="error"
      class="rounded-[8px] border border-[#7F1D1D] bg-[#450A0A]/40 px-4 py-2.5 text-[12px] text-[#FCA5A5]"
    >
      {{ error }}
    </div>

    <div
      v-if="loading"
      class="rounded-[8px] border border-[#27272A] bg-[#111114] p-6 font-mono text-[12px] text-[#71717A]"
    >
      Memuat pengaturan Token Saver...
    </div>

    <div v-else class="grid grid-cols-1 gap-4 lg:grid-cols-2">
      <!-- Semantic Cache -->
      <section class="rounded-[8px] border border-[#27272A] bg-[#111114] p-4 space-y-4">
        <div class="flex items-start justify-between gap-3">
          <div class="flex items-center gap-2.5">
            <Database class="h-4 w-4 text-[#F97316]" />
            <div>
              <h3 class="text-[14px] font-semibold text-[#FAFAFA]">Semantic Cache</h3>
              <p class="text-[12px] text-[#71717A]">Kembalikan respons serupa dari cache tanpa biaya token upstream.</p>
            </div>
          </div>

          <button
            type="button"
            role="switch"
            :aria-checked="Boolean(settings.semanticCacheEnabled)"
            :disabled="saving"
            :class="[
              'relative inline-flex h-5 w-9 shrink-0 items-center rounded-full ring-1 ring-inset transition-colors duration-150 cursor-pointer',
              settings.semanticCacheEnabled ? 'ring-[#F97316] bg-[#F97316]' : 'ring-[#3F3F46] bg-[#18181B]',
            ]"
            @click="patchSettings({ semanticCacheEnabled: !settings.semanticCacheEnabled })"
          >
            <span
              :class="[
                'inline-block h-3.5 w-3.5 rounded-full transition-transform duration-150',
                settings.semanticCacheEnabled ? 'translate-x-[18px] bg-[#FAFAFA]' : 'translate-x-[3px] bg-[#71717A]',
              ]"
            />
          </button>
        </div>

        <div class="grid grid-cols-2 gap-3">
          <label class="block space-y-1">
            <span class="font-mono text-[11px] text-[#A1A1AA]">Cache TTL (detik)</span>
            <input
              :value="settings.semanticCacheTtlSec ?? 300"
              type="number"
              min="10"
              class="w-full rounded-[6px] border border-[#27272A] bg-[#0B0B0E] px-2.5 py-1.5 font-mono text-[12px] text-[#FAFAFA] focus:border-[#F97316] focus:outline-none"
              @change="(e) => patchSettings({ semanticCacheTtlSec: Number((e.target as HTMLInputElement).value) || 300 })"
            />
          </label>
          <label class="block space-y-1">
            <span class="font-mono text-[11px] text-[#A1A1AA]">Max Entries</span>
            <input
              :value="settings.semanticCacheMaxEntries ?? 500"
              type="number"
              min="10"
              class="w-full rounded-[6px] border border-[#27272A] bg-[#0B0B0E] px-2.5 py-1.5 font-mono text-[12px] text-[#FAFAFA] focus:border-[#F97316] focus:outline-none"
              @change="(e) => patchSettings({ semanticCacheMaxEntries: Number((e.target as HTMLInputElement).value) || 500 })"
            />
          </label>
        </div>

        <div class="flex items-center justify-between border-t border-[#1E1E22] pt-3">
          <span class="font-mono text-[11px] text-[#71717A]">
            Exact: {{ cacheStats.exactHits || 0 }} · Semantic: {{ cacheStats.semanticHits || 0 }}
          </span>
          <button
            type="button"
            class="cs-btn cs-btn-ghost h-7 px-2.5 text-[11px]"
            :disabled="clearingCache"
            @click="clearCache"
          >
            <Trash2 class="h-3 w-3" />
            <span>{{ clearingCache ? "Clearing..." : "Clear Cache" }}</span>
          </button>
        </div>
      </section>

      <!-- Context Pruning -->
      <section class="rounded-[8px] border border-[#27272A] bg-[#111114] p-4 space-y-4">
        <div class="flex items-start justify-between gap-3">
          <div class="flex items-center gap-2.5">
            <Scissors class="h-4 w-4 text-[#F97316]" />
            <div>
              <h3 class="text-[14px] font-semibold text-[#FAFAFA]">Context Pruning</h3>
              <p class="text-[12px] text-[#71717A]">Batasi jumlah pesan lama sebelum dikirim ke model.</p>
            </div>
          </div>

          <button
            type="button"
            role="switch"
            :aria-checked="Boolean(settings.contextPruningEnabled)"
            :disabled="saving"
            :class="[
              'relative inline-flex h-5 w-9 shrink-0 items-center rounded-full ring-1 ring-inset transition-colors duration-150 cursor-pointer',
              settings.contextPruningEnabled ? 'ring-[#F97316] bg-[#F97316]' : 'ring-[#3F3F46] bg-[#18181B]',
            ]"
            @click="patchSettings({ contextPruningEnabled: !settings.contextPruningEnabled })"
          >
            <span
              :class="[
                'inline-block h-3.5 w-3.5 rounded-full transition-transform duration-150',
                settings.contextPruningEnabled ? 'translate-x-[18px] bg-[#FAFAFA]' : 'translate-x-[3px] bg-[#71717A]',
              ]"
            />
          </button>
        </div>

        <div class="grid grid-cols-3 gap-2">
          <button
            v-for="p in PRUNING_PRESETS"
            :key="p.id"
            type="button"
            :class="[
              'rounded-[6px] border p-2 text-left cursor-pointer transition-colors',
              settings.contextPruningLevel === p.id
                ? 'border-[#F97316] bg-[#F97316]/10 text-[#FAFAFA]'
                : 'border-[#27272A] bg-[#0B0B0E] text-[#A1A1AA]',
            ]"
            @click="patchSettings({ contextPruningLevel: p.id, maxMessagesLimit: p.maxMessages })"
          >
            <div class="font-mono text-[11px] font-semibold">{{ p.label }}</div>
            <div class="text-[10px] text-[#71717A]">{{ p.desc }}</div>
          </button>
        </div>

        <label class="block space-y-1">
          <span class="font-mono text-[11px] text-[#A1A1AA]">Max Messages Limit</span>
          <input
            :value="settings.maxMessagesLimit ?? 40"
            type="number"
            min="2"
            class="w-full rounded-[6px] border border-[#27272A] bg-[#0B0B0E] px-2.5 py-1.5 font-mono text-[12px] text-[#FAFAFA] focus:border-[#F97316] focus:outline-none"
            @change="(e) => patchSettings({ maxMessagesLimit: Number((e.target as HTMLInputElement).value) || 40 })"
          />
        </label>
      </section>

      <!-- RTK + Caveman + Ponytail Compression -->
      <section class="rounded-[8px] border border-[#27272A] bg-[#111114] p-4 space-y-4">
        <div class="flex items-start justify-between gap-3 pb-3 border-b border-[#1E1E22]">
          <div class="flex items-center gap-2.5">
            <Terminal class="h-4 w-4 text-[#F97316]" />
            <div>
              <h3 class="text-[14px] font-semibold text-[#FAFAFA]">RTK Output Filter</h3>
              <p class="text-[12px] text-[#71717A]">Pangkas noise log/git/test berulang pada input tool (hemat 60-90%).</p>
            </div>
          </div>
          <button
            type="button"
            role="switch"
            :aria-checked="Boolean(settings.rtkEnabled)"
            :disabled="saving"
            :class="[
              'relative inline-flex h-5 w-9 shrink-0 items-center rounded-full ring-1 ring-inset transition-colors duration-150 cursor-pointer',
              settings.rtkEnabled ? 'ring-[#F97316] bg-[#F97316]' : 'ring-[#3F3F46] bg-[#18181B]',
            ]"
            @click="patchSettings({ rtkEnabled: !settings.rtkEnabled })"
          >
            <span
              :class="[
                'inline-block h-3.5 w-3.5 rounded-full transition-transform duration-150',
                settings.rtkEnabled ? 'translate-x-[18px] bg-[#FAFAFA]' : 'translate-x-[3px] bg-[#71717A]',
              ]"
            />
          </button>
        </div>

        <!-- Caveman -->
        <div class="space-y-2 pb-3 border-b border-[#1E1E22]">
          <div class="flex items-start justify-between gap-3">
            <div class="flex items-center gap-2.5">
              <Flame class="h-4 w-4 text-[#FBBF24]" />
              <div>
                <h4 class="text-[13.5px] font-semibold text-[#FAFAFA]">Compress LLM Output (Caveman)</h4>
                <p class="text-[12px] text-[#71717A]">Instruksi sistem ultra-padat agar output model lebih singkat.</p>
              </div>
            </div>
            <button
              type="button"
              role="switch"
              :aria-checked="Boolean(settings.cavemanEnabled)"
              :disabled="saving"
              :class="[
                'relative inline-flex h-5 w-9 shrink-0 items-center rounded-full ring-1 ring-inset transition-colors duration-150 cursor-pointer',
                settings.cavemanEnabled ? 'ring-[#F97316] bg-[#F97316]' : 'ring-[#3F3F46] bg-[#18181B]',
              ]"
              @click="patchSettings({ cavemanEnabled: !settings.cavemanEnabled })"
            >
              <span
                :class="[
                  'inline-block h-3.5 w-3.5 rounded-full transition-transform duration-150',
                  settings.cavemanEnabled ? 'translate-x-[18px] bg-[#FAFAFA]' : 'translate-x-[3px] bg-[#71717A]',
                ]"
              />
            </button>
          </div>
          <div v-if="settings.cavemanEnabled" class="flex flex-wrap gap-1.5 pl-6">
            <button
              v-for="lvl in LEVEL_OPTIONS"
              :key="lvl.id"
              type="button"
              :title="lvl.desc"
              :class="[
                'rounded-[5px] border px-2.5 py-1 font-mono text-[11px] cursor-pointer',
                (settings.cavemanLevel || 'full') === lvl.id
                  ? 'border-[#F97316] bg-[#F97316]/15 text-[#FDBA74] font-semibold'
                  : 'border-[#27272A] bg-[#0B0B0E] text-[#71717A]',
              ]"
              @click="patchSettings({ cavemanLevel: lvl.id })"
            >
              {{ lvl.label }}
            </button>
          </div>
        </div>

        <!-- Ponytail -->
        <div class="space-y-2">
          <div class="flex items-start justify-between gap-3">
            <div class="flex items-center gap-2.5">
              <Zap class="h-4 w-4 text-[#4ADE80]" />
              <div>
                <h4 class="text-[13.5px] font-semibold text-[#FAFAFA]">Ponytail Coding Mode</h4>
                <p class="text-[12px] text-[#71717A]">Solusi minimal YAGNI tanpa penjelasan bertele-tele.</p>
              </div>
            </div>
            <button
              type="button"
              role="switch"
              :aria-checked="Boolean(settings.ponytailEnabled)"
              :disabled="saving"
              :class="[
                'relative inline-flex h-5 w-9 shrink-0 items-center rounded-full ring-1 ring-inset transition-colors duration-150 cursor-pointer',
                settings.ponytailEnabled ? 'ring-[#F97316] bg-[#F97316]' : 'ring-[#3F3F46] bg-[#18181B]',
              ]"
              @click="patchSettings({ ponytailEnabled: !settings.ponytailEnabled })"
            >
              <span
                :class="[
                  'inline-block h-3.5 w-3.5 rounded-full transition-transform duration-150',
                  settings.ponytailEnabled ? 'translate-x-[18px] bg-[#FAFAFA]' : 'translate-x-[3px] bg-[#71717A]',
                ]"
              />
            </button>
          </div>
          <div v-if="settings.ponytailEnabled" class="flex flex-wrap gap-1.5 pl-6">
            <button
              v-for="lvl in LEVEL_OPTIONS"
              :key="lvl.id"
              type="button"
              :title="lvl.desc"
              :class="[
                'rounded-[5px] border px-2.5 py-1 font-mono text-[11px] cursor-pointer',
                (settings.ponytailLevel || 'full') === lvl.id
                  ? 'border-[#F97316] bg-[#F97316]/15 text-[#FDBA74] font-semibold'
                  : 'border-[#27272A] bg-[#0B0B0E] text-[#71717A]',
              ]"
              @click="patchSettings({ ponytailLevel: lvl.id })"
            >
              {{ lvl.label }}
            </button>
          </div>
        </div>
      </section>

      <!-- Guardrails Safety & Redaction -->
      <section class="rounded-[8px] border border-[#27272A] bg-[#111114] p-4 space-y-4">
        <div class="flex items-start justify-between gap-3">
          <div class="flex items-center gap-2.5">
            <ShieldAlert class="h-4 w-4 text-[#F97316]" />
            <div>
              <h3 class="text-[14px] font-semibold text-[#FAFAFA]">Inbound & Outbound Guardrails</h3>
              <p class="text-[12px] text-[#71717A]">Masking atau blokir otomatis PII, API key, dan pola sensitif.</p>
            </div>
          </div>
          <button
            type="button"
            role="switch"
            :aria-checked="Boolean(settings.guardrailsEnabled)"
            :disabled="saving"
            :class="[
              'relative inline-flex h-5 w-9 shrink-0 items-center rounded-full ring-1 ring-inset transition-colors duration-150 cursor-pointer',
              settings.guardrailsEnabled ? 'ring-[#F97316] bg-[#F97316]' : 'ring-[#3F3F46] bg-[#18181B]',
            ]"
            @click="patchSettings({ guardrailsEnabled: !settings.guardrailsEnabled })"
          >
            <span
              :class="[
                'inline-block h-3.5 w-3.5 rounded-full transition-transform duration-150',
                settings.guardrailsEnabled ? 'translate-x-[18px] bg-[#FAFAFA]' : 'translate-x-[3px] bg-[#71717A]',
              ]"
            />
          </button>
        </div>

        <form class="grid grid-cols-1 gap-2 sm:grid-cols-4" @submit.prevent="addGuardrail">
          <input
            v-model="newPolicy.name"
            type="text"
            placeholder="Nama policy..."
            class="h-8 rounded-[6px] border border-[#27272A] bg-[#0B0B0E] px-2.5 text-[12px] text-[#FAFAFA] focus:border-[#F97316] focus:outline-none sm:col-span-2"
          />
          <select
            v-model="newPolicy.detector"
            class="h-8 rounded-[6px] border border-[#27272A] bg-[#0B0B0E] px-2 font-mono text-[11px] text-[#FAFAFA]"
          >
            <option value="pii">pii</option>
            <option value="api_key">api_key</option>
            <option value="custom">custom</option>
          </select>
          <div class="flex gap-1.5">
            <select
              v-model="newPolicy.action"
              class="h-8 flex-1 rounded-[6px] border border-[#27272A] bg-[#0B0B0E] px-2 font-mono text-[11px] text-[#FAFAFA]"
            >
              <option value="mask">mask</option>
              <option value="block">block</option>
              <option value="warn">warn</option>
            </select>
            <button
              type="submit"
              :disabled="addingPolicy || !newPolicy.name.trim()"
              class="inline-flex h-8 items-center justify-center rounded-[6px] bg-[#F97316] px-2.5 text-[#09090B] hover:bg-[#FB923C] disabled:opacity-50 cursor-pointer"
            >
              <Plus class="h-3.5 w-3.5" />
            </button>
          </div>
          <input
            v-if="newPolicy.detector === 'custom'"
            v-model="newPolicy.pattern"
            type="text"
            placeholder="Regex pattern kustom..."
            class="h-8 rounded-[6px] border border-[#27272A] bg-[#0B0B0E] px-2.5 font-mono text-[11px] text-[#FAFAFA] sm:col-span-4"
          />
        </form>

        <div class="max-h-44 space-y-1.5 overflow-y-auto">
          <div
            v-for="g in guardrails"
            :key="g.id"
            class="flex items-center justify-between gap-2 rounded-[6px] border border-[#1E1E22] bg-[#0B0B0E] px-3 py-2 text-[12px]"
          >
            <div class="min-w-0">
              <div class="truncate font-medium text-[#FAFAFA]">{{ g.name }}</div>
              <div class="font-mono text-[10.5px] text-[#71717A]">
                {{ g.detector }} · {{ g.action }}<span v-if="g.pattern"> · {{ g.pattern }}</span>
              </div>
            </div>
            <div class="flex items-center gap-2 shrink-0">
              <button
                type="button"
                class="font-mono text-[10.5px] text-[#A1A1AA] hover:text-[#FAFAFA] cursor-pointer"
                @click="toggleGuardrail(g)"
              >
                {{ g.enabled ? "On" : "Off" }}
              </button>
              <button
                type="button"
                class="text-[#71717A] hover:text-[#FCA5A5] cursor-pointer"
                @click="deleteGuardrail(g.id)"
              >
                <Trash2 class="h-3.5 w-3.5" />
              </button>
            </div>
          </div>
          <p v-if="guardrails.length === 0" class="font-mono text-[11px] text-[#52525B]">
            Belum ada policy guardrail.
          </p>
        </div>
      </section>
    </div>
  </div>
</template>
