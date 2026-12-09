<script setup lang="ts">
import { onMounted, ref } from "vue";
import {
  Activity,
  Database,
  Download,
  Globe,
  History,
  KeyRound,
  Plus,
  RefreshCw,
  RotateCcw,
  Settings,
  Shield,
  Sliders,
  Trash2,
} from "@lucide/vue";
import { apiFetch, type GatewaySettings, type ProxyPoolDTO } from "@/lib/api";
import AppSelect, { type SelectOption } from "@/components/AppSelect.vue";

interface SettingsHistoryEntryDTO {
  id: string;
  createdAt: string;
  summary: string;
  actor: string;
}

interface HealthSummaryDTO {
  version: string;
  uptimeSec: number;
  memoryMb: number;
  port: number;
  providersCount: number;
  activeKeysCount: number;
}

const ACCOUNT_STRATEGY_OPTIONS: SelectOption<string>[] = [
  { value: "fill-first", label: "Fill First (Priority Order)" },
  { value: "round-robin", label: "Round Robin" },
  { value: "sticky-round-robin", label: "Sticky Round Robin" },
];

const COMBO_STRATEGY_OPTIONS: SelectOption<string>[] = [
  { value: "fallback", label: "Fallback Chain" },
  { value: "round-robin", label: "Round Robin" },
  { value: "expiry-first", label: "Expiry First" },
  { value: "fusion", label: "Fusion Parallel" },
];

const loading = ref(true);
const saving = ref(false);
const message = ref<{ type: "ok" | "err"; text: string } | null>(null);

const settings = ref<GatewaySettings>({
  requireLogin: false,
  requireApiKey: false,
  accountStrategy: "fill-first",
  stickyRoundRobinLimit: 3,
  comboStrategy: "fallback",
  comboStickyRoundRobinLimit: 1,
  autoPruneDeadConnections: false,
  autoPruneExpiredKeys: false,
  cacheAffinityEnabled: true,
  toolCallFallback: true,
  enableObservability: true,
  observabilityMaxRecords: 1000,
  outboundProxy: "",
  outboundNoProxy: "",
});

const health = ref<HealthSummaryDTO | null>(null);
const history = ref<SettingsHistoryEntryDTO[]>([]);
const proxyPools = ref<ProxyPoolDTO[]>([]);

// Password change state
const passwordForm = ref({ current: "", next: "", confirm: "" });
const passwordBusy = ref(false);

// Proxy pool add state
const newPool = ref({ name: "", url: "" });
const poolBusy = ref<string | null>(null);

async function loadAll() {
  loading.value = true;
  message.value = null;
  try {
    const [sRes, hRes, histRes, poolRes] = await Promise.all([
      apiFetch<{ settings: GatewaySettings }>("/api/settings"),
      apiFetch<HealthSummaryDTO>("/api/health").catch(() => null),
      apiFetch<{ history?: SettingsHistoryEntryDTO[] }>("/api/settings/history").catch(() => ({ history: [] })),
      apiFetch<{ pools?: ProxyPoolDTO[] }>("/api/proxy-pools").catch(() => ({ pools: [] })),
    ]);
    settings.value = { ...settings.value, ...sRes.settings };
    health.value = hRes;
    history.value = histRes.history ?? [];
    proxyPools.value = poolRes.pools ?? [];
  } catch (err) {
    message.value = {
      type: "err",
      text: err instanceof Error ? err.message : "Gagal memuat pengaturan",
    };
  } finally {
    loading.value = false;
  }
}

async function patchSettings(patch: Partial<GatewaySettings>) {
  settings.value = { ...settings.value, ...patch };
  saving.value = true;
  message.value = null;
  try {
    const res = await apiFetch<{ settings: GatewaySettings }>("/api/settings", {
      method: "PATCH",
      body: JSON.stringify(patch),
    });
    settings.value = { ...settings.value, ...res.settings };
    message.value = { type: "ok", text: "Pengaturan tersimpan." };
    const histRes = await apiFetch<{ history?: SettingsHistoryEntryDTO[] }>("/api/settings/history").catch(() => null);
    if (histRes?.history) history.value = histRes.history;
  } catch (err) {
    message.value = {
      type: "err",
      text: err instanceof Error ? err.message : "Gagal menyimpan pengaturan",
    };
  } finally {
    saving.value = false;
  }
}

async function changePassword() {
  message.value = null;
  if (passwordForm.value.next.length < 6) {
    message.value = { type: "err", text: "Password baru minimal 6 karakter." };
    return;
  }
  if (passwordForm.value.next !== passwordForm.value.confirm) {
    message.value = { type: "err", text: "Konfirmasi password baru tidak cocok." };
    return;
  }
  passwordBusy.value = true;
  try {
    await apiFetch("/api/auth/reset-password", {
      method: "POST",
      body: JSON.stringify({
        currentPassword: passwordForm.value.current,
        newPassword: passwordForm.value.next,
      }),
    });
    passwordForm.value = { current: "", next: "", confirm: "" };
    message.value = { type: "ok", text: "Password admin berhasil diperbarui." };
  } catch (err) {
    message.value = {
      type: "err",
      text: err instanceof Error ? err.message : "Gagal mengganti password admin",
    };
  } finally {
    passwordBusy.value = false;
  }
}

async function addProxyPool() {
  if (!newPool.value.name.trim() || !newPool.value.url.trim()) return;
  poolBusy.value = "add";
  try {
    await apiFetch("/api/proxy-pools", {
      method: "POST",
      body: JSON.stringify({ name: newPool.value.name.trim(), url: newPool.value.url.trim() }),
    });
    newPool.value = { name: "", url: "" };
    const res = await apiFetch<{ pools?: ProxyPoolDTO[] }>("/api/proxy-pools");
    proxyPools.value = res.pools ?? [];
  } catch (err) {
    message.value = { type: "err", text: err instanceof Error ? err.message : "Gagal menambah proxy pool" };
  } finally {
    poolBusy.value = null;
  }
}

async function testProxyPool(id: string) {
  poolBusy.value = id;
  try {
    await apiFetch(`/api/proxy-pools/${encodeURIComponent(id)}/test`, { method: "POST" });
    const res = await apiFetch<{ pools?: ProxyPoolDTO[] }>("/api/proxy-pools");
    proxyPools.value = res.pools ?? [];
  } finally {
    poolBusy.value = null;
  }
}

async function deleteProxyPool(id: string) {
  poolBusy.value = id;
  try {
    await apiFetch(`/api/proxy-pools/${encodeURIComponent(id)}`, { method: "DELETE" });
    proxyPools.value = proxyPools.value.filter((p) => p.id !== id);
  } finally {
    poolBusy.value = null;
  }
}

async function rollbackSnapshot(id: string) {
  saving.value = true;
  message.value = null;
  try {
    const res = await apiFetch<{ settings: GatewaySettings }>("/api/settings/rollback", {
      method: "POST",
      body: JSON.stringify({ id }),
    });
    settings.value = { ...settings.value, ...res.settings };
    message.value = { type: "ok", text: "Konfigurasi berhasil di-rollback ke snapshot pilihan." };
    const histRes = await apiFetch<{ history?: SettingsHistoryEntryDTO[] }>("/api/settings/history").catch(() => null);
    if (histRes?.history) history.value = histRes.history;
  } catch (err) {
    message.value = {
      type: "err",
      text: err instanceof Error ? err.message : "Rollback gagal",
    };
  } finally {
    saving.value = false;
  }
}

function downloadBackup() {
  if (typeof window !== "undefined") {
    window.open("/api/settings/database", "_blank");
  }
}

function formatUptime(sec = 0): string {
  const h = Math.floor(sec / 3600);
  const m = Math.floor((sec % 3600) / 60);
  const s = sec % 60;
  return `${h}h ${m}m ${s}s`;
}

onMounted(() => {
  void loadAll();
});
</script>

<template>
  <div class="mx-auto w-full max-w-6xl space-y-5">
    <!-- Top Banner & Runtime Health -->
    <section class="rounded-[8px] border border-[#27272A] bg-[#111114] p-4 space-y-4">
      <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
        <div class="flex items-center gap-3">
          <div class="flex h-9 w-9 shrink-0 items-center justify-center rounded-[7px] border border-[#27272A] bg-[#0B0B0E] text-[#F97316]">
            <Settings class="h-4 w-4" />
          </div>
          <div>
            <h2 class="font-display text-[17px] font-semibold tracking-tight text-[#FAFAFA]">Settings</h2>
            <p class="text-[12px] text-[#71717A]">
              Konfigurasi strategi routing, keamanan login & password admin, proxy keluar, riwayat rollback, dan backup SQLite.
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

      <div v-if="health" class="grid grid-cols-2 gap-3 sm:grid-cols-5 font-mono">
        <div class="rounded-[6px] border border-[#1E1E22] bg-[#0B0B0E] p-2.5">
          <div class="text-[10px] text-[#71717A]">Versi</div>
          <div class="text-[13px] font-semibold text-[#FAFAFA]">v{{ health.version }}</div>
        </div>
        <div class="rounded-[6px] border border-[#1E1E22] bg-[#0B0B0E] p-2.5">
          <div class="text-[10px] text-[#71717A]">Port</div>
          <div class="text-[13px] font-semibold text-[#FAFAFA]">{{ health.port }}</div>
        </div>
        <div class="rounded-[6px] border border-[#1E1E22] bg-[#0B0B0E] p-2.5">
          <div class="text-[10px] text-[#71717A]">Uptime</div>
          <div class="text-[13px] font-semibold text-[#4ADE80]">{{ formatUptime(health.uptimeSec) }}</div>
        </div>
        <div class="rounded-[6px] border border-[#1E1E22] bg-[#0B0B0E] p-2.5">
          <div class="text-[10px] text-[#71717A]">Memory</div>
          <div class="text-[13px] font-semibold text-[#FAFAFA]">{{ health.memoryMb }} MB</div>
        </div>
        <div class="rounded-[6px] border border-[#1E1E22] bg-[#0B0B0E] p-2.5">
          <div class="text-[10px] text-[#71717A]">Providers / Keys</div>
          <div class="text-[13px] font-semibold text-[#FAFAFA]">{{ health.providersCount }} / {{ health.activeKeysCount }}</div>
        </div>
      </div>
    </section>

    <div
      v-if="message"
      :class="[
        'rounded-[8px] border px-4 py-2.5 text-[12px]',
        message.type === 'ok'
          ? 'border-[#166534] bg-[#052E16]/40 text-[#86EFAC]'
          : 'border-[#7F1D1D] bg-[#450A0A]/40 text-[#FCA5A5]',
      ]"
    >
      {{ message.text }}
    </div>

    <div
      v-if="loading"
      class="rounded-[8px] border border-[#27272A] bg-[#111114] p-6 font-mono text-[12px] text-[#71717A]"
    >
      Memuat pengaturan gateway...
    </div>

    <div v-else class="grid grid-cols-1 gap-4 lg:grid-cols-2">
      <!-- Routing & Observability -->
      <section class="rounded-[8px] border border-[#27272A] bg-[#111114] p-4 space-y-4">
        <div class="flex items-center gap-2">
          <Sliders class="h-4 w-4 text-[#F97316]" />
          <h3 class="text-[14px] font-semibold text-[#FAFAFA]">Routing & Observability</h3>
        </div>

        <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
          <label class="block space-y-1.5">
            <span class="block font-mono text-[11px] text-[#A1A1AA]">Account Selection Strategy</span>
            <AppSelect
              full-width
              :model-value="settings.accountStrategy"
              :options="ACCOUNT_STRATEGY_OPTIONS"
              @update:model-value="(val: string) => patchSettings({ accountStrategy: val })"
            />
          </label>
          <label class="block space-y-1.5">
            <span class="block font-mono text-[11px] text-[#A1A1AA]">Combo Default Strategy</span>
            <AppSelect
              full-width
              :model-value="settings.comboStrategy"
              :options="COMBO_STRATEGY_OPTIONS"
              @update:model-value="(val: string) => patchSettings({ comboStrategy: val })"
            />
          </label>
        </div>

        <div class="space-y-2.5 border-t border-[#1E1E22] pt-3 text-[13px]">
          <div class="flex items-center justify-between gap-3">
            <div>
              <div class="font-medium text-[#FAFAFA]">Cache Affinity Pinning</div>
              <div class="text-[11.5px] text-[#71717A]">Pertahankan koneksi upstream yang sama per session ID untuk prompt cache.</div>
            </div>
            <button
              type="button"
              role="switch"
              :aria-checked="settings.cacheAffinityEnabled"
              :class="['relative inline-flex h-5 w-9 shrink-0 items-center rounded-full ring-1 ring-inset cursor-pointer', settings.cacheAffinityEnabled ? 'ring-[#F97316] bg-[#F97316]' : 'ring-[#3F3F46] bg-[#18181B]']"
              @click="patchSettings({ cacheAffinityEnabled: !settings.cacheAffinityEnabled })"
            >
              <span :class="['inline-block h-3.5 w-3.5 rounded-full transition-transform', settings.cacheAffinityEnabled ? 'translate-x-[18px] bg-[#FAFAFA]' : 'translate-x-[3px] bg-[#71717A]']" />
            </button>
          </div>

          <div class="flex items-center justify-between gap-3">
            <div>
              <div class="font-medium text-[#FAFAFA]">Tool Call Fallback</div>
              <div class="text-[11.5px] text-[#71717A]">Pulihkan payload tool call yang malformed alih-alih melempar error ke client.</div>
            </div>
            <button
              type="button"
              role="switch"
              :aria-checked="Boolean(settings.toolCallFallback)"
              :class="['relative inline-flex h-5 w-9 shrink-0 items-center rounded-full ring-1 ring-inset cursor-pointer', settings.toolCallFallback ? 'ring-[#F97316] bg-[#F97316]' : 'ring-[#3F3F46] bg-[#18181B]']"
              @click="patchSettings({ toolCallFallback: !settings.toolCallFallback })"
            >
              <span :class="['inline-block h-3.5 w-3.5 rounded-full transition-transform', settings.toolCallFallback ? 'translate-x-[18px] bg-[#FAFAFA]' : 'translate-x-[3px] bg-[#71717A]']" />
            </button>
          </div>

          <div class="flex items-center justify-between gap-3">
            <div>
              <div class="font-medium text-[#FAFAFA]">Auto-Prune Dead Connections</div>
              <div class="text-[11.5px] text-[#71717A]">Nonaktifkan otomatis akun yang berulang kali ditolak kredensialnya.</div>
            </div>
            <button
              type="button"
              role="switch"
              :aria-checked="Boolean(settings.autoPruneDeadConnections)"
              :class="['relative inline-flex h-5 w-9 shrink-0 items-center rounded-full ring-1 ring-inset cursor-pointer', settings.autoPruneDeadConnections ? 'ring-[#F97316] bg-[#F97316]' : 'ring-[#3F3F46] bg-[#18181B]']"
              @click="patchSettings({ autoPruneDeadConnections: !settings.autoPruneDeadConnections })"
            >
              <span :class="['inline-block h-3.5 w-3.5 rounded-full transition-transform', settings.autoPruneDeadConnections ? 'translate-x-[18px] bg-[#FAFAFA]' : 'translate-x-[3px] bg-[#71717A]']" />
            </button>
          </div>

          <div class="flex items-center justify-between gap-3">
            <div>
              <div class="font-medium text-[#FAFAFA]">Request Observability</div>
              <div class="text-[11.5px] text-[#71717A]">Simpan riwayat request detail untuk inspeksi di halaman Usage.</div>
            </div>
            <button
              type="button"
              role="switch"
              :aria-checked="Boolean(settings.enableObservability)"
              :class="['relative inline-flex h-5 w-9 shrink-0 items-center rounded-full ring-1 ring-inset cursor-pointer', settings.enableObservability ? 'ring-[#F97316] bg-[#F97316]' : 'ring-[#3F3F46] bg-[#18181B]']"
              @click="patchSettings({ enableObservability: !settings.enableObservability })"
            >
              <span :class="['inline-block h-3.5 w-3.5 rounded-full transition-transform', settings.enableObservability ? 'translate-x-[18px] bg-[#FAFAFA]' : 'translate-x-[3px] bg-[#71717A]']" />
            </button>
          </div>
        </div>
      </section>

      <!-- Security & Admin Password -->
      <section class="rounded-[8px] border border-[#27272A] bg-[#111114] p-4 space-y-4">
        <div class="flex items-center gap-2">
          <Shield class="h-4 w-4 text-[#F97316]" />
          <h3 class="text-[14px] font-semibold text-[#FAFAFA]">Security & Authentication</h3>
        </div>

        <div class="space-y-3 text-[13px]">
          <div class="flex items-center justify-between gap-3">
            <div>
              <div class="font-medium text-[#FAFAFA]">Require Dashboard Login</div>
              <div class="text-[11.5px] text-[#71717A]">Wajibkan autentikasi password/API key untuk mengakses UI & manajemen API.</div>
            </div>
            <button
              type="button"
              role="switch"
              :aria-checked="settings.requireLogin"
              :class="['relative inline-flex h-5 w-9 shrink-0 items-center rounded-full ring-1 ring-inset cursor-pointer', settings.requireLogin ? 'ring-[#F97316] bg-[#F97316]' : 'ring-[#3F3F46] bg-[#18181B]']"
              @click="patchSettings({ requireLogin: !settings.requireLogin })"
            >
              <span :class="['inline-block h-3.5 w-3.5 rounded-full transition-transform', settings.requireLogin ? 'translate-x-[18px] bg-[#FAFAFA]' : 'translate-x-[3px] bg-[#71717A]']" />
            </button>
          </div>

          <div class="flex items-center justify-between gap-3">
            <div>
              <div class="font-medium text-[#FAFAFA]">Require API Key on /v1/*</div>
              <div class="text-[11.5px] text-[#71717A]">Tolak request inference tanpa Bearer API Key yang valid.</div>
            </div>
            <button
              type="button"
              role="switch"
              :aria-checked="settings.requireApiKey"
              :class="['relative inline-flex h-5 w-9 shrink-0 items-center rounded-full ring-1 ring-inset cursor-pointer', settings.requireApiKey ? 'ring-[#F97316] bg-[#F97316]' : 'ring-[#3F3F46] bg-[#18181B]']"
              @click="patchSettings({ requireApiKey: !settings.requireApiKey })"
            >
              <span :class="['inline-block h-3.5 w-3.5 rounded-full transition-transform', settings.requireApiKey ? 'translate-x-[18px] bg-[#FAFAFA]' : 'translate-x-[3px] bg-[#71717A]']" />
            </button>
          </div>
        </div>

        <form class="space-y-2.5 border-t border-[#1E1E22] pt-3" @submit.prevent="changePassword">
          <div class="flex items-center gap-1.5 text-[12px] font-medium text-[#E4E4E7]">
            <KeyRound class="h-3.5 w-3.5 text-[#71717A]" />
            <span>Ubah Password Admin</span>
          </div>
          <div class="grid grid-cols-1 gap-2 sm:grid-cols-3">
            <input
              v-model="passwordForm.current"
              type="password"
              required
              placeholder="Password saat ini"
              class="h-8 rounded-[6px] border border-[#27272A] bg-[#0B0B0E] px-2.5 text-[12px] text-[#FAFAFA] focus:border-[#F97316] focus:outline-none"
            />
            <input
              v-model="passwordForm.next"
              type="password"
              required
              placeholder="Password baru (min 6)"
              class="h-8 rounded-[6px] border border-[#27272A] bg-[#0B0B0E] px-2.5 text-[12px] text-[#FAFAFA] focus:border-[#F97316] focus:outline-none"
            />
            <input
              v-model="passwordForm.confirm"
              type="password"
              required
              placeholder="Konfirmasi baru"
              class="h-8 rounded-[6px] border border-[#27272A] bg-[#0B0B0E] px-2.5 text-[12px] text-[#FAFAFA] focus:border-[#F97316] focus:outline-none"
            />
          </div>
          <div class="flex justify-end">
            <button
              type="submit"
              :disabled="passwordBusy"
              class="inline-flex h-8 items-center rounded-[6px] bg-[#F97316] px-3.5 text-[12px] font-semibold text-[#09090B] hover:bg-[#FB923C] disabled:opacity-50 cursor-pointer"
            >
              {{ passwordBusy ? "Menyimpan..." : "Simpan Password" }}
            </button>
          </div>
        </form>
      </section>

      <!-- Outbound Proxy & Proxy Pools -->
      <section class="rounded-[8px] border border-[#27272A] bg-[#111114] p-4 space-y-4">
        <div class="flex items-center gap-2">
          <Globe class="h-4 w-4 text-[#F97316]" />
          <h3 class="text-[14px] font-semibold text-[#FAFAFA]">Outbound Proxy & Pools</h3>
        </div>

        <div class="grid grid-cols-1 gap-2.5 sm:grid-cols-2">
          <label class="space-y-1">
            <span class="font-mono text-[11px] text-[#A1A1AA]">Global Outbound Proxy</span>
            <input
              v-model="settings.outboundProxy"
              type="text"
              placeholder="http://user:pass@host:port atau socks5://..."
              class="h-8 w-full rounded-[6px] border border-[#27272A] bg-[#0B0B0E] px-2.5 font-mono text-[12px] text-[#FAFAFA] focus:border-[#F97316] focus:outline-none"
              @blur="patchSettings({ outboundProxy: settings.outboundProxy })"
            />
          </label>
          <label class="space-y-1">
            <span class="font-mono text-[11px] text-[#A1A1AA]">No Proxy Hosts</span>
            <input
              v-model="settings.outboundNoProxy"
              type="text"
              placeholder="localhost,127.0.0.1,.internal"
              class="h-8 w-full rounded-[6px] border border-[#27272A] bg-[#0B0B0E] px-2.5 font-mono text-[12px] text-[#FAFAFA] focus:border-[#F97316] focus:outline-none"
              @blur="patchSettings({ outboundNoProxy: settings.outboundNoProxy })"
            />
          </label>
        </div>

        <form class="flex flex-col sm:flex-row gap-2 border-t border-[#1E1E22] pt-3" @submit.prevent="addProxyPool">
          <input
            v-model="newPool.name"
            type="text"
            placeholder="Nama pool..."
            class="h-8 w-full sm:w-36 rounded-[6px] border border-[#27272A] bg-[#0B0B0E] px-2.5 text-[12px] text-[#FAFAFA]"
          />
          <input
            v-model="newPool.url"
            type="text"
            placeholder="http://proxy.example:8080"
            class="h-8 w-full sm:flex-1 rounded-[6px] border border-[#27272A] bg-[#0B0B0E] px-2.5 font-mono text-[12px] text-[#FAFAFA]"
          />
          <button
            type="submit"
            :disabled="poolBusy === 'add' || !newPool.name.trim() || !newPool.url.trim()"
            class="inline-flex h-8 items-center gap-1 rounded-[6px] bg-[#F97316] px-3 text-[12px] font-semibold text-[#09090B] hover:bg-[#FB923C] disabled:opacity-50 cursor-pointer"
          >
            <Plus class="h-3.5 w-3.5" />
            <span>Tambah</span>
          </button>
        </form>

        <div class="max-h-36 space-y-1.5 overflow-y-auto">
          <div
            v-for="p in proxyPools"
            :key="p.id"
            class="flex items-center justify-between gap-2 rounded-[6px] border border-[#1E1E22] bg-[#0B0B0E] px-3 py-2 font-mono text-[11px]"
          >
            <div class="min-w-0">
              <div class="truncate text-[#FAFAFA]">{{ p.name }}</div>
              <div class="truncate text-[#71717A]">{{ p.url }} · {{ p.lastStatus || "untested" }}</div>
            </div>
            <div class="flex items-center gap-1.5 shrink-0">
              <button
                type="button"
                class="cs-btn cs-btn-ghost h-6 px-2 text-[10.5px]"
                :disabled="poolBusy === p.id"
                @click="testProxyPool(p.id)"
              >
                <Activity class="h-3 w-3" />
                <span>Test</span>
              </button>
              <button
                type="button"
                class="text-[#71717A] hover:text-[#FCA5A5] cursor-pointer"
                :disabled="poolBusy === p.id"
                @click="deleteProxyPool(p.id)"
              >
                <Trash2 class="h-3.5 w-3.5" />
              </button>
            </div>
          </div>
          <p v-if="proxyPools.length === 0" class="font-mono text-[11px] text-[#52525B]">
            Belum ada proxy pool tersimpan.
          </p>
        </div>
      </section>

      <!-- Config History & Database Backup -->
      <section class="rounded-[8px] border border-[#27272A] bg-[#111114] p-4 space-y-4">
        <div class="flex items-center justify-between gap-2">
          <div class="flex items-center gap-2">
            <Database class="h-4 w-4 text-[#F97316]" />
            <h3 class="text-[14px] font-semibold text-[#FAFAFA]">Backup Database & Rollback</h3>
          </div>
          <button
            type="button"
            class="inline-flex h-8 items-center gap-1.5 rounded-[6px] border border-[#27272A] bg-[#0B0B0E] px-3 text-[12px] text-[#FAFAFA] hover:border-[#F97316]/60 cursor-pointer"
            @click="downloadBackup"
          >
            <Download class="h-3.5 w-3.5 text-[#F97316]" />
            <span>Download SQLite</span>
          </button>
        </div>

        <div class="space-y-1.5">
          <div class="flex items-center gap-1.5 font-mono text-[11px] text-[#A1A1AA]">
            <History class="h-3.5 w-3.5 text-[#71717A]" />
            <span>Riwayat Snapshot Konfigurasi ({{ history.length }})</span>
          </div>

          <div class="max-h-52 space-y-1.5 overflow-y-auto">
            <div
              v-for="item in history"
              :key="item.id"
              class="flex items-center justify-between gap-2 rounded-[6px] border border-[#1E1E22] bg-[#0B0B0E] px-3 py-2 text-[11.5px]"
            >
              <div class="min-w-0">
                <div class="truncate text-[#E4E4E7]">{{ item.summary }}</div>
                <div class="font-mono text-[10px] text-[#71717A]">
                  {{ item.createdAt.slice(0, 19).replace("T", " ") }} · {{ item.actor || "system" }}
                </div>
              </div>
              <button
                type="button"
                class="cs-btn cs-btn-ghost h-6 shrink-0 px-2 font-mono text-[10.5px]"
                :disabled="saving"
                @click="rollbackSnapshot(item.id)"
              >
                <RotateCcw class="h-3 w-3" />
                <span>Rollback</span>
              </button>
            </div>
            <p v-if="history.length === 0" class="font-mono text-[11px] text-[#52525B]">
              Belum ada riwayat perubahan pengaturan.
            </p>
          </div>
        </div>
      </section>
    </div>
  </div>
</template>
