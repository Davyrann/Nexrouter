<script setup lang="ts">
import { computed, onMounted, ref } from "vue";
import {
  Check,
  Copy,
  KeyRound,
  Pencil,
  Plus,
  RefreshCw,
  Trash2,
  Users,
  X,
} from "@lucide/vue";
import { apiFetch, type TeamDTO } from "@/lib/api";
import { XROUTER_PROVIDERS } from "@/data/xrouterProviders";
import AppModal from "@/components/AppModal.vue";
import ProviderModelPickerModal from "@/components/ProviderModelPickerModal.vue";

interface TeamFormState {
  id: string | null;
  name: string;
  description: string;
  allowedModels: string[];
  allowedProviders: string[];
  rpmLimit: string;
  dailyLimit: string;
  monthlyLimit: string;
  dailyBudgetUsd: string;
  monthlyBudgetUsd: string;
}

const teams = ref<TeamDTO[]>([]);
const loading = ref(true);
const error = ref<string | null>(null);
const busy = ref(false);
const togglingId = ref<string | null>(null);

const showFormModal = ref(false);
const showModelPicker = ref(false);
const pendingDelete = ref<TeamDTO | null>(null);
const createdRawKeyModal = ref<{ teamName: string; rawApiKey: string } | null>(null);
const copiedKey = ref<string | null>(null);

const form = ref<TeamFormState>({
  id: null,
  name: "",
  description: "",
  allowedModels: [],
  allowedProviders: [],
  rpmLimit: "",
  dailyLimit: "",
  monthlyLimit: "",
  dailyBudgetUsd: "",
  monthlyBudgetUsd: "",
});

const providerChoices = computed(() =>
  XROUTER_PROVIDERS.map((p) => ({ id: p.id, name: p.name })).sort((a, b) =>
    a.name.localeCompare(b.name),
  ),
);

async function loadTeams() {
  loading.value = true;
  error.value = null;
  try {
    const res = await apiFetch<{ teams?: TeamDTO[] }>("/api/teams");
    teams.value = res.teams ?? [];
  } catch (err) {
    error.value = err instanceof Error ? err.message : "Gagal memuat daftar teams";
  } finally {
    loading.value = false;
  }
}

function openCreate() {
  form.value = {
    id: null,
    name: "",
    description: "",
    allowedModels: [],
    allowedProviders: [],
    rpmLimit: "",
    dailyLimit: "",
    monthlyLimit: "",
    dailyBudgetUsd: "",
    monthlyBudgetUsd: "",
  };
  error.value = null;
  showFormModal.value = true;
}

function openEdit(team: TeamDTO) {
  form.value = {
    id: team.id,
    name: team.name,
    description: team.description || "",
    allowedModels: (team.allowedModels || []).filter((m) => m !== "*"),
    allowedProviders: (team.allowedProviders || []).filter((p) => p !== "*"),
    rpmLimit: team.rpmLimit ? String(team.rpmLimit) : "",
    dailyLimit: team.dailyLimit ? String(team.dailyLimit) : "",
    monthlyLimit: team.monthlyLimit ? String(team.monthlyLimit) : "",
    dailyBudgetUsd: team.dailyBudgetUsd ? String(team.dailyBudgetUsd) : "",
    monthlyBudgetUsd: team.monthlyBudgetUsd ? String(team.monthlyBudgetUsd) : "",
  };
  error.value = null;
  showFormModal.value = true;
}

function toggleProviderTag(providerId: string) {
  const list = form.value.allowedProviders;
  if (list.includes(providerId)) {
    form.value.allowedProviders = list.filter((p) => p !== providerId);
  } else {
    form.value.allowedProviders = [...list, providerId];
  }
}

function removeModelTag(modelId: string) {
  form.value.allowedModels = form.value.allowedModels.filter((m) => m !== modelId);
}

async function saveTeam() {
  if (!form.value.name.trim() || busy.value) return;
  busy.value = true;
  error.value = null;
  try {
    const payload = {
      name: form.value.name.trim(),
      description: form.value.description.trim(),
      allowedModels: form.value.allowedModels.length > 0 ? form.value.allowedModels : ["*"],
      allowedProviders: form.value.allowedProviders.length > 0 ? form.value.allowedProviders : ["*"],
      rpmLimit: form.value.rpmLimit ? Number.parseInt(form.value.rpmLimit, 10) || 0 : 0,
      dailyLimit: form.value.dailyLimit ? Number.parseInt(form.value.dailyLimit, 10) || 0 : 0,
      monthlyLimit: form.value.monthlyLimit ? Number.parseInt(form.value.monthlyLimit, 10) || 0 : 0,
      dailyBudgetUsd: form.value.dailyBudgetUsd ? Number.parseFloat(form.value.dailyBudgetUsd) || 0 : 0,
      monthlyBudgetUsd: form.value.monthlyBudgetUsd ? Number.parseFloat(form.value.monthlyBudgetUsd) || 0 : 0,
    };

    if (form.value.id) {
      await apiFetch(`/api/teams/${encodeURIComponent(form.value.id)}`, {
        method: "PATCH",
        body: JSON.stringify(payload),
      });
    } else {
      const res = await apiFetch<{ team: TeamDTO; rawApiKey?: string }>("/api/teams", {
        method: "POST",
        body: JSON.stringify(payload),
      });
      if (res.rawApiKey) {
        createdRawKeyModal.value = {
          teamName: res.team?.name || payload.name,
          rawApiKey: res.rawApiKey,
        };
      }
    }
    showFormModal.value = false;
    await loadTeams();
  } catch (err) {
    error.value = err instanceof Error ? err.message : "Gagal menyimpan team";
  } finally {
    busy.value = false;
  }
}

async function toggleTeamEnabled(team: TeamDTO) {
  if (togglingId.value === team.id) return;
  const next = !team.enabled;
  togglingId.value = team.id;
  teams.value = teams.value.map((t) =>
    t.id === team.id ? { ...t, enabled: next, isActive: next } : t,
  );
  try {
    await apiFetch(`/api/teams/${encodeURIComponent(team.id)}`, {
      method: "PATCH",
      body: JSON.stringify({ enabled: next }),
    });
  } catch {
    teams.value = teams.value.map((t) =>
      t.id === team.id ? { ...t, enabled: !next, isActive: !next } : t,
    );
  } finally {
    togglingId.value = null;
  }
}

async function confirmDeleteTeam() {
  const target = pendingDelete.value;
  if (!target || busy.value) return;
  busy.value = true;
  try {
    await apiFetch(`/api/teams/${encodeURIComponent(target.id)}`, { method: "DELETE" });
    teams.value = teams.value.filter((t) => t.id !== target.id);
    pendingDelete.value = null;
  } catch (err) {
    error.value = err instanceof Error ? err.message : "Gagal menghapus team";
  } finally {
    busy.value = false;
  }
}

async function copyText(val: string) {
  try {
    await navigator.clipboard.writeText(val);
    copiedKey.value = val;
    window.setTimeout(() => {
      if (copiedKey.value === val) copiedKey.value = null;
    }, 1800);
  } catch {
    // ignore clipboard errors
  }
}

function spendPct(spent = 0, budget = 0): number {
  if (!budget || budget <= 0) return 0;
  return Math.min(100, Math.round((spent / budget) * 100));
}

onMounted(() => {
  void loadTeams();
});
</script>

<template>
  <div class="space-y-4">
    <!-- App Toolbar -->
    <div class="flex flex-col gap-3 rounded-[8px] border border-[#27272A] bg-[#111114] p-4 sm:flex-row sm:items-center sm:justify-between">
      <div>
        <h3 class="font-display text-[15px] font-semibold text-[#FAFAFA]">
          Teams & Quota Governance
        </h3>
        <p class="mt-0.5 text-[12px] text-[#71717A]">
          Kelola tim multi-tenant dengan API key khusus, batasan RPM, model whitelist, dan budget USD harian/bulanan.
        </p>
      </div>

      <div class="flex items-center gap-2 shrink-0">
        <button
          type="button"
          class="cs-btn cs-btn-ghost h-8 px-2.5 text-[12px]"
          :disabled="loading"
          @click="loadTeams"
        >
          <RefreshCw :class="['h-3.5 w-3.5', loading ? 'animate-spin' : '']" />
        </button>
        <button
          type="button"
          class="inline-flex h-8 items-center gap-1.5 rounded-[6px] bg-[#F97316] px-3 text-[12px] font-semibold text-[#09090B] hover:bg-[#FB923C] cursor-pointer transition-colors"
          @click="openCreate"
        >
          <Plus class="h-3.5 w-3.5" />
          <span>Buat Team</span>
        </button>
      </div>
    </div>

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
      Memuat daftar teams...
    </div>

    <div
      v-else-if="teams.length === 0"
      class="rounded-[8px] border border-dashed border-[#27272A] bg-[#111114] px-6 py-10 text-center space-y-3"
    >
      <div class="mx-auto flex h-10 w-10 items-center justify-center rounded-[8px] border border-[#27272A] bg-[#0B0B0E] text-[#F97316]">
        <Users class="h-5 w-5" />
      </div>
      <div>
        <p class="text-[14px] font-semibold text-[#FAFAFA]">Belum ada team terdaftar</p>
        <p class="mx-auto mt-1 max-w-md text-[12px] text-[#71717A]">
          Pisahkan kuota, model yang diizinkan, dan batas pengeluaran per divisi atau proyek dengan API key tim tersendiri.
        </p>
      </div>
      <button
        type="button"
        class="inline-flex h-8 items-center gap-1.5 rounded-[6px] bg-[#F97316] px-3.5 text-[12px] font-semibold text-[#09090B] hover:bg-[#FB923C] cursor-pointer transition-colors"
        @click="openCreate"
      >
        <Plus class="h-3.5 w-3.5" />
        <span>Buat Team Pertama</span>
      </button>
    </div>

    <div v-else class="grid grid-cols-1 gap-4 md:grid-cols-2 xl:grid-cols-3">
      <article
        v-for="team in teams"
        :key="team.id"
        :class="[
          'rounded-[8px] border bg-[#111114] p-4 flex flex-col gap-3.5 transition-colors',
          team.enabled ? 'border-[#27272A]' : 'border-[#1E1E22] opacity-75',
        ]"
      >
        <div class="flex items-start justify-between gap-2">
          <div class="min-w-0">
            <div class="flex items-center gap-2">
              <h4 class="truncate text-[14px] font-semibold text-[#FAFAFA]">{{ team.name }}</h4>
              <span
                :class="[
                  'rounded-[4px] border px-1.5 py-0.5 font-mono text-[10px]',
                  team.enabled
                    ? 'border-[#22C55E]/30 bg-[#22C55E]/10 text-[#4ADE80]'
                    : 'border-[#27272A] bg-[#09090B] text-[#71717A]',
                ]"
              >
                {{ team.enabled ? "Active" : "Paused" }}
              </span>
            </div>
            <p v-if="team.description" class="mt-0.5 line-clamp-2 text-[12px] text-[#71717A]">
              {{ team.description }}
            </p>
          </div>

          <button
            type="button"
            role="switch"
            :aria-checked="team.enabled"
            :disabled="togglingId === team.id"
            :class="[
              'relative inline-flex h-5 w-9 shrink-0 items-center rounded-full ring-1 ring-inset transition-colors duration-150 cursor-pointer',
              team.enabled ? 'ring-[#F97316] bg-[#F97316]' : 'ring-[#3F3F46] bg-[#18181B]',
            ]"
            @click="toggleTeamEnabled(team)"
          >
            <span
              :class="[
                'inline-block h-3.5 w-3.5 rounded-full transition-transform duration-150',
                team.enabled ? 'translate-x-[18px] bg-[#FAFAFA]' : 'translate-x-[3px] bg-[#71717A]',
              ]"
            />
          </button>
        </div>

        <!-- Masked API Key -->
        <div class="flex items-center justify-between gap-2 rounded-[6px] border border-[#1E1E22] bg-[#0B0B0E] px-2.5 py-2 font-mono text-[11px] text-[#A1A1AA]">
          <span class="inline-flex items-center gap-1.5 truncate">
            <KeyRound class="h-3.5 w-3.5 shrink-0 text-[#F97316]" />
            <span class="truncate">{{ team.keyMasked || team.apiKeyMasked }}</span>
          </span>
        </div>

        <!-- Quotas / Spend Caps -->
        <div class="space-y-2 text-[11px] font-mono">
          <div class="grid grid-cols-3 gap-2">
            <div class="rounded-[5px] border border-[#1E1E22] bg-[#0B0B0E] px-2 py-1.5">
              <div class="text-[10px] text-[#71717A]">RPM</div>
              <div class="text-[#E4E4E7] font-semibold">
                {{ team.rpmLimit > 0 ? team.rpmLimit.toLocaleString() : "∞" }}
              </div>
            </div>
            <div class="rounded-[5px] border border-[#1E1E22] bg-[#0B0B0E] px-2 py-1.5">
              <div class="text-[10px] text-[#71717A]">Daily Req</div>
              <div class="text-[#E4E4E7] font-semibold">
                {{ team.dailyLimit > 0 ? team.dailyLimit.toLocaleString() : "∞" }}
              </div>
            </div>
            <div class="rounded-[5px] border border-[#1E1E22] bg-[#0B0B0E] px-2 py-1.5">
              <div class="text-[10px] text-[#71717A]">Monthly Req</div>
              <div class="text-[#E4E4E7] font-semibold">
                {{ team.monthlyLimit > 0 ? team.monthlyLimit.toLocaleString() : "∞" }}
              </div>
            </div>
          </div>

          <div
            v-if="team.dailyBudgetUsd > 0 || team.monthlyBudgetUsd > 0"
            class="space-y-1.5 rounded-[5px] border border-[#1E1E22] bg-[#0B0B0E] p-2.5"
          >
            <div v-if="team.dailyBudgetUsd > 0" class="space-y-1">
              <div class="flex items-center justify-between text-[#A1A1AA]">
                <span>Daily Spend</span>
                <span>${{ (team.dailySpentUsd || 0).toFixed(3) }} / ${{ team.dailyBudgetUsd.toFixed(2) }}</span>
              </div>
              <div class="h-1 w-full overflow-hidden rounded-full bg-[#18181B]">
                <div
                  class="h-full rounded-full bg-[#F97316]"
                  :style="{ width: `${spendPct(team.dailySpentUsd, team.dailyBudgetUsd)}%` }"
                />
              </div>
            </div>
            <div v-if="team.monthlyBudgetUsd > 0" class="space-y-1">
              <div class="flex items-center justify-between text-[#A1A1AA]">
                <span>Monthly Spend</span>
                <span>${{ (team.monthlySpentUsd || 0).toFixed(3) }} / ${{ team.monthlyBudgetUsd.toFixed(2) }}</span>
              </div>
              <div class="h-1 w-full overflow-hidden rounded-full bg-[#18181B]">
                <div
                  class="h-full rounded-full bg-[#22C55E]"
                  :style="{ width: `${spendPct(team.monthlySpentUsd, team.monthlyBudgetUsd)}%` }"
                />
              </div>
            </div>
          </div>
        </div>

        <!-- Permissions summary -->
        <div class="flex flex-wrap gap-1.5 text-[10px] font-mono">
          <span class="rounded-[4px] border border-[#27272A] bg-[#09090B] px-1.5 py-0.5 text-[#A1A1AA]">
            Models:
            {{ !team.allowedModels?.length || team.allowedModels.includes("*") ? "Semua" : `${team.allowedModels.length} dipilih` }}
          </span>
          <span class="rounded-[4px] border border-[#27272A] bg-[#09090B] px-1.5 py-0.5 text-[#A1A1AA]">
            Providers:
            {{ !team.allowedProviders?.length || team.allowedProviders.includes("*") ? "Semua" : `${team.allowedProviders.length} dipilih` }}
          </span>
        </div>

        <div class="mt-auto flex items-center justify-end gap-1.5 border-t border-[#1E1E22] pt-3">
          <button
            type="button"
            class="cs-btn cs-btn-ghost h-7 px-2.5 text-[11px]"
            @click="openEdit(team)"
          >
            <Pencil class="h-3 w-3" />
            <span>Edit</span>
          </button>
          <button
            type="button"
            class="cs-btn h-7 border border-[#27272A] bg-[#0B0B0E] px-2.5 text-[11px] text-[#A1A1AA] hover:border-[#7F1D1D] hover:bg-[#450A0A]/40 hover:text-[#FCA5A5] cursor-pointer transition-colors"
            @click="pendingDelete = team"
          >
            <Trash2 class="h-3 w-3" />
          </button>
        </div>
      </article>
    </div>

    <!-- Create / Edit Team Modal -->
    <AppModal
      :open="showFormModal"
      :title="form.id ? 'Edit Team' : 'Buat Team Baru'"
      subtitle="Atur izin model, provider, rate limit, dan batas spend tim."
      max-width-class="max-w-2xl"
      @update:open="(v: boolean) => { showFormModal = v; }"
    >
      <form class="space-y-4" @submit.prevent="saveTeam">
        <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
          <label class="block space-y-1">
            <span class="text-[12px] font-medium text-[#E4E4E7]">Nama Team *</span>
            <input
              v-model="form.name"
              type="text"
              required
              placeholder="e.g. Engineering Core"
              class="w-full rounded-[6px] border border-[#27272A] bg-[#0B0B0E] px-3 py-2 text-[13px] text-[#FAFAFA] focus:border-[#F97316] focus:outline-none"
            />
          </label>
          <label class="block space-y-1">
            <span class="text-[12px] font-medium text-[#E4E4E7]">Deskripsi</span>
            <input
              v-model="form.description"
              type="text"
              placeholder="Catatan opsional..."
              class="w-full rounded-[6px] border border-[#27272A] bg-[#0B0B0E] px-3 py-2 text-[13px] text-[#FAFAFA] focus:border-[#F97316] focus:outline-none"
            />
          </label>
        </div>

        <div class="grid grid-cols-2 gap-3 sm:grid-cols-5">
          <label class="block space-y-1">
            <span class="text-[11px] font-mono text-[#A1A1AA]">RPM Limit</span>
            <input
              v-model="form.rpmLimit"
              type="number"
              min="0"
              placeholder="0 = ∞"
              class="w-full rounded-[6px] border border-[#27272A] bg-[#0B0B0E] px-2.5 py-1.5 font-mono text-[12px] text-[#FAFAFA] focus:border-[#F97316] focus:outline-none"
            />
          </label>
          <label class="block space-y-1">
            <span class="text-[11px] font-mono text-[#A1A1AA]">Daily Req</span>
            <input
              v-model="form.dailyLimit"
              type="number"
              min="0"
              placeholder="0 = ∞"
              class="w-full rounded-[6px] border border-[#27272A] bg-[#0B0B0E] px-2.5 py-1.5 font-mono text-[12px] text-[#FAFAFA] focus:border-[#F97316] focus:outline-none"
            />
          </label>
          <label class="block space-y-1">
            <span class="text-[11px] font-mono text-[#A1A1AA]">Monthly Req</span>
            <input
              v-model="form.monthlyLimit"
              type="number"
              min="0"
              placeholder="0 = ∞"
              class="w-full rounded-[6px] border border-[#27272A] bg-[#0B0B0E] px-2.5 py-1.5 font-mono text-[12px] text-[#FAFAFA] focus:border-[#F97316] focus:outline-none"
            />
          </label>
          <label class="block space-y-1">
            <span class="text-[11px] font-mono text-[#A1A1AA]">Daily USD ($)</span>
            <input
              v-model="form.dailyBudgetUsd"
              type="number"
              min="0"
              step="0.01"
              placeholder="0 = ∞"
              class="w-full rounded-[6px] border border-[#27272A] bg-[#0B0B0E] px-2.5 py-1.5 font-mono text-[12px] text-[#FAFAFA] focus:border-[#F97316] focus:outline-none"
            />
          </label>
          <label class="block space-y-1">
            <span class="text-[11px] font-mono text-[#A1A1AA]">Monthly USD ($)</span>
            <input
              v-model="form.monthlyBudgetUsd"
              type="number"
              min="0"
              step="0.01"
              placeholder="0 = ∞"
              class="w-full rounded-[6px] border border-[#27272A] bg-[#0B0B0E] px-2.5 py-1.5 font-mono text-[12px] text-[#FAFAFA] focus:border-[#F97316] focus:outline-none"
            />
          </label>
        </div>

        <!-- Allowed Models -->
        <div class="space-y-2 rounded-[6px] border border-[#27272A] bg-[#0B0B0E] p-3">
          <div class="flex items-center justify-between">
            <span class="text-[12px] font-medium text-[#E4E4E7]">
              Allowed Models ({{ form.allowedModels.length === 0 ? "Semua model" : form.allowedModels.length }})
            </span>
            <button
              type="button"
              class="cs-btn cs-btn-ghost h-7 px-2.5 text-[11px]"
              @click="showModelPicker = true"
            >
              <Plus class="h-3 w-3" />
              <span>Pilih Model</span>
            </button>
          </div>
          <div v-if="form.allowedModels.length > 0" class="flex flex-wrap gap-1.5">
            <span
              v-for="m in form.allowedModels"
              :key="m"
              class="inline-flex items-center gap-1 rounded-[4px] border border-[#27272A] bg-[#18181B] px-2 py-0.5 font-mono text-[11px] text-[#E4E4E7]"
            >
              <span>{{ m }}</span>
              <button
                type="button"
                class="text-[#71717A] hover:text-[#FCA5A5] cursor-pointer"
                @click="removeModelTag(m)"
              >
                <X class="h-3 w-3" />
              </button>
            </span>
          </div>
        </div>

        <!-- Allowed Providers -->
        <div class="space-y-2 rounded-[6px] border border-[#27272A] bg-[#0B0B0E] p-3">
          <div class="flex items-center justify-between">
            <span class="text-[12px] font-medium text-[#E4E4E7]">
              Allowed Providers ({{ form.allowedProviders.length === 0 ? "Semua provider" : form.allowedProviders.length }})
            </span>
            <button
              v-if="form.allowedProviders.length > 0"
              type="button"
              class="font-mono text-[11px] text-[#71717A] hover:text-[#E4E4E7] cursor-pointer"
              @click="form.allowedProviders = []"
            >
              Reset (Semua)
            </button>
          </div>
          <div class="flex max-h-28 flex-wrap gap-1.5 overflow-y-auto">
            <button
              v-for="p in providerChoices"
              :key="p.id"
              type="button"
              :class="[
                'rounded-[4px] border px-2 py-0.5 font-mono text-[10.5px] cursor-pointer transition-colors',
                form.allowedProviders.includes(p.id)
                  ? 'border-[#F97316] bg-[#F97316]/15 text-[#FDBA74]'
                  : 'border-[#27272A] bg-[#111114] text-[#A1A1AA] hover:text-[#FAFAFA]',
              ]"
              @click="toggleProviderTag(p.id)"
            >
              {{ p.name }}
            </button>
          </div>
        </div>

        <div class="flex items-center justify-end gap-2 pt-2">
          <button
            type="button"
            class="cs-btn cs-btn-ghost h-9 px-3 text-[12px]"
            @click="showFormModal = false"
          >
            Batal
          </button>
          <button
            type="submit"
            :disabled="busy || !form.name.trim()"
            class="inline-flex h-9 items-center gap-1.5 rounded-[6px] bg-[#F97316] px-4 text-[12px] font-semibold text-[#09090B] hover:bg-[#FB923C] disabled:opacity-50 cursor-pointer"
          >
            {{ busy ? "Menyimpan..." : form.id ? "Simpan Perubahan" : "Buat Team" }}
          </button>
        </div>
      </form>
    </AppModal>

    <ProviderModelPickerModal
      :open="showModelPicker"
      mode="multi"
      :selected="form.allowedModels"
      include-combos
      title="Pilih Allowed Models untuk Team"
      @update:open="(v: boolean) => { showModelPicker = v; }"
      @update:selected="(vals: string[]) => { form.allowedModels = vals; }"
    />

    <!-- Raw Key Reveal Modal on Team Creation -->
    <AppModal
      :open="Boolean(createdRawKeyModal)"
      title="Team API Key Dibuat"
      :subtitle="createdRawKeyModal ? `Simpan API key untuk tim ${createdRawKeyModal.teamName} sekarang — kunci ini tidak akan ditampilkan penuh lagi.` : ''"
      max-width-class="max-w-lg"
      @update:open="(v: boolean) => { if (!v) createdRawKeyModal = null; }"
    >
      <div v-if="createdRawKeyModal" class="space-y-3">
        <div class="flex items-center justify-between gap-2 rounded-[6px] border border-[#27272A] bg-[#0B0B0E] p-3 font-mono text-[12px] text-[#FAFAFA]">
          <span class="break-all select-all">{{ createdRawKeyModal.rawApiKey }}</span>
          <button
            type="button"
            class="cs-btn cs-btn-ghost h-8 shrink-0 px-2.5 text-[11px]"
            @click="copyText(createdRawKeyModal.rawApiKey)"
          >
            <Check v-if="copiedKey === createdRawKeyModal.rawApiKey" class="h-3.5 w-3.5 text-[#4ADE80]" />
            <Copy v-else class="h-3.5 w-3.5" />
            <span>{{ copiedKey === createdRawKeyModal.rawApiKey ? "Disalin" : "Salin" }}</span>
          </button>
        </div>
      </div>
      <template #footer>
        <div class="flex justify-end">
          <button
            type="button"
            class="inline-flex h-9 items-center rounded-[6px] bg-[#F97316] px-4 text-[12px] font-semibold text-[#09090B] hover:bg-[#FB923C] cursor-pointer"
            @click="createdRawKeyModal = null"
          >
            Selesai
          </button>
        </div>
      </template>
    </AppModal>

    <!-- Delete Confirmation Modal -->
    <AppModal
      :open="Boolean(pendingDelete)"
      title="Hapus Team?"
      :subtitle="pendingDelete ? `Team ${pendingDelete.name} dan API key-nya akan dinonaktifkan permanen.` : ''"
      max-width-class="max-w-md"
      @update:open="(v: boolean) => { if (!v) pendingDelete = null; }"
    >
      <p class="text-[13px] text-[#A1A1AA]">
        Semua klien yang menggunakan API key tim ini tidak lagi dapat mengakses gateway.
      </p>
      <template #footer>
        <div class="flex items-center justify-end gap-2">
          <button
            type="button"
            class="cs-btn cs-btn-ghost h-9 px-3 text-[12px]"
            @click="pendingDelete = null"
          >
            Batal
          </button>
          <button
            type="button"
            :disabled="busy"
            class="cs-btn h-9 border border-[#7F1D1D] bg-[#EF4444]/20 px-3.5 text-[12px] text-[#FCA5A5] hover:bg-[#EF4444]/30"
            @click="confirmDeleteTeam"
          >
            {{ busy ? "Menghapus..." : "Hapus Team" }}
          </button>
        </div>
      </template>
    </AppModal>
  </div>
</template>
