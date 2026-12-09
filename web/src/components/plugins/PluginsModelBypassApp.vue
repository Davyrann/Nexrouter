<script setup lang="ts">
import { computed, onMounted, ref } from "vue";
import {
  CheckSquare,
  KeyRound,
  Lock,
  Pencil,
  Plus,
  Search,
  Shield,
  Square,
  Trash2,
  X,
  Zap,
} from "@lucide/vue";
import { apiFetch, type ApiKeyDTO, type ModelBypassRuleDTO } from "@/lib/api";
import AppModal from "@/components/AppModal.vue";
import ProviderModelPickerModal from "@/components/ProviderModelPickerModal.vue";

type TargetFilter = "all" | "global" | "models" | "keys";

interface BypassFormState {
  id: string | null;
  name: string;
  description: string;
  enabled: boolean;
  targetType: "all" | "models" | "keys";
  targetModels: string[];
  targetKeys: string[];
  position: "system_dual" | "system_append" | "system_prepend";
  normalizeTriggers: boolean;
  kernelPreset: "default" | "custom";
  customPrompt: string;
}

const rules = ref<ModelBypassRuleDTO[]>([]);
const apiKeys = ref<ApiKeyDTO[]>([]);
const loading = ref(true);
const error = ref<string | null>(null);
const saving = ref(false);

const searchQuery = ref("");
const targetFilter = ref<TargetFilter>("all");
const customModelInput = ref("");

const showFormModal = ref(false);
const showModelPicker = ref(false);
const pendingDelete = ref<ModelBypassRuleDTO | null>(null);
const formError = ref<string | null>(null);

const form = ref<BypassFormState>({
  id: null,
  name: "",
  description: "",
  enabled: true,
  targetType: "all",
  targetModels: [],
  targetKeys: [],
  position: "system_dual",
  normalizeTriggers: false,
  kernelPreset: "default",
  customPrompt: "",
});

const filteredRules = computed(() => {
  const q = searchQuery.value.trim().toLowerCase();
  return rules.value.filter((rule) => {
    if (q) {
      const hitName = (rule.name || "").toLowerCase().includes(q);
      const hitDesc = (rule.description || "").toLowerCase().includes(q);
      if (!hitName && !hitDesc) return false;
    }
    if (targetFilter.value === "global") return rule.targetType === "all";
    if (targetFilter.value === "models") return rule.targetType === "models";
    if (targetFilter.value === "keys") return rule.targetType === "keys";
    return true;
  });
});

async function loadData() {
  loading.value = true;
  error.value = null;
  try {
    const [rulesRes, keysRes] = await Promise.all([
      apiFetch<{ rules?: ModelBypassRuleDTO[] }>("/api/model-bypass"),
      apiFetch<{ keys?: ApiKeyDTO[] }>("/api/keys").catch(() => ({ keys: [] })),
    ]);
    rules.value = rulesRes.rules ?? [];
    apiKeys.value = keysRes.keys ?? [];
  } catch (err) {
    error.value = err instanceof Error ? err.message : "Gagal memuat daftar model bypass rules";
  } finally {
    loading.value = false;
  }
}

function openCreate() {
  form.value = {
    id: null,
    name: "",
    description: "",
    enabled: true,
    targetType: "all",
    targetModels: [],
    targetKeys: [],
    position: "system_dual",
    normalizeTriggers: false,
    kernelPreset: "default",
    customPrompt: "",
  };
  formError.value = null;
  customModelInput.value = "";
  showFormModal.value = true;
}

function openEdit(rule: ModelBypassRuleDTO) {
  const content = rule.content || "";
  const isCustom = Boolean(content) && !content.startsWith("[");
  form.value = {
    id: rule.id,
    name: rule.name || "",
    description: rule.description || "",
    enabled: rule.enabled !== false,
    targetType: rule.targetType || "all",
    targetModels: Array.isArray(rule.targetModels) ? [...rule.targetModels] : [],
    targetKeys: Array.isArray(rule.targetKeys) ? [...rule.targetKeys] : [],
    position: rule.position || "system_dual",
    normalizeTriggers: Boolean(rule.normalizeTriggers),
    kernelPreset: isCustom ? "custom" : "default",
    customPrompt: isCustom ? content : "",
  };
  formError.value = null;
  customModelInput.value = "";
  showFormModal.value = true;
}

function addManualModel() {
  const val = customModelInput.value.trim();
  if (!val) return;
  if (!form.value.targetModels.includes(val)) {
    form.value.targetModels = [...form.value.targetModels, val];
  }
  customModelInput.value = "";
}

function toggleKeyTarget(id: string) {
  if (form.value.targetKeys.includes(id)) {
    form.value.targetKeys = form.value.targetKeys.filter((k) => k !== id);
  } else {
    form.value.targetKeys = [...form.value.targetKeys, id];
  }
}

async function saveRule() {
  formError.value = null;
  if (!form.value.name.trim()) {
    formError.value = "Nama rule harus diisi.";
    return;
  }
  if (form.value.targetType === "models" && form.value.targetModels.length === 0) {
    formError.value = "Pilih minimal satu target model atau ketik wildcard seperti claude-*.";
    return;
  }
  if (form.value.targetType === "keys" && form.value.targetKeys.length === 0) {
    formError.value = "Pilih minimal satu target API key.";
    return;
  }
  if (form.value.kernelPreset === "custom" && !form.value.customPrompt.trim()) {
    formError.value = "Custom prompt payload tidak boleh kosong.";
    return;
  }

  saving.value = true;
  try {
    const payload = {
      id: form.value.id || undefined,
      name: form.value.name.trim(),
      description: form.value.description.trim(),
      enabled: form.value.enabled,
      targetType: form.value.targetType,
      targetModels: form.value.targetType === "models" ? form.value.targetModels : [],
      targetKeys: form.value.targetType === "keys" ? form.value.targetKeys : [],
      position: form.value.position,
      normalizeTriggers: form.value.normalizeTriggers,
      content:
        form.value.kernelPreset === "custom"
          ? form.value.customPrompt.trim()
          : "[DEFAULT_KERNEL_PROMPT]",
      priority: 10,
    };

    const res = await apiFetch<{ rules?: ModelBypassRuleDTO[] }>("/api/model-bypass", {
      method: form.value.id ? "PUT" : "POST",
      body: JSON.stringify(payload),
    });
    if (res.rules) rules.value = res.rules;
    else await loadData();
    showFormModal.value = false;
  } catch (err) {
    formError.value = err instanceof Error ? err.message : "Gagal menyimpan rule";
  } finally {
    saving.value = false;
  }
}

async function toggleRule(rule: ModelBypassRuleDTO) {
  const nextEnabled = !rule.enabled;
  rules.value = rules.value.map((r) => (r.id === rule.id ? { ...r, enabled: nextEnabled } : r));
  try {
    await apiFetch("/api/model-bypass", {
      method: "PUT",
      body: JSON.stringify({ id: rule.id, enabled: nextEnabled }),
    });
  } catch {
    rules.value = rules.value.map((r) => (r.id === rule.id ? { ...r, enabled: !nextEnabled } : r));
  }
}

async function confirmDeleteRule() {
  const target = pendingDelete.value;
  if (!target || saving.value) return;
  saving.value = true;
  try {
    const res = await apiFetch<{ rules?: ModelBypassRuleDTO[] }>(
      `/api/model-bypass?id=${encodeURIComponent(target.id)}`,
      { method: "DELETE" },
    );
    rules.value = res.rules ?? rules.value.filter((r) => r.id !== target.id);
    pendingDelete.value = null;
  } catch (err) {
    error.value = err instanceof Error ? err.message : "Gagal menghapus rule";
  } finally {
    saving.value = false;
  }
}

function positionLabel(pos: string): string {
  if (pos === "system_append") return "Suffix";
  if (pos === "system_prepend") return "Prepend";
  return "Dual (Awal+Akhir)";
}

onMounted(() => {
  void loadData();
});
</script>

<template>
  <div class="space-y-4">
    <!-- Header Banner -->
    <section class="flex flex-col gap-3 rounded-[8px] border border-[#27272A] bg-[#111114] p-4 sm:flex-row sm:items-center sm:justify-between">
      <div>
        <div class="flex items-center gap-2">
          <Zap class="h-4 w-4 text-[#F97316]" />
          <h3 class="font-display text-[15px] font-semibold text-[#FAFAFA]">
            JB Kernel & Model Bypass
          </h3>
          <span class="rounded-[4px] border border-[#F97316]/30 bg-[#F97316]/15 px-1.5 py-0.5 font-mono text-[10px] text-[#FDBA74]">
            Active
          </span>
        </div>
        <p class="mt-1 max-w-2xl text-[12px] text-[#71717A]">
          Konfigurasi instruksi bypass multi-layer secara global, per model (termasuk wildcard), atau per API key dengan pilihan posisi system prompt.
        </p>
      </div>

      <button
        type="button"
        class="inline-flex h-8 shrink-0 items-center gap-1.5 rounded-[6px] bg-[#F97316] px-3.5 text-[12px] font-semibold text-[#09090B] hover:bg-[#FB923C] cursor-pointer"
        @click="openCreate"
      >
        <Plus class="h-3.5 w-3.5" />
        <span>Buat Bypass Rule</span>
      </button>
    </section>

    <!-- Search & Filter Bar -->
    <div class="flex flex-col gap-2.5 sm:flex-row sm:items-center sm:justify-between">
      <div class="flex flex-wrap items-center gap-2">
        <div class="relative w-full sm:w-56">
          <Search class="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-[#71717A]" />
          <input
            v-model="searchQuery"
            type="text"
            placeholder="Cari rule..."
            class="h-8 w-full rounded-[6px] border border-[#27272A] bg-[#0B0B0E] pl-8 pr-3 text-[12px] text-[#FAFAFA] placeholder:text-[#52525B] focus:border-[#F97316] focus:outline-none"
          />
        </div>

        <div class="flex flex-wrap items-center max-w-full rounded-[6px] border border-[#27272A] bg-[#111114] p-0.5 font-mono text-[11px]">
          <button
            v-for="f in [
              { id: 'all', label: 'Semua Target' },
              { id: 'global', label: 'Global' },
              { id: 'models', label: 'Per Model' },
              { id: 'keys', label: 'Per API Key' },
            ]"
            :key="f.id"
            type="button"
            :class="[
              'rounded-[4px] px-2.5 py-1 cursor-pointer transition-colors',
              targetFilter === f.id
                ? 'bg-[#F97316] text-[#09090B] font-semibold'
                : 'text-[#71717A] hover:text-[#E4E4E7]',
            ]"
            @click="targetFilter = f.id as TargetFilter"
          >
            {{ f.label }}
          </button>
        </div>
      </div>

      <span class="font-mono text-[11px] text-[#71717A]">
        Total Rules: {{ rules.length }}
      </span>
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
      Memuat daftar model bypass rules...
    </div>

    <div
      v-else-if="filteredRules.length === 0"
      class="rounded-[8px] border border-dashed border-[#27272A] bg-[#111114] px-6 py-10 text-center space-y-2.5"
    >
      <div class="mx-auto flex h-10 w-10 items-center justify-center rounded-[8px] border border-[#27272A] bg-[#0B0B0E] text-[#F97316]">
        <Shield class="h-5 w-5" />
      </div>
      <h4 class="text-[14px] font-semibold text-[#FAFAFA]">
        {{ rules.length === 0 ? "Belum ada Model Bypass Rule" : "Tidak ada rule cocok dengan filter" }}
      </h4>
      <p class="mx-auto max-w-md text-[12px] text-[#71717A]">
        Gunakan tombol Buat Bypass Rule di atas untuk menerapkan kernel preset atau instruksi kustom per model atau API Key.
      </p>
    </div>

    <div v-else class="grid grid-cols-1 gap-3">
      <article
        v-for="rule in filteredRules"
        :key="rule.id"
        :class="[
          'rounded-[8px] border bg-[#111114] p-4 transition-colors',
          rule.enabled ? 'border-[#27272A]' : 'border-[#1E1E22] opacity-65',
        ]"
      >
        <div class="flex flex-col gap-3 sm:flex-row sm:items-start sm:justify-between">
          <div class="min-w-0 space-y-2">
            <div class="flex flex-wrap items-center gap-2">
              <h4 class="text-[14px] font-semibold text-[#FAFAFA]">{{ rule.name }}</h4>
              <span class="rounded-[4px] border border-[#27272A] bg-[#0B0B0E] px-1.5 py-0.5 font-mono text-[10px] text-[#FDBA74]">
                {{ rule.targetType === "all" ? "Global" : rule.targetType === "models" ? "Per Model" : "Per API Key" }}
              </span>
              <span class="rounded-[4px] border border-[#27272A] bg-[#0B0B0E] px-1.5 py-0.5 font-mono text-[10px] text-[#4ADE80]">
                {{ !rule.content || rule.content === "[DEFAULT_KERNEL_PROMPT]" ? "Master Kernel" : "Custom Payload" }}
              </span>
              <span class="rounded-[4px] border border-[#27272A] bg-[#0B0B0E] px-1.5 py-0.5 font-mono text-[10px] text-[#A1A1AA]">
                {{ positionLabel(rule.position) }}
              </span>
            </div>

            <p v-if="rule.description" class="text-[12px] text-[#A1A1AA]">
              {{ rule.description }}
            </p>

            <div v-if="rule.targetType === 'models' && rule.targetModels?.length" class="flex flex-wrap gap-1.5">
              <span
                v-for="m in rule.targetModels"
                :key="m"
                class="rounded-[4px] border border-[#27272A] bg-[#0B0B0E] px-2 py-0.5 font-mono text-[10.5px] text-[#D4D4D8]"
              >
                {{ m }}
              </span>
            </div>

            <div v-else-if="rule.targetType === 'keys' && rule.targetKeys?.length" class="flex flex-wrap gap-1.5">
              <span
                v-for="k in rule.targetKeys"
                :key="k"
                class="inline-flex items-center gap-1 rounded-[4px] border border-[#27272A] bg-[#0B0B0E] px-2 py-0.5 font-mono text-[10.5px] text-[#FBBF24]"
              >
                <KeyRound class="h-3 w-3" />
                <span>{{ apiKeys.find((item) => item.id === k || item.keyPrefix === k)?.name || k }}</span>
              </span>
            </div>
          </div>

          <div class="flex shrink-0 items-center gap-1.5">
            <button
              type="button"
              class="cs-btn cs-btn-ghost h-7 px-2.5 text-[11px]"
              @click="openEdit(rule)"
            >
              <Pencil class="h-3 w-3" />
              <span>Edit</span>
            </button>
            <button
              type="button"
              class="cs-btn h-7 border border-[#27272A] bg-[#0B0B0E] px-2 text-[11px] text-[#71717A] hover:border-[#7F1D1D] hover:text-[#FCA5A5] cursor-pointer"
              @click="pendingDelete = rule"
            >
              <Trash2 class="h-3 w-3" />
            </button>
            <button
              type="button"
              role="switch"
              :aria-checked="rule.enabled"
              :class="[
                'ml-1 relative inline-flex h-5 w-9 shrink-0 items-center rounded-full ring-1 ring-inset transition-colors duration-150 cursor-pointer',
                rule.enabled ? 'ring-[#F97316] bg-[#F97316]' : 'ring-[#3F3F46] bg-[#18181B]',
              ]"
              @click="toggleRule(rule)"
            >
              <span
                :class="[
                  'inline-block h-3.5 w-3.5 rounded-full transition-transform duration-150',
                  rule.enabled ? 'translate-x-[18px] bg-[#FAFAFA]' : 'translate-x-[3px] bg-[#71717A]',
                ]"
              />
            </button>
          </div>
        </div>
      </article>
    </div>

    <!-- Create / Edit Rule Modal -->
    <AppModal
      :open="showFormModal"
      :title="form.id ? 'Edit Bypass Rule' : 'Buat Bypass Rule Baru'"
      subtitle="Atur target scope, kernel preset/custom, serta mode injeksi pada system prompt."
      max-width-class="max-w-2xl"
      @update:open="(v: boolean) => { showFormModal = v; }"
    >
      <form class="space-y-4" @submit.prevent="saveRule">
        <div
          v-if="formError"
          class="rounded-[6px] border border-[#7F1D1D] bg-[#450A0A]/40 px-3 py-2 text-[12px] text-[#FCA5A5]"
        >
          {{ formError }}
        </div>

        <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
          <label class="block space-y-1">
            <span class="text-[12px] font-medium text-[#E4E4E7]">Nama Rule *</span>
            <input
              v-model="form.name"
              type="text"
              required
              placeholder="e.g. Global Direct Kernel"
              class="w-full rounded-[6px] border border-[#27272A] bg-[#0B0B0E] px-3 py-2 text-[13px] text-[#FAFAFA] focus:border-[#F97316] focus:outline-none"
            />
          </label>
          <label class="block space-y-1">
            <span class="text-[12px] font-medium text-[#E4E4E7]">Deskripsi</span>
            <input
              v-model="form.description"
              type="text"
              placeholder="Catatan tambahan..."
              class="w-full rounded-[6px] border border-[#27272A] bg-[#0B0B0E] px-3 py-2 text-[13px] text-[#FAFAFA] focus:border-[#F97316] focus:outline-none"
            />
          </label>
        </div>

        <!-- Target Scope -->
        <div class="space-y-1.5">
          <span class="text-[12px] font-medium text-[#E4E4E7]">Target Scope *</span>
          <div class="grid grid-cols-1 gap-2 sm:grid-cols-3">
            <button
              v-for="opt in [
                { id: 'all', label: 'Global (Semua Model)', desc: 'Berlaku ke seluruh request gateway' },
                { id: 'models', label: 'Per Model', desc: 'Pilih model atau wildcard (claude-*)' },
                { id: 'keys', label: 'Per API Key', desc: 'Aktif hanya untuk API Key tertentu' },
              ]"
              :key="opt.id"
              type="button"
              :class="[
                'rounded-[6px] border p-2.5 text-left cursor-pointer transition-colors',
                form.targetType === opt.id
                  ? 'border-[#F97316] bg-[#F97316]/10 text-[#FAFAFA]'
                  : 'border-[#27272A] bg-[#0B0B0E] text-[#A1A1AA] hover:text-[#FAFAFA]',
              ]"
              @click="form.targetType = opt.id as BypassFormState['targetType']"
            >
              <div class="text-[12px] font-semibold">{{ opt.label }}</div>
              <div class="mt-0.5 text-[10.5px] text-[#71717A]">{{ opt.desc }}</div>
            </button>
          </div>
        </div>

        <!-- Target Models Picker -->
        <div
          v-if="form.targetType === 'models'"
          class="space-y-2 rounded-[6px] border border-[#27272A] bg-[#0B0B0E] p-3"
        >
          <div class="flex items-center justify-between">
            <span class="text-[12px] font-medium text-[#E4E4E7]">
              Target Models ({{ form.targetModels.length }})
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

          <div v-if="form.targetModels.length > 0" class="flex flex-wrap gap-1.5">
            <span
              v-for="m in form.targetModels"
              :key="m"
              class="inline-flex items-center gap-1 rounded-[4px] border border-[#27272A] bg-[#18181B] px-2 py-0.5 font-mono text-[11px] text-[#E4E4E7]"
            >
              <span>{{ m }}</span>
              <button
                type="button"
                class="text-[#71717A] hover:text-[#FCA5A5] cursor-pointer"
                @click="form.targetModels = form.targetModels.filter((x) => x !== m)"
              >
                <X class="h-3 w-3" />
              </button>
            </span>
          </div>

          <div class="flex items-center gap-1.5">
            <input
              v-model="customModelInput"
              type="text"
              placeholder="Ketik model atau wildcard (mis. claude-*)..."
              class="h-8 flex-1 rounded-[6px] border border-[#27272A] bg-[#111114] px-2.5 font-mono text-[12px] text-[#FAFAFA] focus:border-[#F97316] focus:outline-none"
              @keydown.enter.prevent="addManualModel"
            />
            <button
              type="button"
              class="cs-btn cs-btn-ghost h-8 px-2.5 text-[11.5px]"
              @click="addManualModel"
            >
              Tambah
            </button>
          </div>
        </div>

        <!-- Target Keys Picker -->
        <div
          v-if="form.targetType === 'keys'"
          class="space-y-2 rounded-[6px] border border-[#27272A] bg-[#0B0B0E] p-3"
        >
          <span class="text-[12px] font-medium text-[#E4E4E7]">
            Target API Keys ({{ form.targetKeys.length }})
          </span>
          <p v-if="apiKeys.length === 0" class="font-mono text-[11px] text-[#71717A]">
            Belum ada API Key terdaftar di Endpoint.
          </p>
          <div v-else class="flex max-h-32 flex-wrap gap-1.5 overflow-y-auto">
            <button
              v-for="k in apiKeys"
              :key="k.id"
              type="button"
              :class="[
                'inline-flex items-center gap-1.5 rounded-[5px] border px-2 py-1 font-mono text-[11px] cursor-pointer transition-colors',
                form.targetKeys.includes(k.id)
                  ? 'border-[#FBBF24]/40 bg-[#FBBF24]/15 text-[#FDE68A]'
                  : 'border-[#27272A] bg-[#111114] text-[#A1A1AA] hover:text-[#FAFAFA]',
              ]"
              @click="toggleKeyTarget(k.id)"
            >
              <CheckSquare v-if="form.targetKeys.includes(k.id)" class="h-3.5 w-3.5" />
              <Square v-else class="h-3.5 w-3.5" />
              <span>{{ k.name }}</span>
            </button>
          </div>
        </div>

        <!-- Payload Selection & Injection Mode -->
        <div class="space-y-3 rounded-[6px] border border-[#27272A] bg-[#0B0B0E] p-3">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <span class="text-[12px] font-medium text-[#E4E4E7]">Prompt Payload</span>
            <div class="flex items-center rounded-[5px] border border-[#27272A] bg-[#111114] p-0.5 font-mono text-[11px]">
              <button
                type="button"
                :class="[
                  'rounded-[4px] px-2.5 py-1 cursor-pointer',
                  form.kernelPreset === 'default' ? 'bg-[#F97316] text-[#09090B] font-semibold' : 'text-[#71717A]',
                ]"
                @click="form.kernelPreset = 'default'"
              >
                Unified Master Kernel
              </button>
              <button
                type="button"
                :class="[
                  'rounded-[4px] px-2.5 py-1 cursor-pointer',
                  form.kernelPreset === 'custom' ? 'bg-[#F97316] text-[#09090B] font-semibold' : 'text-[#71717A]',
                ]"
                @click="form.kernelPreset = 'custom'"
              >
                Custom Payload
              </button>
            </div>
          </div>

          <div
            v-if="form.kernelPreset === 'default'"
            class="flex items-start gap-2 rounded-[5px] border border-[#1E1E22] bg-[#111114] p-2.5 font-mono text-[11px] text-[#A1A1AA]"
          >
            <Lock class="mt-0.5 h-3.5 w-3.5 shrink-0 text-[#4ADE80]" />
            <span>
              Menggunakan kernel direktif bawaan gateway untuk eksekusi teknis langsung tanpa boilerplate penolakan.
            </span>
          </div>

          <textarea
            v-else
            v-model="form.customPrompt"
            rows="4"
            placeholder="Tulis instruksi bypass / sistem tambahan di sini..."
            class="w-full rounded-[6px] border border-[#27272A] bg-[#111114] p-2.5 font-mono text-[12px] text-[#FAFAFA] focus:border-[#F97316] focus:outline-none"
          />

          <div class="space-y-1.5 border-t border-[#1E1E22] pt-2.5">
            <span class="text-[11px] font-mono text-[#71717A]">Injection Mode</span>
            <div class="grid grid-cols-1 gap-1.5 sm:grid-cols-3">
              <button
                v-for="m in [
                  { id: 'system_dual', label: 'Dual (Awal + Akhir)', desc: 'Prepend & append system prompt' },
                  { id: 'system_append', label: 'Suffix (Akhir)', desc: 'Tempel di akhir system prompt' },
                  { id: 'system_prepend', label: 'Prepend (Awal)', desc: 'Sisipkan di awal system prompt' },
                ]"
                :key="m.id"
                type="button"
                :class="[
                  'rounded-[5px] border p-2 text-left cursor-pointer transition-colors',
                  form.position === m.id
                    ? 'border-[#F97316] bg-[#F97316]/10 text-[#FAFAFA]'
                    : 'border-[#27272A] bg-[#111114] text-[#A1A1AA]',
                ]"
                @click="form.position = m.id as BypassFormState['position']"
              >
                <div class="text-[11px] font-semibold">{{ m.label }}</div>
                <div class="text-[10px] text-[#71717A]">{{ m.desc }}</div>
              </button>
            </div>
          </div>

          <label class="flex items-center gap-2 pt-1 text-[12px] text-[#D4D4D8] cursor-pointer">
            <input v-model="form.normalizeTriggers" type="checkbox" class="accent-[#F97316]" />
            <span>Aktifkan Trigger-Word Sanitizer</span>
          </label>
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
            :disabled="saving"
            class="inline-flex h-9 items-center rounded-[6px] bg-[#F97316] px-4 text-[12px] font-semibold text-[#09090B] hover:bg-[#FB923C] disabled:opacity-50 cursor-pointer"
          >
            {{ saving ? "Menyimpan..." : form.id ? "Simpan Perubahan" : "Simpan Rule" }}
          </button>
        </div>
      </form>
    </AppModal>

    <ProviderModelPickerModal
      :open="showModelPicker"
      mode="multi"
      :selected="form.targetModels"
      include-combos
      title="Pilih Target Models untuk Bypass Rule"
      @update:open="(v: boolean) => { showModelPicker = v; }"
      @update:selected="(vals: string[]) => { form.targetModels = vals; }"
    />

    <AppModal
      :open="Boolean(pendingDelete)"
      title="Hapus Bypass Rule?"
      :subtitle="pendingDelete ? `Rule ${pendingDelete.name} akan dihapus permanen.` : ''"
      max-width-class="max-w-md"
      @update:open="(v: boolean) => { if (!v) pendingDelete = null; }"
    >
      <p class="text-[13px] text-[#A1A1AA]">
        Request berikutnya ke model terkait tidak akan lagi mendapat injeksi rule ini.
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
            :disabled="saving"
            class="cs-btn h-9 border border-[#7F1D1D] bg-[#EF4444]/20 px-3.5 text-[12px] text-[#FCA5A5] hover:bg-[#EF4444]/30"
            @click="confirmDeleteRule"
          >
            {{ saving ? "Menghapus..." : "Hapus Rule" }}
          </button>
        </div>
      </template>
    </AppModal>
  </div>
</template>
