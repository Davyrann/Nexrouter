<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from "vue";
import {
  ChevronDown,
  FlaskConical,
  Link2,
  Network,
  Pencil,
  Play,
  Plus,
  Radio,
  RefreshCw,
  Rocket,
  ScanLine,
  Search,
  Square,
  Trash2,
  Upload,
} from "@lucide/vue";
import {
  apiFetch,
  type AutoScanStatusDTO,
  type HarvestStatusDTO,
  type ProxyPoolDTO,
} from "@/lib/api";
import AppModal from "@/components/AppModal.vue";
import AppSelect, { type SelectOption } from "@/components/AppSelect.vue";

type SourceTab = "all" | "manual" | "harvested";
type StatusFilter = "all" | "active" | "error";
type RelayProvider = "cloudflare" | "vercel" | "deno" | "netlify";

const HARVEST_LOOP_OPTIONS: SelectOption<string>[] = [
  { value: "0", label: "One-shot" },
  { value: "15", label: "Every 15m" },
  { value: "30", label: "Every 30m" },
  { value: "60", label: "Every 60m" },
];

const SCAN_INTERVAL_OPTIONS: SelectOption<string>[] = [
  { value: "1", label: "Every 1 min" },
  { value: "5", label: "Every 5 min" },
  { value: "15", label: "Every 15 min" },
  { value: "30", label: "Every 30 min" },
];

const pools = ref<ProxyPoolDTO[]>([]);
const loading = ref(true);
const error = ref<string | null>(null);
const banner = ref<{ type: "ok" | "err"; text: string } | null>(null);

// Filters & Selection
const sourceTab = ref<SourceTab>("all");
const statusFilter = ref<StatusFilter>("all");
const searchQuery = ref("");
const selectedIds = ref<Set<string>>(new Set());

// Harvester & Auto-Scan State
const harvestTarget = ref(5);
const harvestLoop = ref("15");
const harvestStatus = ref<HarvestStatusDTO>({
  running: false,
  loopIntervalMinutes: 0,
  targetCount: 5,
  lastAdded: 0,
  lastTested: 0,
  lastMessage: "Idle",
});

const scanInterval = ref("1");
const autoScanStatus = ref<AutoScanStatusDTO>({
  running: false,
  intervalMinutes: 1,
  lastScanned: 0,
  lastPruned: 0,
  lastMessage: "Idle",
});

// Dropdowns & Modals
const relayDropdownOpen = ref(false);
const activeRelayModal = ref<RelayProvider | null>(null);
const deployingRelay = ref(false);

const cfForm = ref({ accountId: "", apiToken: "", projectName: "cloudflare-relay" });
const vercelForm = ref({ vercelToken: "", projectName: "vercel-relay", count: 1 });
const denoForm = ref({ denoToken: "", orgDomain: "", projectName: "deno-relay" });
const netlifyForm = ref({ netlifyToken: "", projectName: "netlify-relay" });

const showFormModal = ref(false);
const editingPool = ref<ProxyPoolDTO | null>(null);
const form = ref({
  name: "",
  url: "",
  protocol: "http",
  noProxy: "",
  strictProxy: false,
  isActive: true,
});
const savingPool = ref(false);

const showBatchModal = ref(false);
const batchText = ref("");
const batchSkipTest = ref(false);
const importingBatch = ref(false);

const showV2RayModal = ref(false);
const v2rayForm = ref({ name: "v2ray-local-bridge", url: "socks5://127.0.0.1:10808", linkNote: "" });

const pendingDelete = ref<ProxyPoolDTO | null>(null);
const testingId = ref<string | null>(null);
const pruningDead = ref(false);
const bulkBusy = ref(false);

let pollTimer: number | null = null;

function isHarvested(p: ProxyPoolDTO): boolean {
  if (p.source === "harvested") return true;
  if (p.source === "manual" || p.source === "relay") return false;
  const low = (p.name || "").toLowerCase();
  return low.startsWith("nexrouter-proxy-") || low.startsWith("xrouter-proxy-");
}

function poolMatchesFilters(p: ProxyPoolDTO): boolean {
  if (statusFilter.value === "active" && p.lastStatus !== "active") return false;
  if (statusFilter.value === "error" && p.lastStatus !== "error" && p.isActive) return false;
  const q = searchQuery.value.trim().toLowerCase();
  if (q) {
    const hay = `${p.name} ${p.url} ${p.protocol} ${p.loc || ""} ${p.egressIp || ""}`.toLowerCase();
    if (!hay.includes(q)) return false;
  }
  return true;
}

const manualAndRelayPools = computed(() =>
  pools.value.filter((p) => !isHarvested(p) && poolMatchesFilters(p)),
);

const harvestedPools = computed(() =>
  pools.value.filter((p) => isHarvested(p) && poolMatchesFilters(p)),
);

const manualTotalCount = computed(() => pools.value.filter((p) => !isHarvested(p)).length);
const harvestedTotalCount = computed(() => pools.value.filter((p) => isHarvested(p)).length);
const activeCount = computed(() => pools.value.filter((p) => p.isActive).length);

const visiblePoolsForSelectAll = computed(() => {
  if (sourceTab.value === "manual") return manualAndRelayPools.value;
  if (sourceTab.value === "harvested") return harvestedPools.value;
  return [...manualAndRelayPools.value, ...harvestedPools.value];
});

const allVisibleSelected = computed(
  () =>
    visiblePoolsForSelectAll.value.length > 0 &&
    visiblePoolsForSelectAll.value.every((p) => selectedIds.value.has(p.id)),
);

async function fetchPools() {
  try {
    const [pRes, hRes, sRes] = await Promise.all([
      apiFetch<{ proxyPools?: ProxyPoolDTO[]; pools?: ProxyPoolDTO[] }>("/api/proxy-pools"),
      apiFetch<HarvestStatusDTO>("/api/proxy-pools/harvest").catch(() => null),
      apiFetch<AutoScanStatusDTO>("/api/proxy-pools/auto-scan").catch(() => null),
    ]);
    pools.value = pRes.proxyPools ?? pRes.pools ?? [];
    if (hRes) harvestStatus.value = hRes;
    if (sRes) autoScanStatus.value = sRes;
    error.value = null;
  } catch (err) {
    error.value = err instanceof Error ? err.message : "Gagal memuat proxy pools";
  } finally {
    loading.value = false;
  }
}

async function pollWorkersIfRunning() {
  if (!harvestStatus.value.running && !autoScanStatus.value.running) return;
  try {
    const [hRes, sRes] = await Promise.all([
      apiFetch<HarvestStatusDTO>("/api/proxy-pools/harvest").catch(() => null),
      apiFetch<AutoScanStatusDTO>("/api/proxy-pools/auto-scan").catch(() => null),
    ]);
    const prevAdded = harvestStatus.value.lastAdded;
    const prevPruned = autoScanStatus.value.lastPruned;
    if (hRes) harvestStatus.value = hRes;
    if (sRes) autoScanStatus.value = sRes;
    if (
      (hRes && (hRes.lastAdded !== prevAdded || !hRes.running)) ||
      (sRes && (sRes.lastPruned !== prevPruned || !sRes.running))
    ) {
      const pRes = await apiFetch<{ proxyPools?: ProxyPoolDTO[]; pools?: ProxyPoolDTO[] }>("/api/proxy-pools");
      pools.value = pRes.proxyPools ?? pRes.pools ?? [];
    }
  } catch {
    // ignore transient poll error
  }
}

async function toggleHarvest() {
  banner.value = null;
  if (harvestStatus.value.running) {
    harvestStatus.value = await apiFetch<HarvestStatusDTO>("/api/proxy-pools/harvest", {
      method: "POST",
      body: JSON.stringify({ action: "stop" }),
    });
    return;
  }
  harvestStatus.value = await apiFetch<HarvestStatusDTO>("/api/proxy-pools/harvest", {
    method: "POST",
    body: JSON.stringify({
      action: "start",
      targetCount: harvestTarget.value || 5,
      loopIntervalMinutes: Number.parseInt(harvestLoop.value, 10) || 0,
    }),
  });
}

async function toggleAutoScan() {
  banner.value = null;
  if (autoScanStatus.value.running) {
    autoScanStatus.value = await apiFetch<AutoScanStatusDTO>("/api/proxy-pools/auto-scan", {
      method: "POST",
      body: JSON.stringify({ action: "stop" }),
    });
    return;
  }
  autoScanStatus.value = await apiFetch<AutoScanStatusDTO>("/api/proxy-pools/auto-scan", {
    method: "POST",
    body: JSON.stringify({
      action: "start",
      interval: Number.parseInt(scanInterval.value, 10) || 1,
    }),
  });
}

async function cleanDeadProxies() {
  pruningDead.value = true;
  banner.value = null;
  try {
    const res = await apiFetch<{ deletedCount: number; message: string }>("/api/proxy-pools/prune-dead", {
      method: "DELETE",
    });
    banner.value = { type: "ok", text: res.message || `Dihapus ${res.deletedCount} proxy mati.` };
    await fetchPools();
  } catch (err) {
    banner.value = { type: "err", text: err instanceof Error ? err.message : "Gagal membersihkan proxy mati" };
  } finally {
    pruningDead.value = false;
  }
}

function openAddModal() {
  editingPool.value = null;
  form.value = { name: "", url: "", protocol: "http", noProxy: "", strictProxy: false, isActive: true };
  showFormModal.value = true;
}

function openEditModal(pool: ProxyPoolDTO) {
  editingPool.value = pool;
  form.value = {
    name: pool.name,
    url: pool.url,
    protocol: pool.protocol || "http",
    noProxy: pool.noProxy || "",
    strictProxy: Boolean(pool.strictProxy),
    isActive: pool.isActive,
  };
  showFormModal.value = true;
}

async function savePool() {
  if (!form.value.name.trim() || !form.value.url.trim() || savingPool.value) return;
  savingPool.value = true;
  banner.value = null;
  try {
    const payload = {
      name: form.value.name.trim(),
      url: form.value.url.trim(),
      protocol: form.value.protocol,
      source: editingPool.value?.source || "manual",
      noProxy: form.value.noProxy.trim(),
      strictProxy: form.value.strictProxy,
      isActive: form.value.isActive,
    };
    if (editingPool.value) {
      await apiFetch(`/api/proxy-pools/${encodeURIComponent(editingPool.value.id)}`, {
        method: "PUT",
        body: JSON.stringify(payload),
      });
    } else {
      await apiFetch("/api/proxy-pools", {
        method: "POST",
        body: JSON.stringify(payload),
      });
    }
    showFormModal.value = false;
    await fetchPools();
  } catch (err) {
    banner.value = { type: "err", text: err instanceof Error ? err.message : "Gagal menyimpan proxy pool" };
  } finally {
    savingPool.value = false;
  }
}

async function togglePoolActive(pool: ProxyPoolDTO) {
  const next = !pool.isActive;
  pools.value = pools.value.map((p) => (p.id === pool.id ? { ...p, isActive: next } : p));
  try {
    await apiFetch(`/api/proxy-pools/${encodeURIComponent(pool.id)}`, {
      method: "PUT",
      body: JSON.stringify({ isActive: next }),
    });
  } catch {
    pools.value = pools.value.map((p) => (p.id === pool.id ? { ...p, isActive: !next } : p));
  }
}

async function testSinglePool(pool: ProxyPoolDTO) {
  testingId.value = pool.id;
  try {
    await apiFetch(`/api/proxy-pools/${encodeURIComponent(pool.id)}/test`, {
      method: "POST",
      body: JSON.stringify({}),
    });
    await fetchPools();
  } finally {
    testingId.value = null;
  }
}

async function confirmDeletePool() {
  const target = pendingDelete.value;
  if (!target) return;
  try {
    await apiFetch(`/api/proxy-pools/${encodeURIComponent(target.id)}`, { method: "DELETE" });
    pools.value = pools.value.filter((p) => p.id !== target.id);
    selectedIds.value.delete(target.id);
    pendingDelete.value = null;
  } catch (err) {
    banner.value = { type: "err", text: err instanceof Error ? err.message : "Gagal menghapus proxy pool" };
  }
}

function toggleSelectAll() {
  if (allVisibleSelected.value) {
    selectedIds.value = new Set();
  } else {
    selectedIds.value = new Set(visiblePoolsForSelectAll.value.map((p) => p.id));
  }
}

function toggleSelectOne(id: string) {
  const next = new Set(selectedIds.value);
  if (next.has(id)) next.delete(id);
  else next.add(id);
  selectedIds.value = next;
}

async function runBulkAction(action: "enable" | "disable" | "delete") {
  const ids = Array.from(selectedIds.value);
  if (ids.length === 0 || bulkBusy.value) return;
  bulkBusy.value = true;
  banner.value = null;
  try {
    if (action === "delete") {
      await apiFetch("/api/proxy-pools/bulk", {
        method: "DELETE",
        body: JSON.stringify({ ids }),
      });
      selectedIds.value = new Set();
    } else {
      await apiFetch("/api/proxy-pools/bulk", {
        method: "PATCH",
        body: JSON.stringify({ ids, isActive: action === "enable" }),
      });
    }
    await fetchPools();
  } catch (err) {
    banner.value = { type: "err", text: err instanceof Error ? err.message : "Aksi massal gagal" };
  } finally {
    bulkBusy.value = false;
  }
}

async function runBatchImport() {
  if (!batchText.value.trim() || importingBatch.value) return;
  importingBatch.value = true;
  banner.value = null;
  try {
    const res = await apiFetch<{ added: number; skipped: number }>("/api/proxy-pools/batch-import", {
      method: "POST",
      body: JSON.stringify({ text: batchText.value, skipTest: batchSkipTest.value }),
    });
    banner.value = {
      type: "ok",
      text: `Batch import selesai: ${res.added} ditambahkan ke Manual Proxies, ${res.skipped} dilewati.`,
    };
    showBatchModal.value = false;
    batchText.value = "";
    await fetchPools();
  } catch (err) {
    banner.value = { type: "err", text: err instanceof Error ? err.message : "Batch import gagal" };
  } finally {
    importingBatch.value = false;
  }
}

async function saveV2RayBridge() {
  if (!v2rayForm.value.name.trim() || !v2rayForm.value.url.trim()) return;
  savingPool.value = true;
  try {
    await apiFetch("/api/proxy-pools", {
      method: "POST",
      body: JSON.stringify({
        name: v2rayForm.value.name.trim(),
        url: v2rayForm.value.url.trim(),
        protocol: v2rayForm.value.url.startsWith("socks") ? "socks5" : "http",
        source: "manual",
        isActive: true,
      }),
    });
    showV2RayModal.value = false;
    banner.value = { type: "ok", text: "Bridge proxy V2Ray / VLESS lokal ditambahkan ke Manual Proxies." };
    await fetchPools();
  } catch (err) {
    banner.value = { type: "err", text: err instanceof Error ? err.message : "Gagal menambah V2Ray bridge" };
  } finally {
    savingPool.value = false;
  }
}

async function submitRelayDeploy() {
  const target = activeRelayModal.value;
  if (!target || deployingRelay.value) return;
  deployingRelay.value = true;
  banner.value = null;
  try {
    if (target === "cloudflare") {
      const res = await apiFetch<{ deployUrl: string }>("/api/proxy-pools/cloudflare-deploy", {
        method: "POST",
        body: JSON.stringify(cfForm.value),
      });
      banner.value = { type: "ok", text: `Cloudflare Relay aktif: ${res.deployUrl}` };
    } else if (target === "vercel") {
      const res = await apiFetch<{ count: number }>("/api/proxy-pools/vercel-deploy", {
        method: "POST",
        body: JSON.stringify(vercelForm.value),
      });
      banner.value = { type: "ok", text: `${res.count} Vercel Edge Relay berhasil di-deploy.` };
    } else if (target === "deno") {
      const res = await apiFetch<{ deployUrl: string }>("/api/proxy-pools/deno-deploy", {
        method: "POST",
        body: JSON.stringify(denoForm.value),
      });
      banner.value = { type: "ok", text: `Deno Relay aktif: ${res.deployUrl}` };
    } else if (target === "netlify") {
      const res = await apiFetch<{ deployUrl: string }>("/api/proxy-pools/netlify-deploy", {
        method: "POST",
        body: JSON.stringify(netlifyForm.value),
      });
      banner.value = { type: "ok", text: `Netlify Relay aktif: ${res.deployUrl}` };
    }
    activeRelayModal.value = null;
    await fetchPools();
  } catch (err) {
    banner.value = { type: "err", text: err instanceof Error ? err.message : "Deploy relay gagal" };
  } finally {
    deployingRelay.value = false;
  }
}

function formatTestedAt(iso?: string): string {
  if (!iso) return "Never";
  const d = new Date(iso);
  return Number.isNaN(d.getTime()) ? "Never" : d.toLocaleString();
}

function badgeLabel(pool: ProxyPoolDTO): string {
  if (["cloudflare", "vercel", "deno", "netlify"].includes((pool.protocol || "").toLowerCase())) {
    return `${pool.protocol} relay`;
  }
  return pool.protocol || "http";
}

onMounted(() => {
  void fetchPools();
  pollTimer = window.setInterval(() => {
    void pollWorkersIfRunning();
  }, 2500);
});

onBeforeUnmount(() => {
  if (pollTimer !== null) {
    window.clearInterval(pollTimer);
    pollTimer = null;
  }
});
</script>

<template>
  <div class="mx-auto w-full max-w-6xl space-y-4">
    <!-- Top Header + Toolbar (Mobile-Friendly Wrapping) -->
    <section class="rounded-[8px] border border-[#27272A] bg-[#111114] p-4 space-y-4">
      <div class="flex flex-col gap-3 lg:flex-row lg:items-center lg:justify-between">
        <div class="flex items-center gap-3 min-w-0">
          <div class="flex h-9 w-9 shrink-0 items-center justify-center rounded-[7px] border border-[#27272A] bg-[#0B0B0E] text-[#F97316]">
            <Network class="h-4 w-4" />
          </div>
          <div class="min-w-0">
            <h2 class="font-display text-[17px] font-semibold tracking-tight text-[#FAFAFA]">
              Proxy Pools
            </h2>
            <p class="text-[12px] text-[#71717A]">
              Kelola proxy manual, deploy serverless relay, auto-harvester, dan dead pruner secara terpisah.
            </p>
          </div>
        </div>

        <div class="flex flex-wrap items-center gap-2">
          <!-- Deploy Relay Dropdown -->
          <div class="relative">
            <button
              type="button"
              class="inline-flex h-8 items-center gap-1.5 rounded-[6px] border border-[#27272A] bg-[#0B0B0E] px-2.5 text-[12px] text-[#E4E4E7] hover:border-[#3F3F46] cursor-pointer"
              @click="relayDropdownOpen = !relayDropdownOpen"
            >
              <Rocket class="h-3.5 w-3.5 text-[#F97316]" />
              <span>Deploy Relay</span>
              <ChevronDown class="h-3.5 w-3.5 text-[#71717A]" />
            </button>

            <div
              v-if="relayDropdownOpen"
              class="fixed inset-0 z-20"
              @click="relayDropdownOpen = false"
            />
            <div
              v-if="relayDropdownOpen"
              class="absolute left-0 sm:left-auto sm:right-0 z-30 mt-1.5 w-48 rounded-[7px] border border-[#27272A] bg-[#141418] p-1 shadow-xl"
            >
              <button
                v-for="opt in [
                  { id: 'cloudflare', label: 'Cloudflare Workers' },
                  { id: 'vercel', label: 'Vercel Edge' },
                  { id: 'deno', label: 'Deno Deploy' },
                  { id: 'netlify', label: 'Netlify Functions' },
                ]"
                :key="opt.id"
                type="button"
                class="flex w-full items-center rounded-[5px] px-2.5 py-1.5 text-left text-[12px] text-[#D4D4D8] hover:bg-[#1E1E24] hover:text-[#FAFAFA] cursor-pointer"
                @click="activeRelayModal = opt.id as RelayProvider; relayDropdownOpen = false"
              >
                {{ opt.label }}
              </button>
            </div>
          </div>

          <button
            type="button"
            class="cs-btn cs-btn-ghost h-8 px-2.5 text-[12px]"
            :disabled="pruningDead"
            @click="cleanDeadProxies"
          >
            <Trash2 class="h-3.5 w-3.5" />
            <span>Clean Dead</span>
          </button>

          <button
            type="button"
            class="cs-btn cs-btn-ghost h-8 px-2.5 text-[12px]"
            @click="showV2RayModal = true"
          >
            <Link2 class="h-3.5 w-3.5" />
            <span>V2Ray / VLESS</span>
          </button>

          <button
            type="button"
            class="cs-btn cs-btn-ghost h-8 px-2.5 text-[12px]"
            @click="showBatchModal = true"
          >
            <Upload class="h-3.5 w-3.5" />
            <span>Batch Import</span>
          </button>

          <button
            type="button"
            class="inline-flex h-8 items-center gap-1.5 rounded-[6px] bg-[#F97316] px-3 text-[12px] font-semibold text-[#09090B] hover:bg-[#FB923C] cursor-pointer"
            @click="openAddModal"
          >
            <Plus class="h-3.5 w-3.5" />
            <span>Add Proxy Pool</span>
          </button>
        </div>
      </div>

      <!-- Auto-Harvester Engine Row -->
      <div class="flex flex-col gap-3 rounded-[7px] border border-[#27272A] bg-[#0B0B0E] p-3.5 lg:flex-row lg:items-center lg:justify-between">
        <div class="flex items-start gap-3 min-w-0">
          <div class="flex h-8 w-8 shrink-0 items-center justify-center rounded-[6px] border border-[#F97316]/30 bg-[#F97316]/10 text-[#F97316]">
            <Radio :class="['h-4 w-4', harvestStatus.running ? 'animate-pulse' : '']" />
          </div>
          <div class="min-w-0">
            <div class="flex flex-wrap items-center gap-2">
              <span class="text-[13px] font-semibold text-[#FAFAFA]">Auto-Harvester Engine</span>
              <span
                :class="[
                  'rounded-[4px] border px-1.5 py-0.5 font-mono text-[10px] uppercase',
                  harvestStatus.running
                    ? 'border-[#F97316]/40 bg-[#F97316]/15 text-[#FDBA74]'
                    : 'border-[#27272A] bg-[#111114] text-[#71717A]',
                ]"
              >
                {{ harvestStatus.running ? "RUNNING" : "IDLE" }}
              </span>
            </div>
            <p class="mt-0.5 truncate font-mono text-[11px] text-[#71717A]">
              {{ harvestStatus.lastMessage }}
            </p>
          </div>
        </div>

        <div class="flex flex-wrap items-center gap-2 shrink-0">
          <label class="inline-flex items-center gap-1.5 rounded-[6px] border border-[#27272A] bg-[#111114] px-2.5 h-8 font-mono text-[11px] text-[#A1A1AA]">
            <span>Target:</span>
            <input
              v-model.number="harvestTarget"
              type="number"
              min="1"
              max="50"
              class="w-10 bg-transparent text-center text-[#FAFAFA] focus:outline-none"
            />
          </label>

          <div class="inline-flex items-center gap-1.5">
            <span class="font-mono text-[11px] text-[#71717A] hidden sm:inline">Loop:</span>
            <AppSelect v-model="harvestLoop" :options="HARVEST_LOOP_OPTIONS" aria-label="Loop harvester" />
          </div>

          <button
            type="button"
            :class="[
              'inline-flex h-8 items-center gap-1.5 rounded-[6px] px-3.5 text-[12px] font-semibold cursor-pointer transition-colors',
              harvestStatus.running
                ? 'border border-[#7F1D1D] bg-[#EF4444]/20 text-[#FCA5A5] hover:bg-[#EF4444]/30'
                : 'bg-[#F97316] text-[#09090B] hover:bg-[#FB923C]',
            ]"
            @click="toggleHarvest"
          >
            <Square v-if="harvestStatus.running" class="h-3 w-3 fill-current" />
            <Play v-else class="h-3 w-3 fill-current" />
            <span>{{ harvestStatus.running ? "Stop" : "Harvest" }}</span>
          </button>
        </div>
      </div>

      <!-- Auto Scan Dead Pruner Row -->
      <div class="flex flex-col gap-3 rounded-[7px] border border-[#27272A] bg-[#0B0B0E] p-3.5 lg:flex-row lg:items-center lg:justify-between">
        <div class="flex items-start gap-3 min-w-0">
          <div class="flex h-8 w-8 shrink-0 items-center justify-center rounded-[6px] border border-[#FBBF24]/30 bg-[#FBBF24]/10 text-[#FBBF24]">
            <ScanLine class="h-4 w-4" />
          </div>
          <div class="min-w-0">
            <div class="flex flex-wrap items-center gap-2">
              <span class="text-[13px] font-semibold text-[#FAFAFA]">Auto Scan Dead Pruner</span>
              <span
                :class="[
                  'rounded-[4px] border px-1.5 py-0.5 font-mono text-[10px] uppercase',
                  autoScanStatus.running
                    ? 'border-[#22C55E]/40 bg-[#22C55E]/15 text-[#4ADE80]'
                    : 'border-[#27272A] bg-[#111114] text-[#71717A]',
                ]"
              >
                {{ autoScanStatus.running ? "SCANNING" : "IDLE" }}
              </span>
            </div>
            <p class="mt-0.5 truncate font-mono text-[11px] text-[#71717A]">
              {{ autoScanStatus.lastMessage }}
            </p>
          </div>
        </div>

        <div class="flex flex-wrap items-center gap-2 shrink-0">
          <div class="inline-flex items-center gap-1.5">
            <span class="font-mono text-[11px] text-[#71717A] hidden sm:inline">Interval:</span>
            <AppSelect v-model="scanInterval" :options="SCAN_INTERVAL_OPTIONS" aria-label="Interval auto-scan" />
          </div>

          <button
            type="button"
            :class="[
              'inline-flex h-8 items-center gap-1.5 rounded-[6px] border px-3 text-[12px] font-medium cursor-pointer transition-colors',
              autoScanStatus.running
                ? 'border-[#7F1D1D] bg-[#EF4444]/20 text-[#FCA5A5]'
                : 'border-[#27272A] bg-[#111114] text-[#FAFAFA] hover:border-[#3F3F46]',
            ]"
            @click="toggleAutoScan"
          >
            <RefreshCw :class="['h-3.5 w-3.5', autoScanStatus.running ? 'animate-spin' : '']" />
            <span>{{ autoScanStatus.running ? "Stop Auto-Scan" : "Start Auto-Scan" }}</span>
          </button>
        </div>
      </div>
    </section>

    <div
      v-if="banner"
      :class="[
        'rounded-[8px] border px-4 py-2.5 text-[12px]',
        banner.type === 'ok'
          ? 'border-[#166534] bg-[#052E16]/40 text-[#86EFAC]'
          : 'border-[#7F1D1D] bg-[#450A0A]/40 text-[#FCA5A5]',
      ]"
    >
      {{ banner.text }}
    </div>

    <div
      v-if="error"
      class="rounded-[8px] border border-[#7F1D1D] bg-[#450A0A]/40 px-4 py-2.5 text-[12px] text-[#FCA5A5]"
    >
      {{ error }}
    </div>

    <!-- Separation Tabs, Search & Bulk Toolbar -->
    <section class="rounded-[8px] border border-[#27272A] bg-[#111114] p-3.5 space-y-3">
      <div class="flex flex-col gap-2.5 lg:flex-row lg:items-center lg:justify-between">
        <div class="flex flex-wrap items-center gap-2">
          <label class="inline-flex items-center gap-2 font-mono text-[11.5px] text-[#A1A1AA] cursor-pointer">
            <input
              type="checkbox"
              :checked="allVisibleSelected"
              class="accent-[#F97316]"
              @change="toggleSelectAll"
            />
            <span>Select all</span>
          </label>
          <span class="rounded-[4px] border border-[#27272A] bg-[#09090B] px-2 py-0.5 font-mono text-[10.5px] text-[#A1A1AA]">
            Total: {{ pools.length }}
          </span>
          <span class="rounded-[4px] border border-[#22C55E]/30 bg-[#22C55E]/10 px-2 py-0.5 font-mono text-[10.5px] text-[#4ADE80]">
            Active: {{ activeCount }}
          </span>
        </div>

        <div class="flex flex-wrap items-center gap-2">
          <!-- Separated View Selector -->
          <div class="flex flex-wrap items-center max-w-full rounded-[6px] border border-[#27272A] bg-[#0B0B0E] p-0.5 font-mono text-[11px]">
            <button
              type="button"
              :class="[
                'rounded-[4px] px-2.5 py-1 cursor-pointer',
                sourceTab === 'all' ? 'bg-[#18181B] text-[#FAFAFA] font-semibold' : 'text-[#71717A] hover:text-[#E4E4E7]',
              ]"
              @click="sourceTab = 'all'"
            >
              Terpisah
            </button>
            <button
              type="button"
              :class="[
                'rounded-[4px] px-2.5 py-1 cursor-pointer',
                sourceTab === 'manual' ? 'bg-[#18181B] text-[#FAFAFA] font-semibold' : 'text-[#71717A] hover:text-[#E4E4E7]',
              ]"
              @click="sourceTab = 'manual'"
            >
              Manual & Relay ({{ manualTotalCount }})
            </button>
            <button
              type="button"
              :class="[
                'rounded-[4px] px-2.5 py-1 cursor-pointer',
                sourceTab === 'harvested' ? 'bg-[#18181B] text-[#FAFAFA] font-semibold' : 'text-[#71717A] hover:text-[#E4E4E7]',
              ]"
              @click="sourceTab = 'harvested'"
            >
              Harvest ({{ harvestedTotalCount }})
            </button>
          </div>

          <div class="relative w-full sm:w-48">
            <Search class="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-[#71717A]" />
            <input
              v-model="searchQuery"
              type="text"
              placeholder="Cari proxy..."
              class="h-8 w-full rounded-[6px] border border-[#27272A] bg-[#0B0B0E] pl-8 pr-2.5 text-[12px] text-[#FAFAFA] focus:border-[#F97316] focus:outline-none"
            />
          </div>
        </div>
      </div>

      <!-- Bulk Actions when selected -->
      <div v-if="selectedIds.size > 0" class="flex flex-wrap items-center gap-2 border-t border-[#1E1E22] pt-2.5 font-mono text-[11px]">
        <span class="text-[#FDBA74]">{{ selectedIds.size }} dipilih:</span>
        <button type="button" class="cs-btn cs-btn-ghost h-7 px-2.5 text-[11px]" :disabled="bulkBusy" @click="runBulkAction('enable')">
          Aktifkan
        </button>
        <button type="button" class="cs-btn cs-btn-ghost h-7 px-2.5 text-[11px]" :disabled="bulkBusy" @click="runBulkAction('disable')">
          Nonaktifkan
        </button>
        <button
          type="button"
          class="cs-btn h-7 border border-[#7F1D1D] bg-[#EF4444]/15 px-2.5 text-[11px] text-[#FCA5A5] hover:bg-[#EF4444]/25"
          :disabled="bulkBusy"
          @click="runBulkAction('delete')"
        >
          Hapus Terpilih
        </button>
      </div>
    </section>

    <div
      v-if="loading"
      class="rounded-[8px] border border-[#27272A] bg-[#111114] p-6 font-mono text-[12px] text-[#71717A]"
    >
      Memuat daftar proxy pools...
    </div>

    <template v-else>
      <!-- SECTION 1: MANUAL / USER & RELAY PROXIES -->
      <section v-if="sourceTab !== 'harvested'" class="space-y-2.5">
        <div class="flex items-center justify-between px-1">
          <h3 class="font-mono text-[11.5px] font-semibold uppercase tracking-wider text-[#A1A1AA]">
            Manual / User & Relays ({{ manualAndRelayPools.length }})
          </h3>
        </div>

        <div
          v-if="manualAndRelayPools.length === 0"
          class="rounded-[8px] border border-dashed border-[#27272A] bg-[#111114] p-6 text-center font-mono text-[12px] text-[#71717A]"
        >
          Belum ada proxy manual atau relay yang ditambahkan user.
        </div>

        <div v-else class="space-y-2">
          <article
            v-for="pool in manualAndRelayPools"
            :key="pool.id"
            class="flex flex-col gap-3 rounded-[8px] border border-[#27272A] bg-[#111114] p-3.5 sm:flex-row sm:items-center sm:justify-between"
          >
            <div class="flex items-start gap-3 min-w-0">
              <input
                type="checkbox"
                :checked="selectedIds.has(pool.id)"
                class="mt-1 accent-[#F97316] shrink-0"
                @change="toggleSelectOne(pool.id)"
              />
              <div class="min-w-0 space-y-1">
                <div class="flex flex-wrap items-center gap-1.5">
                  <span class="text-[13.5px] font-semibold text-[#FAFAFA]">{{ pool.name }}</span>
                  <span
                    :class="[
                      'rounded-[4px] border px-1.5 py-0.5 font-mono text-[10px]',
                      pool.lastStatus === 'active'
                        ? 'border-[#22C55E]/30 bg-[#22C55E]/10 text-[#4ADE80]'
                        : pool.lastStatus === 'error'
                          ? 'border-[#7F1D1D] bg-[#EF4444]/15 text-[#FCA5A5]'
                          : 'border-[#27272A] bg-[#0B0B0E] text-[#71717A]',
                    ]"
                  >
                    {{ pool.lastStatus || "unknown" }}
                  </span>
                  <span class="rounded-[4px] border border-[#27272A] bg-[#09090B] px-1.5 py-0.5 font-mono text-[10px] text-[#A1A1AA]">
                    {{ badgeLabel(pool) }}
                  </span>
                  <span
                    v-if="(pool.boundCount ?? 0) > 0"
                    class="rounded-[4px] border border-[#F97316]/30 bg-[#F97316]/10 px-1.5 py-0.5 font-mono text-[10px] text-[#FDBA74]"
                  >
                    {{ pool.boundCount }} bound
                  </span>
                  <span v-if="pool.lastLatencyMs > 0" class="font-mono text-[10px] text-[#71717A]">
                    {{ pool.lastLatencyMs }}ms
                  </span>
                </div>
                <div class="break-all font-mono text-[11.5px] text-[#71717A]">{{ pool.url }}</div>
                <div class="font-mono text-[10.5px] text-[#52525B]">
                  Last tested: {{ formatTestedAt(pool.lastTestedAt) }}
                  <span v-if="pool.lastError" class="text-[#FCA5A5]"> · {{ pool.lastError }}</span>
                </div>
              </div>
            </div>

            <div class="flex items-center justify-end gap-1.5 shrink-0">
              <button
                type="button"
                role="switch"
                :aria-checked="pool.isActive"
                :class="[
                  'mr-1 relative inline-flex h-5 w-9 shrink-0 items-center rounded-full ring-1 ring-inset cursor-pointer transition-colors',
                  pool.isActive ? 'ring-[#F97316] bg-[#F97316]' : 'ring-[#3F3F46] bg-[#18181B]',
                ]"
                @click="togglePoolActive(pool)"
              >
                <span
                  :class="[
                    'inline-block h-3.5 w-3.5 rounded-full transition-transform',
                    pool.isActive ? 'translate-x-[18px] bg-[#FAFAFA]' : 'translate-x-[3px] bg-[#71717A]',
                  ]"
                />
              </button>
              <button
                type="button"
                class="inline-flex h-8 w-8 items-center justify-center rounded-[5px] border border-[#27272A] bg-[#0B0B0E] text-[#A1A1AA] hover:text-[#FAFAFA] cursor-pointer"
                title="Test koneksi proxy"
                :disabled="testingId === pool.id"
                @click="testSinglePool(pool)"
              >
                <FlaskConical :class="['h-3.5 w-3.5', testingId === pool.id ? 'animate-pulse text-[#F97316]' : '']" />
              </button>
              <button
                type="button"
                class="inline-flex h-8 w-8 items-center justify-center rounded-[5px] border border-[#27272A] bg-[#0B0B0E] text-[#A1A1AA] hover:text-[#FAFAFA] cursor-pointer"
                title="Edit proxy"
                @click="openEditModal(pool)"
              >
                <Pencil class="h-3.5 w-3.5" />
              </button>
              <button
                type="button"
                class="inline-flex h-8 w-8 items-center justify-center rounded-[5px] border border-[#27272A] bg-[#0B0B0E] text-[#A1A1AA] hover:border-[#7F1D1D] hover:text-[#FCA5A5] cursor-pointer"
                title="Hapus proxy"
                @click="pendingDelete = pool"
              >
                <Trash2 class="h-3.5 w-3.5" />
              </button>
            </div>
          </article>
        </div>
      </section>

      <!-- SECTION 2: HARVESTED PROXIES -->
      <section v-if="sourceTab !== 'manual'" class="space-y-2.5 pt-2">
        <div class="flex items-center justify-between px-1">
          <h3 class="font-mono text-[11.5px] font-semibold uppercase tracking-wider text-[#FDBA74]">
            Hasil Auto-Harvester ({{ harvestedPools.length }})
          </h3>
        </div>

        <div
          v-if="harvestedPools.length === 0"
          class="rounded-[8px] border border-dashed border-[#27272A] bg-[#111114] p-6 text-center font-mono text-[12px] text-[#71717A]"
        >
          Belum ada proxy hasil harvest. Klik tombol Harvest di atas untuk mengumpulkan proxy publik yang aktif.
        </div>

        <div v-else class="space-y-2">
          <article
            v-for="pool in harvestedPools"
            :key="pool.id"
            class="flex flex-col gap-3 rounded-[8px] border border-[#27272A] bg-[#111114] p-3.5 sm:flex-row sm:items-center sm:justify-between"
          >
            <div class="flex items-start gap-3 min-w-0">
              <input
                type="checkbox"
                :checked="selectedIds.has(pool.id)"
                class="mt-1 accent-[#F97316] shrink-0"
                @change="toggleSelectOne(pool.id)"
              />
              <div class="min-w-0 space-y-1">
                <div class="flex flex-wrap items-center gap-1.5">
                  <span class="text-[13.5px] font-semibold text-[#FAFAFA]">{{ pool.name }}</span>
                  <span
                    :class="[
                      'rounded-[4px] border px-1.5 py-0.5 font-mono text-[10px]',
                      pool.lastStatus === 'active'
                        ? 'border-[#22C55E]/30 bg-[#22C55E]/10 text-[#4ADE80]'
                        : pool.lastStatus === 'error'
                          ? 'border-[#7F1D1D] bg-[#EF4444]/15 text-[#FCA5A5]'
                          : 'border-[#27272A] bg-[#0B0B0E] text-[#71717A]',
                    ]"
                  >
                    {{ pool.lastStatus || "unknown" }}
                  </span>
                  <span class="rounded-[4px] border border-[#F97316]/30 bg-[#F97316]/10 px-1.5 py-0.5 font-mono text-[10px] text-[#FDBA74]">
                    harvested
                  </span>
                  <span v-if="pool.loc" class="rounded-[4px] border border-[#27272A] bg-[#09090B] px-1.5 py-0.5 font-mono text-[10px] text-[#A1A1AA]">
                    {{ pool.loc }}
                  </span>
                  <span v-if="pool.lastLatencyMs > 0" class="font-mono text-[10px] text-[#71717A]">
                    {{ pool.lastLatencyMs }}ms
                  </span>
                </div>
                <div class="break-all font-mono text-[11.5px] text-[#71717A]">
                  {{ pool.url }} <span v-if="pool.egressIp" class="text-[#52525B]">· egress {{ pool.egressIp }}</span>
                </div>
              </div>
            </div>

            <div class="flex items-center justify-end gap-1.5 shrink-0">
              <button
                type="button"
                role="switch"
                :aria-checked="pool.isActive"
                :class="[
                  'mr-1 relative inline-flex h-5 w-9 shrink-0 items-center rounded-full ring-1 ring-inset cursor-pointer transition-colors',
                  pool.isActive ? 'ring-[#F97316] bg-[#F97316]' : 'ring-[#3F3F46] bg-[#18181B]',
                ]"
                @click="togglePoolActive(pool)"
              >
                <span
                  :class="[
                    'inline-block h-3.5 w-3.5 rounded-full transition-transform',
                    pool.isActive ? 'translate-x-[18px] bg-[#FAFAFA]' : 'translate-x-[3px] bg-[#71717A]',
                  ]"
                />
              </button>
              <button
                type="button"
                class="inline-flex h-8 w-8 items-center justify-center rounded-[5px] border border-[#27272A] bg-[#0B0B0E] text-[#A1A1AA] hover:text-[#FAFAFA] cursor-pointer"
                title="Test koneksi"
                :disabled="testingId === pool.id"
                @click="testSinglePool(pool)"
              >
                <FlaskConical :class="['h-3.5 w-3.5', testingId === pool.id ? 'animate-pulse text-[#F97316]' : '']" />
              </button>
              <button
                type="button"
                class="inline-flex h-8 w-8 items-center justify-center rounded-[5px] border border-[#27272A] bg-[#0B0B0E] text-[#A1A1AA] hover:border-[#7F1D1D] hover:text-[#FCA5A5] cursor-pointer"
                title="Hapus proxy"
                @click="pendingDelete = pool"
              >
                <Trash2 class="h-3.5 w-3.5" />
              </button>
            </div>
          </article>
        </div>
      </section>
    </template>

    <!-- Add/Edit Proxy Pool Modal -->
    <AppModal
      :open="showFormModal"
      :title="editingPool ? 'Edit Proxy Pool' : 'Add Proxy Pool'"
      subtitle="Tambahkan proxy HTTP/HTTPS/SOCKS5 manual atau URL relay."
      max-width-class="max-w-lg"
      @update:open="(v: boolean) => { showFormModal = v; }"
    >
      <form class="space-y-3" @submit.prevent="savePool">
        <label class="block space-y-1">
          <span class="text-[12px] font-medium text-[#E4E4E7]">Nama Proxy *</span>
          <input
            v-model="form.name"
            type="text"
            required
            placeholder="e.g. residential-sg"
            class="w-full rounded-[6px] border border-[#27272A] bg-[#0B0B0E] px-3 py-2 text-[13px] text-[#FAFAFA]"
          />
        </label>
        <label class="block space-y-1">
          <span class="text-[12px] font-medium text-[#E4E4E7]">Proxy / Relay URL *</span>
          <input
            v-model="form.url"
            type="text"
            required
            placeholder="http://user:pass@ip:port atau socks5://127.0.0.1:10808"
            class="w-full rounded-[6px] border border-[#27272A] bg-[#0B0B0E] px-3 py-2 font-mono text-[12px] text-[#FAFAFA]"
          />
        </label>
        <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
          <label class="block space-y-1">
            <span class="text-[12px] font-medium text-[#E4E4E7]">Tipe / Protokol</span>
            <select
              v-model="form.protocol"
              class="h-9 w-full rounded-[6px] border border-[#27272A] bg-[#0B0B0E] px-2.5 font-mono text-[12px] text-[#FAFAFA]"
            >
              <option value="http">http</option>
              <option value="https">https</option>
              <option value="socks5">socks5</option>
              <option value="cloudflare">cloudflare</option>
              <option value="vercel">vercel</option>
              <option value="deno">deno</option>
              <option value="netlify">netlify</option>
            </select>
          </label>
          <label class="block space-y-1">
            <span class="text-[12px] font-medium text-[#E4E4E7]">No Proxy</span>
            <input
              v-model="form.noProxy"
              type="text"
              placeholder="localhost,127.0.0.1"
              class="h-9 w-full rounded-[6px] border border-[#27272A] bg-[#0B0B0E] px-3 font-mono text-[12px] text-[#FAFAFA]"
            />
          </label>
        </div>
        <div class="flex justify-end gap-2 pt-2">
          <button type="button" class="cs-btn cs-btn-ghost h-9 px-3 text-[12px]" @click="showFormModal = false">Batal</button>
          <button
            type="submit"
            :disabled="savingPool"
            class="inline-flex h-9 items-center rounded-[6px] bg-[#F97316] px-4 text-[12px] font-semibold text-[#09090B] hover:bg-[#FB923C]"
          >
            {{ savingPool ? "Menyimpan..." : "Simpan" }}
          </button>
        </div>
      </form>
    </AppModal>

    <!-- Deploy Relay Modal -->
    <AppModal
      :open="activeRelayModal !== null"
      :title="`Deploy ${activeRelayModal ? activeRelayModal.toUpperCase() : ''} Relay`"
      subtitle="Deploy serverless relay worker dari referensi xrouter dan simpan langsung sebagai Relay Proxy Pool."
      max-width-class="max-w-lg"
      @update:open="(v: boolean) => { if (!v) activeRelayModal = null; }"
    >
      <form class="space-y-3" @submit.prevent="submitRelayDeploy">
        <template v-if="activeRelayModal === 'cloudflare'">
          <label class="block space-y-1">
            <span class="text-[12px] text-[#E4E4E7]">Cloudflare Account ID *</span>
            <input v-model="cfForm.accountId" required class="w-full rounded-[6px] border border-[#27272A] bg-[#0B0B0E] px-3 py-2 font-mono text-[12px] text-[#FAFAFA]" />
          </label>
          <label class="block space-y-1">
            <span class="text-[12px] text-[#E4E4E7]">Cloudflare API Token (Workers Edit) *</span>
            <input v-model="cfForm.apiToken" type="password" required class="w-full rounded-[6px] border border-[#27272A] bg-[#0B0B0E] px-3 py-2 font-mono text-[12px] text-[#FAFAFA]" />
          </label>
          <label class="block space-y-1">
            <span class="text-[12px] text-[#E4E4E7]">Worker Name</span>
            <input v-model="cfForm.projectName" class="w-full rounded-[6px] border border-[#27272A] bg-[#0B0B0E] px-3 py-2 font-mono text-[12px] text-[#FAFAFA]" />
          </label>
        </template>

        <template v-else-if="activeRelayModal === 'vercel'">
          <label class="block space-y-1">
            <span class="text-[12px] text-[#E4E4E7]">Vercel API Token *</span>
            <input v-model="vercelForm.vercelToken" type="password" required class="w-full rounded-[6px] border border-[#27272A] bg-[#0B0B0E] px-3 py-2 font-mono text-[12px] text-[#FAFAFA]" />
          </label>
          <div class="grid grid-cols-2 gap-3">
            <label class="block space-y-1">
              <span class="text-[12px] text-[#E4E4E7]">Project Prefix</span>
              <input v-model="vercelForm.projectName" class="w-full rounded-[6px] border border-[#27272A] bg-[#0B0B0E] px-3 py-2 font-mono text-[12px] text-[#FAFAFA]" />
            </label>
            <label class="block space-y-1">
              <span class="text-[12px] text-[#E4E4E7]">Jumlah Relay (1-10)</span>
              <input v-model.number="vercelForm.count" type="number" min="1" max="10" class="w-full rounded-[6px] border border-[#27272A] bg-[#0B0B0E] px-3 py-2 font-mono text-[12px] text-[#FAFAFA]" />
            </label>
          </div>
        </template>

        <template v-else-if="activeRelayModal === 'deno'">
          <label class="block space-y-1">
            <span class="text-[12px] text-[#E4E4E7]">Deno Deploy Token *</span>
            <input v-model="denoForm.denoToken" type="password" required class="w-full rounded-[6px] border border-[#27272A] bg-[#0B0B0E] px-3 py-2 font-mono text-[12px] text-[#FAFAFA]" />
          </label>
          <div class="grid grid-cols-2 gap-3">
            <label class="block space-y-1">
              <span class="text-[12px] text-[#E4E4E7]">Org Subdomain *</span>
              <input v-model="denoForm.orgDomain" required placeholder="org-name" class="w-full rounded-[6px] border border-[#27272A] bg-[#0B0B0E] px-3 py-2 font-mono text-[12px] text-[#FAFAFA]" />
            </label>
            <label class="block space-y-1">
              <span class="text-[12px] text-[#E4E4E7]">App Slug</span>
              <input v-model="denoForm.projectName" class="w-full rounded-[6px] border border-[#27272A] bg-[#0B0B0E] px-3 py-2 font-mono text-[12px] text-[#FAFAFA]" />
            </label>
          </div>
        </template>

        <template v-else-if="activeRelayModal === 'netlify'">
          <label class="block space-y-1">
            <span class="text-[12px] text-[#E4E4E7]">Netlify Personal Access Token *</span>
            <input v-model="netlifyForm.netlifyToken" type="password" required class="w-full rounded-[6px] border border-[#27272A] bg-[#0B0B0E] px-3 py-2 font-mono text-[12px] text-[#FAFAFA]" />
          </label>
          <label class="block space-y-1">
            <span class="text-[12px] text-[#E4E4E7]">Site Name</span>
            <input v-model="netlifyForm.projectName" class="w-full rounded-[6px] border border-[#27272A] bg-[#0B0B0E] px-3 py-2 font-mono text-[12px] text-[#FAFAFA]" />
          </label>
        </template>

        <div class="flex justify-end gap-2 pt-2">
          <button type="button" class="cs-btn cs-btn-ghost h-9 px-3 text-[12px]" @click="activeRelayModal = null">Batal</button>
          <button
            type="submit"
            :disabled="deployingRelay"
            class="inline-flex h-9 items-center rounded-[6px] bg-[#F97316] px-4 text-[12px] font-semibold text-[#09090B] hover:bg-[#FB923C]"
          >
            {{ deployingRelay ? "Deploying..." : "Deploy Relay" }}
          </button>
        </div>
      </form>
    </AppModal>

    <!-- Batch Import Modal -->
    <AppModal
      :open="showBatchModal"
      title="Batch Import Manual Proxies"
      subtitle="Masukkan daftar proxy (1 per baris: ip:port, http://user:pass@ip:port, atau Name|http://...)."
      max-width-class="max-w-lg"
      @update:open="(v: boolean) => { showBatchModal = v; }"
    >
      <div class="space-y-3">
        <textarea
          v-model="batchText"
          rows="7"
          placeholder="http://1.2.3.4:8080&#10;MyProxy|socks5://127.0.0.1:1080"
          class="w-full rounded-[6px] border border-[#27272A] bg-[#0B0B0E] p-3 font-mono text-[12px] text-[#FAFAFA]"
        />
        <label class="flex items-center gap-2 text-[12px] text-[#D4D4D8] cursor-pointer">
          <input v-model="batchSkipTest" type="checkbox" class="accent-[#F97316]" />
          <span>Lewati uji koneksi langsung (simpan tanpa probe)</span>
        </label>
        <div class="flex justify-end gap-2">
          <button type="button" class="cs-btn cs-btn-ghost h-9 px-3 text-[12px]" @click="showBatchModal = false">Batal</button>
          <button
            type="button"
            :disabled="importingBatch || !batchText.trim()"
            class="inline-flex h-9 items-center rounded-[6px] bg-[#F97316] px-4 text-[12px] font-semibold text-[#09090B] hover:bg-[#FB923C]"
            @click="runBatchImport"
          >
            {{ importingBatch ? "Mengimpor..." : "Import Proxies" }}
          </button>
        </div>
      </div>
    </AppModal>

    <!-- V2Ray / VLESS Local Bridge Modal -->
    <AppModal
      :open="showV2RayModal"
      title="V2Ray / VLESS SOCKS5 Bridge"
      subtitle="Arahkan tunnel lokal V2Ray/Xray/Sing-box (SOCKS5/HTTP) sebagai Manual Proxy Pool."
      max-width-class="max-w-md"
      @update:open="(v: boolean) => { showV2RayModal = v; }"
    >
      <div class="space-y-3">
        <label class="block space-y-1">
          <span class="text-[12px] text-[#E4E4E7]">Nama Bridge *</span>
          <input v-model="v2rayForm.name" class="w-full rounded-[6px] border border-[#27272A] bg-[#0B0B0E] px-3 py-2 text-[12.5px] text-[#FAFAFA]" />
        </label>
        <label class="block space-y-1">
          <span class="text-[12px] text-[#E4E4E7]">Local SOCKS5 / HTTP URL *</span>
          <input v-model="v2rayForm.url" class="w-full rounded-[6px] border border-[#27272A] bg-[#0B0B0E] px-3 py-2 font-mono text-[12px] text-[#FAFAFA]" />
        </label>
        <p class="font-mono text-[11px] text-[#71717A]">
          Jalankan client xray/v2ray dengan inbound SOCKS5 di port lokal lalu simpan URL bridge di atas.
        </p>
        <div class="flex justify-end gap-2">
          <button type="button" class="cs-btn cs-btn-ghost h-9 px-3 text-[12px]" @click="showV2RayModal = false">Batal</button>
          <button
            type="button"
            :disabled="savingPool"
            class="inline-flex h-9 items-center rounded-[6px] bg-[#F97316] px-4 text-[12px] font-semibold text-[#09090B]"
            @click="saveV2RayBridge"
          >
            Simpan Bridge
          </button>
        </div>
      </div>
    </AppModal>

    <!-- Delete Confirmation Modal -->
    <AppModal
      :open="Boolean(pendingDelete)"
      title="Hapus Proxy Pool?"
      :subtitle="pendingDelete ? `${pendingDelete.name} (${pendingDelete.url})` : ''"
      max-width-class="max-w-md"
      @update:open="(v: boolean) => { if (!v) pendingDelete = null; }"
    >
      <p class="text-[13px] text-[#A1A1AA]">
        Pastikan proxy pool ini tidak sedang terpasang pada koneksi provider aktif.
      </p>
      <template #footer>
        <div class="flex justify-end gap-2">
          <button type="button" class="cs-btn cs-btn-ghost h-9 px-3 text-[12px]" @click="pendingDelete = null">Batal</button>
          <button
            type="button"
            class="cs-btn h-9 border border-[#7F1D1D] bg-[#EF4444]/20 px-3.5 text-[12px] text-[#FCA5A5] hover:bg-[#EF4444]/30"
            @click="confirmDeletePool"
          >
            Hapus
          </button>
        </div>
      </template>
    </AppModal>
  </div>
</template>
