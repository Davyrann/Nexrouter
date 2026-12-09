<script setup lang="ts">
import { computed, onMounted, reactive, ref } from "vue";
import {
  AlertTriangle,
  Check,
  Code2,
  Copy,
  Eye,
  EyeOff,
  KeyRound,
  Pencil,
  Plus,
  RefreshCw,
  Search,
  Share2,
  ShieldCheck,
  Trash2,
  X,
} from "@lucide/vue";
import { apiFetch, type ApiKeyDTO } from "@/lib/api";
import { useLiveTopics } from "@/lib/liveSync";
import AppModal from "@/components/AppModal.vue";
import ModelSelectModal from "@/components/endpoint/ModelSelectModal.vue";
import KeyShareModal from "@/components/endpoint/KeyShareModal.vue";
import KeySnippetModal from "@/components/endpoint/KeySnippetModal.vue";

const keys = ref<ApiKeyDTO[]>([]);
const loading = ref(true);
const error = ref<string | null>(null);
const search = ref("");

// Per-session unmasked secrets (only populated when created or rotated in this session)
const rawSecretsById = ref<Record<string, string>>({});
const revealedIds = ref<Set<string>>(new Set());
const copiedKeyId = ref<string | null>(null);
const maskNoticeId = ref<string | null>(null);

// Bulk selection
const selectedIds = ref<Set<string>>(new Set());
const bulkBusy = ref(false);

const showCreateModal = ref(false);
const creating = ref(false);
const createError = ref<string | null>(null);
const createForm = reactive({
  name: "",
  customSlug: "",
  appendSecret: true,
  tokenLimit: "",
  rpmLimit: "",
  tpmLimit: "",
  allowedModels: "*",
  ipWhitelist: "",
  expiresAt: "",
});

const editingKey = ref<ApiKeyDTO | null>(null);
const savingEdit = ref(false);
const editError = ref<string | null>(null);
const editForm = reactive({
  name: "",
  tokenLimit: "",
  rpmLimit: "",
  tpmLimit: "",
  allowedModels: "*",
  ipWhitelist: "",
  expiresAt: "",
});

const modelPickerTarget = ref<"create" | "edit" | null>(null);
const modelPickerValue = computed({
  get() {
    if (modelPickerTarget.value === "edit") return editForm.allowedModels;
    return createForm.allowedModels;
  },
  set(val: string) {
    if (modelPickerTarget.value === "edit") {
      editForm.allowedModels = val;
    } else if (modelPickerTarget.value === "create") {
      createForm.allowedModels = val;
    }
  },
});

const shareKey = ref<ApiKeyDTO | null>(null);
const snippetKey = ref<ApiKeyDTO | null>(null);
const revealedSecret = ref<{ title: string; rawKey: string } | null>(null);
const copiedSecret = ref(false);
const confirmDeleteKey = ref<ApiKeyDTO | null>(null);
const deleting = ref(false);
const rotatingId = ref<string | null>(null);
const togglingIds = ref<Set<string>>(new Set());
let mutationSeq = 0;
let fetchSeq = 0;

const filteredKeys = computed(() => {
  const q = search.value.trim().toLowerCase();
  if (!q) return keys.value;
  return keys.value.filter(
    (k) =>
      k.name.toLowerCase().includes(q) ||
      k.keyMasked.toLowerCase().includes(q) ||
      k.allowedModels.join(",").toLowerCase().includes(q),
  );
});

const selectedCount = computed(() => selectedIds.value.size);

function parseModelChips(csv: string): string[] {
  const trimmed = csv.trim();
  if (!trimmed || trimmed === "*") return [];
  return trimmed
    .split(",")
    .map((s) => s.trim())
    .filter((s) => s && s !== "*");
}

function removeModelChip(target: "create" | "edit", modelId: string) {
  const form = target === "create" ? createForm : editForm;
  const remaining = parseModelChips(form.allowedModels).filter((m) => m !== modelId);
  form.allowedModels = remaining.length > 0 ? remaining.join(", ") : "*";
}

function toISOIfSet(localValue: string): string {
  const trimmed = localValue.trim();
  if (!trimmed) return "";
  const dt = new Date(trimmed);
  if (Number.isNaN(dt.getTime())) return "";
  return dt.toISOString();
}

function toDatetimeLocalValue(iso: string | null): string {
  if (!iso) return "";
  const dt = new Date(iso);
  if (Number.isNaN(dt.getTime())) return "";
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${dt.getFullYear()}-${pad(dt.getMonth() + 1)}-${pad(dt.getDate())}T${pad(dt.getHours())}:${pad(dt.getMinutes())}`;
}

function formatTokens(n: number) {
  if (!n || n <= 0) return "0";
  if (n >= 1_000_000_000) return `${(n / 1_000_000_000).toFixed(2)}B`;
  if (n >= 1_000_000) return `${(n / 1_000_000).toFixed(2)}M`;
  if (n >= 1_000) return `${(n / 1_000).toFixed(1)}K`;
  return n.toLocaleString();
}

function quotaPercent(k: ApiKeyDTO): number {
  if (!k.tokenLimit || k.tokenLimit <= 0) return 100;
  return Math.min(100, Math.max(0, Math.round((k.usedTokens / k.tokenLimit) * 100)));
}

function quotaBarColor(k: ApiKeyDTO): string {
  if (!k.isActive) return "bg-[#52525B]";
  if (!k.tokenLimit || k.tokenLimit <= 0) return "bg-[#F4F4F5]";
  const pct = quotaPercent(k);
  if (pct >= 95) return "bg-[#EF4444]";
  if (pct >= 75) return "bg-[#F59E0B]";
  return "bg-[#F4F4F5]";
}

function displayKeyString(k: ApiKeyDTO): string {
  const raw = rawSecretsById.value[k.id];
  if (raw && revealedIds.value.has(k.id)) return raw;
  return k.keyMasked;
}

function formatModelsBadge(models: string[]): string {
  if (!models || models.length === 0 || (models.length === 1 && models[0] === "*")) {
    return "All";
  }
  if (models.length <= 2) return models.join(", ");
  return `${models[0]}, +${models.length - 1}`;
}

function toggleRevealKey(k: ApiKeyDTO) {
  if (!rawSecretsById.value[k.id]) {
    maskNoticeId.value = maskNoticeId.value === k.id ? null : k.id;
    return;
  }
  maskNoticeId.value = null;
  const next = new Set(revealedIds.value);
  if (next.has(k.id)) next.delete(k.id);
  else next.add(k.id);
  revealedIds.value = next;
}

async function copyKeyString(k: ApiKeyDTO) {
  const text = rawSecretsById.value[k.id] || k.keyMasked;
  try {
    await navigator.clipboard.writeText(text);
    copiedKeyId.value = k.id;
    setTimeout(() => {
      if (copiedKeyId.value === k.id) copiedKeyId.value = null;
    }, 1800);
  } catch {
    // Clipboard unavailable
  }
}

function toggleSelect(id: string) {
  const next = new Set(selectedIds.value);
  if (next.has(id)) next.delete(id);
  else next.add(id);
  selectedIds.value = next;
}

async function bulkSetActive(active: boolean) {
  if (bulkBusy.value || selectedIds.value.size === 0) return;
  bulkBusy.value = true;
  mutationSeq++;
  const ids = Array.from(selectedIds.value);
  const idSet = new Set(ids);
  const previousStates = new Map<string, boolean>();
  for (const item of keys.value) {
    if (idSet.has(item.id)) {
      previousStates.set(item.id, item.isActive);
      item.isActive = active;
    }
  }
  try {
    const updatedList = await Promise.all(
      ids.map((id) =>
        apiFetch<{ key?: ApiKeyDTO }>(`/api/keys/${encodeURIComponent(id)}`, {
          method: "PUT",
          body: JSON.stringify({ isActive: active }),
        }),
      ),
    );
    mutationSeq++;
    const updatedById = new Map<string, ApiKeyDTO>();
    for (const res of updatedList) {
      if (res?.key) updatedById.set(res.key.id, res.key);
    }
    keys.value = keys.value.map((item) => updatedById.get(item.id) ?? item);
    selectedIds.value = new Set();
    error.value = null;
  } catch (err) {
    for (const item of keys.value) {
      const prev = previousStates.get(item.id);
      if (prev !== undefined) item.isActive = prev;
    }
    error.value = err instanceof Error ? err.message : "Gagal memperbarui key terpilih";
  } finally {
    bulkBusy.value = false;
  }
}

async function bulkDeleteSelected() {
  if (bulkBusy.value || selectedIds.value.size === 0) return;
  bulkBusy.value = true;
  mutationSeq++;
  try {
    const ids = Array.from(selectedIds.value);
    await Promise.all(
      ids.map((id) =>
        apiFetch(`/api/keys/${encodeURIComponent(id)}`, { method: "DELETE" }),
      ),
    );
    mutationSeq++;
    const removeSet = new Set(ids);
    keys.value = keys.value.filter((item) => !removeSet.has(item.id));
    selectedIds.value = new Set();
    await refreshKeys(true);
  } catch (err) {
    error.value = err instanceof Error ? err.message : "Gagal menghapus key terpilih";
  } finally {
    bulkBusy.value = false;
  }
}

async function refreshKeys(silent: boolean) {
  const myFetch = ++fetchSeq;
  const startMutation = mutationSeq;
  if (!silent) {
    if (keys.value.length === 0) {
      loading.value = true;
    }
    error.value = null;
  }
  try {
    const res = await apiFetch<{ keys: ApiKeyDTO[] }>("/api/keys");
    if (myFetch !== fetchSeq || startMutation !== mutationSeq) {
      return;
    }
    keys.value = res.keys ?? [];
    error.value = null;
  } catch (err) {
    if (!silent) {
      error.value = err instanceof Error ? err.message : "Gagal memuat daftar API keys";
    }
  } finally {
    if (!silent) {
      loading.value = false;
    }
  }
}

async function loadKeys() {
  await refreshKeys(false);
}

function resetCreateForm() {
  createForm.name = "";
  createForm.customSlug = "";
  createForm.appendSecret = true;
  createForm.tokenLimit = "";
  createForm.rpmLimit = "";
  createForm.tpmLimit = "";
  createForm.allowedModels = "*";
  createForm.ipWhitelist = "";
  createForm.expiresAt = "";
  createError.value = null;
}

async function submitCreate() {
  if (!createForm.name.trim()) {
    createError.value = "Key Name wajib diisi.";
    return;
  }
  creating.value = true;
  createError.value = null;
  try {
    const res = await apiFetch<{ key: ApiKeyDTO; rawKey: string }>("/api/keys", {
      method: "POST",
      body: JSON.stringify({
        name: createForm.name.trim(),
        customSlug: createForm.customSlug.trim() || undefined,
        appendSecret: createForm.appendSecret,
        tokenLimit: Number(createForm.tokenLimit) || 0,
        rpmLimit: Number(createForm.rpmLimit) || 0,
        tpmLimit: Number(createForm.tpmLimit) || 0,
        allowedModels: createForm.allowedModels.trim() || "*",
        ipWhitelist: createForm.ipWhitelist.trim(),
        expiresAt: toISOIfSet(createForm.expiresAt),
      }),
    });
    showCreateModal.value = false;
    resetCreateForm();
    if (res.rawKey) {
      rawSecretsById.value = { ...rawSecretsById.value, [res.key.id]: res.rawKey };
      revealedSecret.value = { title: `API Key "${res.key.name}" Dibuat`, rawKey: res.rawKey };
    }
    mutationSeq++;
    if (res.key) {
      keys.value = [res.key, ...keys.value.filter((item) => item.id !== res.key.id)];
    }
    await refreshKeys(true);
  } catch (err) {
    createError.value = err instanceof Error ? err.message : "Gagal membuat API key";
  } finally {
    creating.value = false;
  }
}

function openEdit(k: ApiKeyDTO) {
  editingKey.value = k;
  editForm.name = k.name;
  editForm.tokenLimit = k.tokenLimit > 0 ? String(k.tokenLimit) : "";
  editForm.rpmLimit = k.rpmLimit > 0 ? String(k.rpmLimit) : "";
  editForm.tpmLimit = k.tpmLimit > 0 ? String(k.tpmLimit) : "";
  editForm.allowedModels = k.allowedModels?.length ? k.allowedModels.join(", ") : "*";
  editForm.ipWhitelist = k.ipWhitelist?.join(", ") || "";
  editForm.expiresAt = toDatetimeLocalValue(k.expiresAt);
  editError.value = null;
}

async function submitEdit() {
  if (!editingKey.value || !editForm.name.trim()) {
    editError.value = "Key Name wajib diisi.";
    return;
  }
  savingEdit.value = true;
  editError.value = null;
  mutationSeq++;
  try {
    const res = await apiFetch<{ key?: ApiKeyDTO }>(
      `/api/keys/${encodeURIComponent(editingKey.value.id)}`,
      {
        method: "PUT",
        body: JSON.stringify({
          name: editForm.name.trim(),
          tokenLimit: Number(editForm.tokenLimit) || 0,
          rpmLimit: Number(editForm.rpmLimit) || 0,
          tpmLimit: Number(editForm.tpmLimit) || 0,
          allowedModels: editForm.allowedModels.trim() || "*",
          ipWhitelist: editForm.ipWhitelist.trim(),
          expiresAt: toISOIfSet(editForm.expiresAt),
        }),
      },
    );
    mutationSeq++;
    if (res?.key) {
      const idx = keys.value.findIndex((item) => item.id === res.key!.id);
      if (idx !== -1) keys.value[idx] = res.key;
    }
    editingKey.value = null;
    await refreshKeys(true);
  } catch (err) {
    editError.value = err instanceof Error ? err.message : "Gagal memperbarui API key";
  } finally {
    savingEdit.value = false;
  }
}

async function toggleActive(k: ApiKeyDTO) {
  if (togglingIds.value.has(k.id)) return;
  const prevActive = k.isActive;
  const nextActive = !prevActive;
  k.isActive = nextActive;
  mutationSeq++;
  const nextSet = new Set(togglingIds.value);
  nextSet.add(k.id);
  togglingIds.value = nextSet;
  error.value = null;

  try {
    const res = await apiFetch<{ key?: ApiKeyDTO }>(`/api/keys/${encodeURIComponent(k.id)}`, {
      method: "PUT",
      body: JSON.stringify({ isActive: nextActive }),
    });
    mutationSeq++;
    if (res?.key) {
      const idx = keys.value.findIndex((item) => item.id === k.id);
      if (idx !== -1) {
        keys.value[idx] = res.key;
      }
    }
  } catch (err) {
    const idx = keys.value.findIndex((item) => item.id === k.id);
    if (idx !== -1) {
      keys.value[idx].isActive = prevActive;
    }
    error.value = err instanceof Error ? err.message : "Gagal mengubah status key";
  } finally {
    const afterSet = new Set(togglingIds.value);
    afterSet.delete(k.id);
    togglingIds.value = afterSet;
  }
}

async function rotateKey(k: ApiKeyDTO) {
  rotatingId.value = k.id;
  mutationSeq++;
  try {
    const res = await apiFetch<{ key: ApiKeyDTO; rawKey?: string }>(
      `/api/keys/${encodeURIComponent(k.id)}/rotate`,
      { method: "POST" },
    );
    mutationSeq++;
    if (res.rawKey) {
      rawSecretsById.value = { ...rawSecretsById.value, [k.id]: res.rawKey };
      revealedSecret.value = { title: `API Key "${k.name}" Dirotasi`, rawKey: res.rawKey };
    }
    if (res.key) {
      const idx = keys.value.findIndex((item) => item.id === k.id);
      if (idx !== -1) keys.value[idx] = res.key;
    }
    await refreshKeys(true);
  } catch (err) {
    error.value = err instanceof Error ? err.message : "Gagal merotasi key";
  } finally {
    rotatingId.value = null;
  }
}

async function confirmDelete() {
  if (!confirmDeleteKey.value) return;
  deleting.value = true;
  mutationSeq++;
  const targetId = confirmDeleteKey.value.id;
  try {
    await apiFetch(`/api/keys/${encodeURIComponent(targetId)}`, {
      method: "DELETE",
    });
    mutationSeq++;
    keys.value = keys.value.filter((item) => item.id !== targetId);
    confirmDeleteKey.value = null;
    await refreshKeys(true);
  } catch (err) {
    error.value = err instanceof Error ? err.message : "Gagal menghapus API key";
  } finally {
    deleting.value = false;
  }
}

async function copySecret() {
  if (!revealedSecret.value) return;
  try {
    await navigator.clipboard.writeText(revealedSecret.value.rawKey);
    copiedSecret.value = true;
    setTimeout(() => {
      copiedSecret.value = false;
    }, 1800);
  } catch {
    // Clipboard unavailable
  }
}

onMounted(() => refreshKeys(false));
useLiveTopics(["keys", "reconnect"], () => {
  void refreshKeys(true);
});
</script>

<template>
  <section id="api-keys" class="rounded-[8px] border border-[#27272A] bg-[#111114] p-4 sm:p-5 space-y-4">
    <!-- Section Header -->
    <div class="flex flex-wrap items-center justify-between gap-3">
      <div class="flex items-center gap-2.5">
        <KeyRound class="h-4 w-4 text-[#A1A1AA] shrink-0" />
        <h2 class="font-mono text-[12px] font-semibold uppercase tracking-[0.06em] text-[#FAFAFA]">
          vault.api_keys
        </h2>
        <span class="text-[11px] font-mono text-[#71717A]">
          ({{ keys.length }})
        </span>
      </div>

      <button
        type="button"
        class="cs-btn cs-btn-primary h-9 px-3 text-[12px]"
        @click="
          resetCreateForm();
          showCreateModal = true;
        "
      >
        <Plus class="h-3.5 w-3.5" />
        <span>Add Key</span>
      </button>
    </div>

    <!-- Search + Bulk Action Bar -->
    <div class="flex flex-col sm:flex-row sm:items-center gap-2.5">
      <div class="relative flex-1">
        <Search class="pointer-events-none absolute left-3 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-[#71717A]" />
        <input
          v-model="search"
          type="search"
          placeholder="Filter by key name, prefix, or allowed model..."
          class="cs-input h-9 w-full pl-9 pr-3 font-mono text-[12px] placeholder:text-[#52525B]"
        />
      </div>

      <div v-if="selectedCount > 0" class="flex flex-wrap items-center gap-2">
        <span class="font-mono text-[12px] text-[#D4D4D8]">{{ selectedCount }} selected</span>
        <button
          type="button"
          class="cs-btn cs-btn-ghost h-8 px-2.5 text-[12px]"
          :disabled="bulkBusy"
          @click="bulkSetActive(true)"
        >
          Aktifkan
        </button>
        <button
          type="button"
          class="cs-btn cs-btn-ghost h-8 px-2.5 text-[12px]"
          :disabled="bulkBusy"
          @click="bulkSetActive(false)"
        >
          Nonaktifkan
        </button>
        <button
          type="button"
          class="cs-btn h-8 border border-[#7F1D1D] bg-[#450A0A]/50 px-2.5 text-[12px] text-[#FCA5A5] hover:bg-[#7F1D1D]/60"
          :disabled="bulkBusy"
          @click="bulkDeleteSelected"
        >
          Hapus
        </button>
      </div>
    </div>

    <!-- States: Loading / Error / Empty / List -->
    <div v-if="loading" class="font-mono text-[12px] text-[#71717A]">
      Memuat daftar API keys dari gateway...
    </div>

    <div
      v-else-if="error"
      class="flex items-center justify-between gap-3 rounded-[6px] border border-[#7F1D1D] bg-[#450A0A]/40 px-4 py-3 text-[13px] text-[#FCA5A5]"
    >
      <span>{{ error }}</span>
      <button type="button" class="cs-btn cs-btn-ghost h-8 px-3 text-[12px]" @click="loadKeys">
        Coba lagi
      </button>
    </div>

    <div
      v-else-if="keys.length === 0"
      class="rounded-[6px] border border-dashed border-[#27272A] bg-[#09090B] px-5 py-8 text-center space-y-2"
    >
      <KeyRound class="mx-auto h-5 w-5 text-[#71717A]" />
      <div class="text-[14px] font-medium text-[#FAFAFA]">Belum ada virtual API key</div>
      <p class="text-[12px] text-[#71717A]">
        Buat API key pertama Anda untuk membatasi akses dan memantau kuota penggunaan per klien.
      </p>
    </div>

    <div
      v-else-if="filteredKeys.length === 0"
      class="rounded-[6px] border border-[#27272A] bg-[#09090B] px-4 py-5 font-mono text-[12px] text-[#71717A]"
    >
      Tidak ada API key yang cocok dengan pencarian "{{ search }}".
    </div>

    <!-- Key Cards Stack -->
    <div v-else class="space-y-2.5">
      <article
        v-for="k in filteredKeys"
        :key="k.id"
        :class="[
          'rounded-[6px] border border-[#27272A] border-l-2 bg-[#09090B] p-4 space-y-3 transition-colors',
          k.isActive ? 'border-l-[#F4F4F5]' : 'border-l-[#3F3F46]',
        ]"
      >
        <div class="flex items-center justify-between gap-3">
          <div class="flex items-center gap-2.5 min-w-0">
            <input
              type="checkbox"
              :checked="selectedIds.has(k.id)"
              :aria-label="`Pilih ${k.name}`"
              class="h-4 w-4 shrink-0 rounded-[4px] border-[#3F3F46] bg-[#111114] accent-[#F4F4F5] cursor-pointer"
              @change="toggleSelect(k.id)"
            />
            <h3 class="truncate text-[14px] font-semibold text-[#FAFAFA]">
              {{ k.name }}
            </h3>
            <span
              :class="[
                'inline-flex h-5 shrink-0 items-center rounded-[4px] px-1.5 font-mono text-[10px] font-medium',
                k.isActive ? 'cs-ambient-ok' : 'cs-ambient-idle',
              ]"
            >
              {{ k.isActive ? "active" : "disabled" }}
            </span>
          </div>

          <div class="flex items-center gap-2 shrink-0">
            <button
              type="button"
              role="switch"
              :aria-label="`Toggle ${k.name}`"
              :aria-checked="k.isActive"
              :disabled="togglingIds.has(k.id)"
              :class="[
                'relative inline-flex h-5 w-9 shrink-0 items-center rounded-full ring-1 ring-inset transition-colors duration-150 focus:outline-none focus-visible:ring-2 focus-visible:ring-[#71717A] cursor-pointer disabled:cursor-wait',
                k.isActive
                  ? 'ring-[#F4F4F5] bg-[#F4F4F5]'
                  : 'ring-[#3F3F46] bg-[#18181B]',
              ]"
              @click="toggleActive(k)"
            >
              <span
                :class="[
                  'inline-block h-3.5 w-3.5 rounded-full transition-transform duration-150',
                  k.isActive ? 'translate-x-[18px] bg-[#09090B]' : 'translate-x-[3px] bg-[#71717A]',
                ]"
              />
            </button>

            <div class="hidden sm:flex items-center gap-1 border-l border-[#1E1E22] pl-2">
              <button
                type="button"
                class="inline-flex h-8 w-8 items-center justify-center rounded-[5px] text-[#71717A] hover:bg-[#18181B] hover:text-[#FAFAFA] cursor-pointer transition-colors"
                :aria-label="`Edit ${k.name}`"
                title="Edit"
                @click="openEdit(k)"
              >
                <Pencil class="h-3.5 w-3.5" />
              </button>
              <button
                type="button"
                class="inline-flex h-8 w-8 items-center justify-center rounded-[5px] text-[#71717A] hover:bg-[#18181B] hover:text-[#FAFAFA] cursor-pointer transition-colors"
                :aria-label="`Snippet ${k.name}`"
                title="Code Snippet"
                @click="snippetKey = k"
              >
                <Code2 class="h-3.5 w-3.5" />
              </button>
              <button
                type="button"
                class="inline-flex h-8 w-8 items-center justify-center rounded-[5px] text-[#71717A] hover:bg-[#18181B] hover:text-[#FAFAFA] cursor-pointer transition-colors"
                :aria-label="`Rotasi ${k.name}`"
                title="Rotate Key"
                :disabled="rotatingId === k.id"
                @click="rotateKey(k)"
              >
                <RefreshCw :class="['h-3.5 w-3.5', rotatingId === k.id ? 'animate-spin' : '']" />
              </button>
              <button
                type="button"
                class="inline-flex h-8 w-8 items-center justify-center rounded-[5px] text-[#71717A] hover:bg-[#18181B] hover:text-[#FAFAFA] cursor-pointer transition-colors"
                :aria-label="`Share ${k.name}`"
                title="Share Usage Link"
                @click="shareKey = k"
              >
                <Share2 class="h-3.5 w-3.5" />
              </button>
              <button
                type="button"
                class="inline-flex h-8 w-8 items-center justify-center rounded-[5px] text-[#71717A] hover:bg-[#450A0A]/50 hover:text-[#FCA5A5] cursor-pointer transition-colors"
                :aria-label="`Hapus ${k.name}`"
                title="Delete"
                @click="confirmDeleteKey = k"
              >
                <Trash2 class="h-3.5 w-3.5" />
              </button>
            </div>
          </div>
        </div>

        <div class="space-y-1.5">
          <div class="flex items-center justify-between gap-2 rounded-[5px] border border-[#27272A] bg-[#111114] px-3 py-1.5 min-w-0">
            <code class="min-w-0 flex-1 truncate text-[12px] font-mono text-[#E4E4E7]">
              {{ displayKeyString(k) }}
            </code>
            <div class="flex items-center gap-1 shrink-0">
              <button
                type="button"
                class="inline-flex h-8 w-8 sm:h-7 sm:w-7 items-center justify-center rounded-[4px] text-[#71717A] hover:bg-[#18181B] hover:text-[#FAFAFA] cursor-pointer transition-colors"
                :aria-label="revealedIds.has(k.id) ? 'Sembunyikan key' : 'Tampilkan key'"
                :title="rawSecretsById[k.id] ? 'Toggle visibility' : 'Masked by server (use Rotate for new copy)'"
                @click="toggleRevealKey(k)"
              >
                <EyeOff v-if="rawSecretsById[k.id] && revealedIds.has(k.id)" class="h-3.5 w-3.5" />
                <Eye v-else class="h-3.5 w-3.5" />
              </button>
              <button
                type="button"
                class="inline-flex h-8 w-8 sm:h-7 sm:w-7 items-center justify-center rounded-[4px] text-[#71717A] hover:bg-[#18181B] hover:text-[#FAFAFA] cursor-pointer transition-colors"
                :aria-label="`Salin ${k.name}`"
                title="Copy"
                @click="copyKeyString(k)"
              >
                <Check v-if="copiedKeyId === k.id" class="h-3.5 w-3.5 text-[#22C55E]" />
                <Copy v-else class="h-3.5 w-3.5" />
              </button>
            </div>
          </div>

          <p v-if="maskNoticeId === k.id" class="text-[11px] text-[#71717A] px-1">
            Key penuh hanya ditampilkan saat dibuat atau dirotasi. Gunakan tombol <strong>Rotate</strong> untuk mendapatkan kunci baru.
          </p>
        </div>

        <div class="space-y-2">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <div class="flex items-center gap-2 font-mono text-[11px] text-[#A1A1AA]">
              <span>quota.usage</span>
            </div>

            <span
              class="inline-flex items-center rounded-[4px] border border-[#27272A] bg-[#18181B] px-2 py-0.5 text-[11px] font-mono font-medium text-[#D4D4D8] tabular-nums"
            >
              <template v-if="k.tokenLimit <= 0">
                unlimited ({{ formatTokens(k.usedTokens) }} used)
              </template>
              <template v-else>
                {{ quotaPercent(k) }}% ({{ formatTokens(k.usedTokens) }} / {{ formatTokens(k.tokenLimit) }})
              </template>
            </span>
          </div>

          <div class="h-1 w-full overflow-hidden rounded-full bg-[#18181B]">
            <div
              :class="['h-full rounded-full transition-all duration-200', quotaBarColor(k)]"
              :style="{ width: `${quotaPercent(k)}%` }"
            />
          </div>
        </div>

        <div class="flex flex-wrap items-center gap-1.5">
          <span
            class="inline-flex items-center rounded-[4px] border border-[#27272A] bg-[#111114] px-2 py-0.5 text-[11px] font-mono text-[#E4E4E7] tabular-nums"
          >
            tokens: {{ formatTokens(k.usedTokens) }} / {{ k.tokenLimit > 0 ? formatTokens(k.tokenLimit) : "inf" }}
          </span>
          <span
            class="inline-flex items-center rounded-[4px] border border-[#27272A] bg-[#111114] px-2 py-0.5 text-[11px] font-mono text-[#A1A1AA]"
          >
            models: {{ formatModelsBadge(k.allowedModels) }}
          </span>
          <span
            v-if="k.rpmLimit > 0"
            class="inline-flex items-center rounded-[4px] border border-[#27272A] bg-[#111114] px-2 py-0.5 text-[11px] font-mono text-[#A1A1AA] tabular-nums"
          >
            rpm: {{ k.rpmLimit }}
          </span>
          <span
            v-if="k.tpmLimit > 0"
            class="inline-flex items-center rounded-[4px] border border-[#27272A] bg-[#111114] px-2 py-0.5 text-[11px] font-mono text-[#A1A1AA] tabular-nums"
          >
            tpm: {{ formatTokens(k.tpmLimit) }}
          </span>
          <span
            v-if="k.ipWhitelist?.length"
            class="inline-flex items-center rounded-[4px] border border-[#27272A] bg-[#111114] px-2 py-0.5 text-[11px] font-mono text-[#A1A1AA]"
          >
            ip: {{ k.ipWhitelist.length }} rules
          </span>
          <span
            v-if="k.expiresAt"
            class="inline-flex items-center rounded-[4px] border border-[#27272A] bg-[#111114] px-2 py-0.5 text-[11px] font-mono text-[#A1A1AA]"
          >
            exp: {{ new Date(k.expiresAt).toLocaleDateString() }}
          </span>
        </div>

        <div class="grid grid-cols-5 gap-1.5 border-t border-[#1E1E22] pt-3 sm:hidden">
          <button
            type="button"
            class="inline-flex h-10 items-center justify-center rounded-[6px] border border-[#27272A] bg-[#111114] text-[#D4D4D8] active:bg-[#18181B]"
            :aria-label="`Edit ${k.name}`"
            @click="openEdit(k)"
          >
            <Pencil class="h-4 w-4" />
          </button>
          <button
            type="button"
            class="inline-flex h-10 items-center justify-center rounded-[6px] border border-[#27272A] bg-[#111114] text-[#D4D4D8] active:bg-[#18181B]"
            :aria-label="`Snippet ${k.name}`"
            @click="snippetKey = k"
          >
            <Code2 class="h-4 w-4" />
          </button>
          <button
            type="button"
            class="inline-flex h-10 items-center justify-center rounded-[6px] border border-[#27272A] bg-[#111114] text-[#D4D4D8] active:bg-[#18181B]"
            :aria-label="`Rotasi ${k.name}`"
            :disabled="rotatingId === k.id"
            @click="rotateKey(k)"
          >
            <RefreshCw :class="['h-4 w-4', rotatingId === k.id ? 'animate-spin' : '']" />
          </button>
          <button
            type="button"
            class="inline-flex h-10 items-center justify-center rounded-[6px] border border-[#27272A] bg-[#111114] text-[#D4D4D8] active:bg-[#18181B]"
            :aria-label="`Share ${k.name}`"
            @click="shareKey = k"
          >
            <Share2 class="h-4 w-4" />
          </button>
          <button
            type="button"
            class="inline-flex h-10 items-center justify-center rounded-[6px] border border-[#7F1D1D] bg-[#450A0A]/40 text-[#FCA5A5] active:bg-[#7F1D1D]/50"
            :aria-label="`Hapus ${k.name}`"
            @click="confirmDeleteKey = k"
          >
            <Trash2 class="h-4 w-4" />
          </button>
        </div>
      </article>
    </div>

    <!-- Create API Key Modal -->
    <AppModal
      :open="showCreateModal"
      title="Create API Key"
      subtitle="Buat virtual API key baru beserta batas kuota dan akses model."
      @close="showCreateModal = false"
    >
      <template #icon>
        <div class="flex h-9 w-9 shrink-0 items-center justify-center rounded-[6px] border border-[#27272A] bg-[#18181B] text-[#FAFAFA]">
          <KeyRound class="h-4 w-4" />
        </div>
      </template>

      <form id="create-key-form" class="space-y-4" @submit.prevent="submitCreate">
        <p v-if="createError" class="rounded-[6px] border border-[#7F1D1D] bg-[#450A0A]/40 px-3 py-2 text-[13px] text-[#FCA5A5]">
          {{ createError }}
        </p>

        <!-- Group 1: Identity -->
        <div class="rounded-[8px] border border-[#27272A] bg-[#09090B] p-4 space-y-4">
          <label class="block space-y-1.5">
            <span class="text-[12px] font-medium text-[#D4D4D8]">Key Name</span>
            <input
              v-model="createForm.name"
              type="text"
              required
              placeholder="Production Key"
              class="cs-input h-9 w-full px-3 text-[13px] placeholder:text-[#52525B]"
            />
          </label>

          <div class="space-y-1.5">
            <label class="block space-y-1.5">
              <span class="text-[12px] font-medium text-[#D4D4D8]">Custom API Key (Optional)</span>
              <input
                v-model="createForm.customSlug"
                type="text"
                :maxlength="createForm.appendSecret ? 19 : 35"
                placeholder="e.g. my-key, 1, api-dev (or leave empty to auto-generate)"
                class="cs-input h-9 w-full px-3 text-[12px] font-mono placeholder:text-[#52525B]"
              />
            </label>
            <p class="text-[11px] text-[#71717A]">
              {{
                createForm.appendSecret
                  ? "Mode Encrypt: Maksimal 19 digit (total output key 35 digit)."
                  : "Mode Non-Encrypt: Maksimal 35 digit (panjang sesuai input 1-35 digit)."
              }}
            </p>
            <label
              v-if="createForm.customSlug.trim()"
              class="inline-flex items-center gap-2 pt-1 text-[12px] text-[#D4D4D8] cursor-pointer"
            >
              <input
                v-model="createForm.appendSecret"
                type="checkbox"
                class="h-4 w-4 rounded accent-[#F4F4F5]"
              />
              <span>Mode Encrypt (tambahkan suffix CRC 35 digit)</span>
            </label>
          </div>
        </div>

        <!-- Group 2: Quotas & Rate Limits -->
        <div class="rounded-[8px] border border-[#27272A] bg-[#09090B] p-4 space-y-4">
          <div class="space-y-1.5">
            <label class="block space-y-1.5">
              <span class="text-[12px] font-medium text-[#D4D4D8]">Token Limit (0 for unlimited)</span>
              <input
                v-model="createForm.tokenLimit"
                type="number"
                min="0"
                placeholder="e.g. 88000000"
                class="cs-input h-9 w-full px-3 font-mono text-[13px] placeholder:text-[#52525B]"
              />
            </label>
            <p class="text-[11px] text-[#71717A]">0 or leave empty for unlimited</p>
          </div>

          <div class="grid gap-3 sm:grid-cols-2">
            <div class="space-y-1.5">
              <label class="block space-y-1.5">
                <span class="text-[12px] font-medium text-[#D4D4D8]">RPM Limit (0: unlimited)</span>
                <input
                  v-model="createForm.rpmLimit"
                  type="number"
                  min="0"
                  placeholder="0"
                  class="cs-input h-9 w-full px-3 font-mono text-[13px] placeholder:text-[#52525B]"
                />
              </label>
              <p class="text-[11px] text-[#71717A]">Max requests/min</p>
            </div>

            <div class="space-y-1.5">
              <label class="block space-y-1.5">
                <span class="text-[12px] font-medium text-[#D4D4D8]">TPM Limit (0: unlimited)</span>
                <input
                  v-model="createForm.tpmLimit"
                  type="number"
                  min="0"
                  placeholder="0"
                  class="cs-input h-9 w-full px-3 font-mono text-[13px] placeholder:text-[#52525B]"
                />
              </label>
              <p class="text-[11px] text-[#71717A]">Max tokens/min</p>
            </div>
          </div>
        </div>

        <!-- Group 3: Access Restrictions -->
        <div class="rounded-[8px] border border-[#27272A] bg-[#09090B] p-4 space-y-4">
          <div class="space-y-1.5">
            <div class="flex items-center justify-between gap-2">
              <span class="text-[12px] font-medium text-[#D4D4D8]">Allowed Models</span>
              <button
                type="button"
                class="cs-btn cs-btn-ghost h-7 px-2.5 text-[11px]"
                @click="modelPickerTarget = 'create'"
              >
                <Plus class="h-3 w-3" />
                <span>Select Models</span>
              </button>
            </div>
            <input
              v-model="createForm.allowedModels"
              type="text"
              placeholder="*"
              aria-label="Allowed Models"
              class="cs-input h-9 w-full px-3 text-[12px] font-mono placeholder:text-[#52525B]"
            />
            <div v-if="parseModelChips(createForm.allowedModels).length > 0" class="flex flex-wrap gap-1.5 pt-1">
              <span
                v-for="modelId in parseModelChips(createForm.allowedModels)"
                :key="modelId"
                class="inline-flex items-center gap-1 rounded-[4px] border border-[#27272A] bg-[#111114] px-2 py-0.5 text-[11px] font-mono text-[#E4E4E7]"
              >
                <span>{{ modelId }}</span>
                <button
                  type="button"
                  class="text-[#71717A] hover:text-white cursor-pointer"
                  :aria-label="`Hapus ${modelId}`"
                  @click="removeModelChip('create', modelId)"
                >
                  <X class="h-3 w-3" />
                </button>
              </span>
            </div>
            <p class="text-[11px] text-[#71717A]">Pick models with Select Models. * allows all models.</p>
          </div>

          <div class="space-y-1.5">
            <label class="block space-y-1.5">
              <span class="text-[12px] font-medium text-[#D4D4D8]">IP Whitelist</span>
              <input
                v-model="createForm.ipWhitelist"
                type="text"
                placeholder="e.g. 192.168.1.1, 103.20.10.5 (Leave empty to allow all)"
                class="cs-input h-9 w-full px-3 text-[12px] font-mono placeholder:text-[#52525B]"
              />
            </label>
            <p class="text-[11px] text-[#71717A]">Leave empty to allow access from any IP address</p>
          </div>

          <div class="space-y-1.5">
            <label class="block space-y-1.5">
              <span class="text-[12px] font-medium text-[#D4D4D8]">Expiry Date (optional)</span>
              <input
                v-model="createForm.expiresAt"
                type="datetime-local"
                class="cs-input h-9 w-full px-3 text-[12px] font-mono"
              />
            </label>
            <p class="text-[11px] text-[#71717A]">Key stops working after this date; leave empty for no expiry</p>
          </div>
        </div>
      </form>

      <template #footer>
        <div class="flex items-center justify-end gap-2.5">
          <button type="button" class="cs-btn cs-btn-ghost h-9 px-4 text-[12px]" @click="showCreateModal = false">
            Cancel
          </button>
          <button type="submit" form="create-key-form" class="cs-btn cs-btn-primary h-9 px-4 text-[12px]" :disabled="creating">
            {{ creating ? "Creating..." : "Create Key" }}
          </button>
        </div>
      </template>
    </AppModal>

    <!-- Edit API Key Modal -->
    <AppModal
      :open="editingKey !== null"
      title="Edit API Key"
      :subtitle="editingKey ? `Perbarui kuota dan akses untuk ${editingKey.name}` : ''"
      @close="editingKey = null"
    >
      <template #icon>
        <div class="flex h-9 w-9 shrink-0 items-center justify-center rounded-[6px] border border-[#27272A] bg-[#18181B] text-[#FAFAFA]">
          <Pencil class="h-4 w-4" />
        </div>
      </template>

      <form id="edit-key-form" class="space-y-4" @submit.prevent="submitEdit">
        <p v-if="editError" class="rounded-[6px] border border-[#7F1D1D] bg-[#450A0A]/40 px-3 py-2 text-[13px] text-[#FCA5A5]">
          {{ editError }}
        </p>

        <div class="rounded-[8px] border border-[#27272A] bg-[#09090B] p-4 space-y-4">
          <label class="block space-y-1.5">
            <span class="text-[12px] font-medium text-[#D4D4D8]">Key Name</span>
            <input
              v-model="editForm.name"
              type="text"
              required
              placeholder="Production Key"
              class="cs-input h-9 w-full px-3 text-[13px]"
            />
          </label>
        </div>

        <div class="rounded-[8px] border border-[#27272A] bg-[#09090B] p-4 space-y-4">
          <div class="space-y-1.5">
            <label class="block space-y-1.5">
              <span class="text-[12px] font-medium text-[#D4D4D8]">Token Limit (0 for unlimited)</span>
              <input
                v-model="editForm.tokenLimit"
                type="number"
                min="0"
                placeholder="e.g. 88000000"
                class="cs-input h-9 w-full px-3 font-mono text-[13px] placeholder:text-[#52525B]"
              />
            </label>
            <p class="text-[11px] text-[#71717A]">0 or leave empty for unlimited</p>
          </div>

          <div class="grid gap-3 sm:grid-cols-2">
            <div class="space-y-1.5">
              <label class="block space-y-1.5">
                <span class="text-[12px] font-medium text-[#D4D4D8]">RPM Limit (0: unlimited)</span>
                <input
                  v-model="editForm.rpmLimit"
                  type="number"
                  min="0"
                  placeholder="0"
                  class="cs-input h-9 w-full px-3 font-mono text-[13px] placeholder:text-[#52525B]"
                />
              </label>
              <p class="text-[11px] text-[#71717A]">Max requests/min</p>
            </div>
            <div class="space-y-1.5">
              <label class="block space-y-1.5">
                <span class="text-[12px] font-medium text-[#D4D4D8]">TPM Limit (0: unlimited)</span>
                <input
                  v-model="editForm.tpmLimit"
                  type="number"
                  min="0"
                  placeholder="0"
                  class="cs-input h-9 w-full px-3 font-mono text-[13px] placeholder:text-[#52525B]"
                />
              </label>
              <p class="text-[11px] text-[#71717A]">Max tokens/min</p>
            </div>
          </div>
        </div>

        <div class="rounded-[8px] border border-[#27272A] bg-[#09090B] p-4 space-y-4">
          <div class="space-y-1.5">
            <div class="flex items-center justify-between gap-2">
              <span class="text-[12px] font-medium text-[#D4D4D8]">Allowed Models</span>
              <button
                type="button"
                class="cs-btn cs-btn-ghost h-7 px-2.5 text-[11px]"
                @click="modelPickerTarget = 'edit'"
              >
                <Plus class="h-3 w-3" />
                <span>Select Models</span>
              </button>
            </div>
            <input
              v-model="editForm.allowedModels"
              type="text"
              placeholder="*"
              aria-label="Allowed Models"
              class="cs-input h-9 w-full px-3 text-[12px] font-mono"
            />
            <div v-if="parseModelChips(editForm.allowedModels).length > 0" class="flex flex-wrap gap-1.5 pt-1">
              <span
                v-for="modelId in parseModelChips(editForm.allowedModels)"
                :key="modelId"
                class="inline-flex items-center gap-1 rounded-[4px] border border-[#27272A] bg-[#111114] px-2 py-0.5 text-[11px] font-mono text-[#E4E4E7]"
              >
                <span>{{ modelId }}</span>
                <button
                  type="button"
                  class="text-[#71717A] hover:text-white cursor-pointer"
                  :aria-label="`Hapus ${modelId}`"
                  @click="removeModelChip('edit', modelId)"
                >
                  <X class="h-3 w-3" />
                </button>
              </span>
            </div>
            <p class="text-[11px] text-[#71717A]">Pick models with Select Models. * allows all models.</p>
          </div>

          <div class="space-y-1.5">
            <label class="block space-y-1.5">
              <span class="text-[12px] font-medium text-[#D4D4D8]">IP Whitelist</span>
              <input
                v-model="editForm.ipWhitelist"
                type="text"
                placeholder="e.g. 192.168.1.1, 103.20.10.5 (Leave empty to allow all)"
                class="cs-input h-9 w-full px-3 text-[12px] font-mono placeholder:text-[#52525B]"
              />
            </label>
            <p class="text-[11px] text-[#71717A]">Leave empty to allow access from any IP address</p>
          </div>

          <div class="space-y-1.5">
            <label class="block space-y-1.5">
              <span class="text-[12px] font-medium text-[#D4D4D8]">Expiry Date (optional)</span>
              <input
                v-model="editForm.expiresAt"
                type="datetime-local"
                class="cs-input h-9 w-full px-3 text-[12px] font-mono"
              />
            </label>
            <p class="text-[11px] text-[#71717A]">Key stops working after this date; leave empty for no expiry</p>
          </div>
        </div>
      </form>

      <template #footer>
        <div class="flex items-center justify-end gap-2.5">
          <button type="button" class="cs-btn cs-btn-ghost h-9 px-4 text-[12px]" @click="editingKey = null">
            Cancel
          </button>
          <button type="submit" form="edit-key-form" class="cs-btn cs-btn-primary h-9 px-4 text-[12px]" :disabled="savingEdit">
            {{ savingEdit ? "Saving..." : "Save Changes" }}
          </button>
        </div>
      </template>
    </AppModal>

    <!-- Model Picker Modal -->
    <ModelSelectModal
      :open="modelPickerTarget !== null"
      v-model="modelPickerValue"
      @update:open="(val) => { if (!val) modelPickerTarget = null; }"
    />

    <!-- Key Share Modal -->
    <KeyShareModal :api-key="shareKey" @close="shareKey = null" />

    <!-- Key Code Snippet Modal -->
    <KeySnippetModal
      :api-key="snippetKey"
      :raw-secret="snippetKey ? rawSecretsById[snippetKey.id] : undefined"
      @close="snippetKey = null"
    />

    <!-- One-Time Raw Secret Reveal Modal -->
    <AppModal
      :open="revealedSecret !== null"
      :title="revealedSecret?.title ?? ''"
      subtitle="Simpan kunci rahasia ini di tempat aman."
      size="md"
      :close-on-backdrop="false"
      @close="revealedSecret = null"
    >
      <template #icon>
        <div class="flex h-9 w-9 shrink-0 items-center justify-center rounded-[6px] border border-[#27272A] bg-[#18181B] text-[#22C55E]">
          <ShieldCheck class="h-4 w-4" />
        </div>
      </template>

      <div class="space-y-3">
        <p class="rounded-[6px] border border-[#78350F] bg-[#451A03]/30 px-3.5 py-2.5 text-[12px] text-[#FDE68A]">
          Salin kunci ini sekarang. Demi keamanan, kunci penuh tidak ditampilkan kembali setelah dialog ini ditutup.
        </p>

        <div class="flex items-center gap-2 rounded-[6px] border border-[#27272A] bg-[#09090B] p-3">
          <code class="flex-1 min-w-0 break-all text-[12px] font-mono text-[#FAFAFA]">
            {{ revealedSecret?.rawKey }}
          </code>
          <button
            type="button"
            class="cs-btn cs-btn-ghost h-8 px-2.5 text-[12px] shrink-0"
            @click="copySecret"
          >
            <Check v-if="copiedSecret" class="h-3.5 w-3.5 text-[#22C55E]" />
            <Copy v-else class="h-3.5 w-3.5" />
            <span>{{ copiedSecret ? "Disalin" : "Salin" }}</span>
          </button>
        </div>
      </div>

      <template #footer>
        <button
          type="button"
          class="cs-btn cs-btn-primary h-9 w-full text-[13px]"
          @click="revealedSecret = null"
        >
          Saya Sudah Menyalin Kunci
        </button>
      </template>
    </AppModal>

    <!-- Delete Confirmation Modal -->
    <AppModal
      :open="confirmDeleteKey !== null"
      title="Hapus API Key?"
      :subtitle="confirmDeleteKey ? confirmDeleteKey.name : ''"
      size="sm"
      tone="danger"
      @close="confirmDeleteKey = null"
    >
      <template #icon>
        <div class="flex h-9 w-9 shrink-0 items-center justify-center rounded-[6px] border border-[#7F1D1D] bg-[#450A0A]/40 text-[#FCA5A5]">
          <AlertTriangle class="h-4 w-4" />
        </div>
      </template>

      <p class="text-[13px] leading-[1.6] text-[#D4D4D8]">
        Kunci <strong>{{ confirmDeleteKey?.name }}</strong> akan dicabut permanen dan semua klien yang memakainya langsung kehilangan akses.
      </p>

      <template #footer>
        <div class="flex items-center justify-end gap-2.5">
          <button type="button" class="cs-btn cs-btn-ghost h-9 px-4 text-[12px]" @click="confirmDeleteKey = null">
            Batal
          </button>
          <button
            type="button"
            class="cs-btn h-9 border border-[#991B1B] bg-[#DC2626] px-4 text-[12px] text-white hover:bg-[#B91C1C]"
            :disabled="deleting"
            @click="confirmDelete"
          >
            {{ deleting ? "Menghapus..." : "Hapus Permanen" }}
          </button>
        </div>
      </template>
    </AppModal>
  </section>
</template>
