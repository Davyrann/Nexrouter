<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from "vue";
import { useRouter } from "vue-router";
import {
  Ban,
  CheckCircle2,
  Clock,
  Gauge,
  Hourglass,
  Pencil,
  RefreshCw,
  Trash2,
} from "@lucide/vue";
import {
  apiFetch,
  type ProviderQuotaAccountDTO,
  type QuotaWindowDTO,
  type SupportedQuotaProviderDTO,
} from "@/lib/api";
import { XROUTER_PROVIDERS } from "@/data/xrouterProviders";
import { useLiveTopics } from "@/lib/liveSync";
import { parseHexAmbient } from "@/lib/providerAmbient";
import AppModal from "@/components/AppModal.vue";
import AppSelect, { type SelectOption } from "@/components/AppSelect.vue";
import ProviderIcon from "@/components/provider/ProviderIcon.vue";

type AccountFilter = "all" | "active" | "disabled" | "available" | "exhausted" | "error";
type SortMode = "expiring" | "lowest" | "name";

const AUTO_REFRESH_INTERVAL_SEC = 60;
const CLIENT_CACHE_TTL_MS = AUTO_REFRESH_INTERVAL_SEC * 1000;

interface QuotaSnapshotCache {
  accounts: ProviderQuotaAccountDTO[];
  supportedProviders: SupportedQuotaProviderDTO[];
  fetchedAtMs: number;
  inFlight: Promise<void> | null;
}

const quotaSnapshotCache: QuotaSnapshotCache = {
  accounts: [],
  supportedProviders: [],
  fetchedAtMs: 0,
  inFlight: null,
};

const ACCOUNT_FILTER_OPTIONS: SelectOption<AccountFilter>[] = [
  { value: "all", label: "All accounts" },
  { value: "active", label: "Active only" },
  { value: "disabled", label: "Disabled only" },
  { value: "available", label: "Available (>0%)" },
  { value: "exhausted", label: "Exhausted (0%)" },
  { value: "error", label: "Has error" },
];

const SORT_OPTIONS: SelectOption<SortMode>[] = [
  { value: "expiring", label: "Expiring first" },
  { value: "lowest", label: "Lowest quota" },
  { value: "name", label: "Provider name" },
];

const router = useRouter();

const accounts = ref<ProviderQuotaAccountDTO[]>([]);
const supportedProviders = ref<SupportedQuotaProviderDTO[]>([]);
const loading = ref(true);
const refreshingAll = ref(false);
const hasLoaded = ref(false);
const loadError = ref<string | null>(null);

const providerFilter = ref<string>("all");
const accountFilter = ref<AccountFilter>("all");
const sortMode = ref<SortMode>("expiring");

const autoRefreshEnabled = ref(true);
const countdownSec = ref(AUTO_REFRESH_INTERVAL_SEC);
const nowMs = ref(Date.now());

const refreshingIds = ref<Set<string>>(new Set());
const bulkBusy = ref<"off-empty" | "on-avail" | null>(null);
const sampledColors = ref<Record<string, string>>({});

const confirmDeleteTarget = ref<ProviderQuotaAccountDTO | null>(null);
const deleting = ref(false);

let suppressProviderSyncUntil = 0;
let tickTimer: number | null = null;

const metaByProviderId = computed(() => {
  const map = new Map<string, { name: string; color: string; textIcon: string }>();
  for (const p of XROUTER_PROVIDERS) {
    map.set(p.id.toLowerCase(), {
      name: p.name,
      color: p.color || "#A1A1AA",
      textIcon: p.textIcon || p.name.slice(0, 2).toUpperCase(),
    });
  }
  return map;
});

function providerMeta(providerId: string) {
  const k = providerId.toLowerCase();
  return (
    metaByProviderId.value.get(k) ?? {
      name: providerId,
      color: "#A1A1AA",
      textIcon: providerId.slice(0, 2).toUpperCase(),
    }
  );
}

function accountRgb(providerId: string): string {
  const meta = providerMeta(providerId);
  return sampledColors.value[providerId] || parseHexAmbient(meta.color).rgb;
}

function syncSnapshotCache(nextAccounts = accounts.value, nextProviders = supportedProviders.value) {
  quotaSnapshotCache.accounts = nextAccounts;
  quotaSnapshotCache.supportedProviders = nextProviders;
}

async function fetchQuotas(silent: boolean, force = false) {
  if (!force && quotaSnapshotCache.inFlight) {
    return quotaSnapshotCache.inFlight;
  }
  const run = (async () => {
    if (!silent && !hasLoaded.value) {
      loading.value = true;
      loadError.value = null;
    } else if (!silent) {
      refreshingAll.value = true;
    }
    try {
      const endpoint = force ? "/api/quota?refresh=1" : "/api/quota";
      const res = await apiFetch<{
        accounts?: ProviderQuotaAccountDTO[];
        supportedProviders?: SupportedQuotaProviderDTO[];
      }>(endpoint);
      const nextAccounts = res.accounts ?? [];
      const nextProviders = res.supportedProviders ?? [];
      accounts.value = nextAccounts;
      supportedProviders.value = nextProviders;
      hasLoaded.value = true;
      loadError.value = null;
      countdownSec.value = AUTO_REFRESH_INTERVAL_SEC;
      quotaSnapshotCache.fetchedAtMs = Date.now();
      syncSnapshotCache(nextAccounts, nextProviders);
    } catch (err) {
      if (!silent || !hasLoaded.value) {
        loadError.value = err instanceof Error ? err.message : "Gagal memuat data kuota provider";
      }
    } finally {
      loading.value = false;
      refreshingAll.value = false;
    }
  })();

  if (!force) {
    const tracked = run.finally(() => {
      if (quotaSnapshotCache.inFlight === tracked) {
        quotaSnapshotCache.inFlight = null;
      }
    });
    quotaSnapshotCache.inFlight = tracked;
    return tracked;
  }
  return run;
}

async function refreshSingle(acc: ProviderQuotaAccountDTO) {
  if (refreshingIds.value.has(acc.connectionId)) return;
  const next = new Set(refreshingIds.value);
  next.add(acc.connectionId);
  refreshingIds.value = next;
  try {
    const res = await apiFetch<{ account: ProviderQuotaAccountDTO }>(
      `/api/quota/${encodeURIComponent(acc.connectionId)}/refresh`,
      { method: "POST" },
    );
    if (res.account) {
      accounts.value = accounts.value.map((a) =>
        a.connectionId === acc.connectionId ? res.account : a,
      );
      syncSnapshotCache();
    }
  } catch {
    // Keep existing account snapshot if transient refresh fails
  } finally {
    const done = new Set(refreshingIds.value);
    done.delete(acc.connectionId);
    refreshingIds.value = done;
  }
}

async function toggleAccountActive(acc: ProviderQuotaAccountDTO) {
  const nextActive = !acc.isActive;
  suppressProviderSyncUntil = Date.now() + 2500;
  accounts.value = accounts.value.map((a) =>
    a.connectionId === acc.connectionId ? { ...a, isActive: nextActive } : a,
  );
  syncSnapshotCache();
  try {
    await apiFetch(`/api/providers/${encodeURIComponent(acc.connectionId)}`, {
      method: "PUT",
      body: JSON.stringify({ isActive: nextActive }),
    });
  } catch {
    accounts.value = accounts.value.map((a) =>
      a.connectionId === acc.connectionId ? { ...a, isActive: !nextActive } : a,
    );
    syncSnapshotCache();
  }
}

function isAccountExhausted(acc: ProviderQuotaAccountDTO): boolean {
  if (acc.error || acc.quotas.length === 0) return false;
  const bounded = acc.quotas.filter((q) => !q.unlimited);
  if (bounded.length === 0) return false;
  return bounded.every((q) => q.remainingPercent <= 0);
}

function isAccountAvailable(acc: ProviderQuotaAccountDTO): boolean {
  if (acc.error) return false;
  if (acc.quotas.length === 0) return true;
  return acc.quotas.some((q) => q.unlimited || q.remainingPercent > 0);
}

async function turnOffEmpty() {
  const targets = accounts.value.filter((a) => a.isActive && isAccountExhausted(a));
  if (targets.length === 0 || bulkBusy.value) return;
  bulkBusy.value = "off-empty";
  suppressProviderSyncUntil = Date.now() + 2500;
  const targetIds = new Set(targets.map((t) => t.connectionId));
  accounts.value = accounts.value.map((a) =>
    targetIds.has(a.connectionId) ? { ...a, isActive: false } : a,
  );
  syncSnapshotCache();
  try {
    await Promise.allSettled(
      targets.map((t) =>
        apiFetch(`/api/providers/${encodeURIComponent(t.connectionId)}`, {
          method: "PUT",
          body: JSON.stringify({ isActive: false }),
        }),
      ),
    );
  } finally {
    bulkBusy.value = null;
  }
}

async function turnOnAvailable() {
  const targets = accounts.value.filter((a) => !a.isActive && isAccountAvailable(a));
  if (targets.length === 0 || bulkBusy.value) return;
  bulkBusy.value = "on-avail";
  suppressProviderSyncUntil = Date.now() + 2500;
  const targetIds = new Set(targets.map((t) => t.connectionId));
  accounts.value = accounts.value.map((a) =>
    targetIds.has(a.connectionId) ? { ...a, isActive: true } : a,
  );
  syncSnapshotCache();
  try {
    await Promise.allSettled(
      targets.map((t) =>
        apiFetch(`/api/providers/${encodeURIComponent(t.connectionId)}`, {
          method: "PUT",
          body: JSON.stringify({ isActive: true }),
        }),
      ),
    );
  } finally {
    bulkBusy.value = null;
  }
}

async function confirmDeleteAccount() {
  const target = confirmDeleteTarget.value;
  if (!target) return;
  deleting.value = true;
  suppressProviderSyncUntil = Date.now() + 2500;
  try {
    await apiFetch(`/api/providers/${encodeURIComponent(target.connectionId)}`, {
      method: "DELETE",
    });
    accounts.value = accounts.value.filter((a) => a.connectionId !== target.connectionId);
    syncSnapshotCache();
    confirmDeleteTarget.value = null;
  } catch (err) {
    loadError.value = err instanceof Error ? err.message : "Gagal menghapus koneksi akun";
  } finally {
    deleting.value = false;
  }
}

function toggleAutoRefresh() {
  autoRefreshEnabled.value = !autoRefreshEnabled.value;
  if (autoRefreshEnabled.value) {
    countdownSec.value = AUTO_REFRESH_INTERVAL_SEC;
  }
}

const providerOptions = computed<SelectOption<string>[]>(() => {
  const counts = new Map<string, { name: string; count: number }>();
  for (const a of accounts.value) {
    const prev = counts.get(a.provider);
    if (prev) {
      prev.count += 1;
    } else {
      counts.set(a.provider, { name: a.providerName, count: 1 });
    }
  }
  const opts: SelectOption<string>[] = [{ value: "all", label: "All providers" }];
  const sorted = Array.from(counts.entries()).sort((a, b) => a[1].name.localeCompare(b[1].name));
  for (const [id, info] of sorted) {
    opts.push({ value: id, label: `${info.name} (${info.count})` });
  }
  return opts;
});

function earliestResetMs(acc: ProviderQuotaAccountDTO): number {
  let minTs = Number.POSITIVE_INFINITY;
  for (const q of acc.quotas) {
    if (!q.resetAt) continue;
    const ts = Date.parse(q.resetAt);
    if (!Number.isNaN(ts) && ts < minTs) {
      minTs = ts;
    }
  }
  return minTs;
}

function minRemainingPct(acc: ProviderQuotaAccountDTO): number {
  const bounded = acc.quotas.filter((q) => !q.unlimited);
  if (bounded.length === 0) return acc.error ? -1 : 101;
  return Math.min(...bounded.map((q) => q.remainingPercent));
}

const filteredAccounts = computed(() => {
  return accounts.value
    .filter((a) => {
      if (providerFilter.value !== "all" && a.provider !== providerFilter.value) {
        return false;
      }
      switch (accountFilter.value) {
        case "active":
          return a.isActive;
        case "disabled":
          return !a.isActive;
        case "available":
          return isAccountAvailable(a);
        case "exhausted":
          return isAccountExhausted(a);
        case "error":
          return Boolean(a.error);
        default:
          return true;
      }
    })
    .sort((a, b) => {
      if (sortMode.value === "expiring") {
        const ta = earliestResetMs(a);
        const tb = earliestResetMs(b);
        if (ta !== tb) return ta - tb;
      } else if (sortMode.value === "lowest") {
        const pa = minRemainingPct(a);
        const pb = minRemainingPct(b);
        if (pa !== pb) return pa - pb;
      }
      const pCmp = a.providerName.localeCompare(b.providerName);
      if (pCmp !== 0) return pCmp;
      return a.name.localeCompare(b.name);
    });
});

const emptyActiveCount = computed(
  () => accounts.value.filter((a) => a.isActive && isAccountExhausted(a)).length,
);
const availableDisabledCount = computed(
  () => accounts.value.filter((a) => !a.isActive && isAccountAvailable(a)).length,
);

function barColorClass(q: QuotaWindowDTO): string {
  if (q.unlimited) return "bg-[#22C55E]";
  if (q.remainingPercent >= 50) return "bg-[#22C55E]";
  if (q.remainingPercent >= 20) return "bg-[#F59E0B]";
  return "bg-[#EF4444]";
}

function pctTextClass(q: QuotaWindowDTO): string {
  if (q.unlimited) return "text-[#4ADE80]";
  if (q.remainingPercent >= 50) return "text-[#4ADE80]";
  if (q.remainingPercent >= 20) return "text-[#FBBF24]";
  return "text-[#F87171]";
}

function formatNum(val: number): string {
  if (!Number.isFinite(val)) return "0";
  if (Math.abs(val - Math.round(val)) < 1e-6) {
    return Math.round(val).toLocaleString();
  }
  return val.toLocaleString(undefined, { maximumFractionDigits: 2 });
}

function formatQuotaLeftLabel(q: QuotaWindowDTO): string {
  if (q.unlimited) {
    return `${formatNum(q.used)} used · Unlimited`;
  }
  if (q.unit === "%") {
    return `${formatNum(q.remainingPercent)}% remaining`;
  }
  if (q.unit === "$") {
    return `$${q.used.toFixed(2)} / $${q.limit.toFixed(2)}`;
  }
  return `${formatNum(q.used)} / ${formatNum(q.limit)}`;
}

function formatResetCountdown(resetAt?: string): string {
  if (!resetAt) return "";
  const ts = Date.parse(resetAt);
  if (Number.isNaN(ts)) return "";
  const diffMs = ts - nowMs.value;
  if (diffMs <= 0) return "resetting soon";
  const totalMin = Math.floor(diffMs / 60_000);
  const days = Math.floor(totalMin / (60 * 24));
  const hours = Math.floor((totalMin % (60 * 24)) / 60);
  const mins = totalMin % 60;
  if (days > 0) return `in ${days}d ${hours}h ${mins}m`;
  if (hours > 0) return `in ${hours}h ${mins}m`;
  return `in ${Math.max(1, mins)}m`;
}

function handleVisibilityChange() {
  if (typeof document === "undefined" || document.hidden || !autoRefreshEnabled.value) return;
  const ageMs = Date.now() - quotaSnapshotCache.fetchedAtMs;
  if (quotaSnapshotCache.fetchedAtMs === 0 || ageMs >= CLIENT_CACHE_TTL_MS) {
    void fetchQuotas(true, false);
  }
}

onMounted(() => {
  if (quotaSnapshotCache.fetchedAtMs > 0) {
    accounts.value = quotaSnapshotCache.accounts;
    supportedProviders.value = quotaSnapshotCache.supportedProviders;
    hasLoaded.value = true;
    loading.value = false;
    const ageMs = Date.now() - quotaSnapshotCache.fetchedAtMs;
    if (ageMs < CLIENT_CACHE_TTL_MS) {
      countdownSec.value = Math.max(1, Math.ceil((CLIENT_CACHE_TTL_MS - ageMs) / 1000));
    } else {
      void fetchQuotas(true, false);
    }
  } else {
    void fetchQuotas(false, false);
  }

  if (typeof document !== "undefined") {
    document.addEventListener("visibilitychange", handleVisibilityChange);
  }

  tickTimer = window.setInterval(() => {
    nowMs.value = Date.now();
    if (!autoRefreshEnabled.value) return;
    if (typeof document !== "undefined" && document.hidden) return;
    if (countdownSec.value <= 1) {
      countdownSec.value = AUTO_REFRESH_INTERVAL_SEC;
      void fetchQuotas(true, false);
    } else {
      countdownSec.value -= 1;
    }
  }, 1000);
});

onBeforeUnmount(() => {
  if (typeof document !== "undefined") {
    document.removeEventListener("visibilitychange", handleVisibilityChange);
  }
  if (tickTimer !== null) {
    window.clearInterval(tickTimer);
    tickTimer = null;
  }
});

useLiveTopics(["providers", "reconnect"], (topic) => {
  if (topic === "providers" && Date.now() < suppressProviderSyncUntil) {
    return;
  }
  void fetchQuotas(true, false);
});
</script>

<template>
  <div class="mx-auto w-full max-w-6xl space-y-5">
    <!-- Top Header & Quota Action Bar (matches reference Quota Tracker) -->
    <section class="rounded-[8px] border border-[#27272A] bg-[#111114] p-4 space-y-3.5">
      <div class="flex flex-col gap-3 xl:flex-row xl:items-center xl:justify-between">
        <div class="flex items-center gap-3 min-w-0">
          <div class="flex h-9 w-9 shrink-0 items-center justify-center rounded-[7px] border border-[#27272A] bg-[#0B0B0E] text-[#F97316]">
            <Gauge class="h-4 w-4" />
          </div>
          <div class="min-w-0">
            <h2 class="font-display text-[17px] font-semibold tracking-tight text-[#FAFAFA]">
              Quota Tracker
            </h2>
            <p class="text-[12px] text-[#71717A]">
              Pantau limit & kredit akun untuk provider yang mendukung pengecekan kuota.
            </p>
          </div>
        </div>

        <div class="flex flex-wrap items-center gap-2">
          <AppSelect
            v-model="providerFilter"
            :options="providerOptions"
            aria-label="Filter provider kuota"
          />

          <AppSelect
            v-model="accountFilter"
            :options="ACCOUNT_FILTER_OPTIONS"
            aria-label="Filter status akun"
          />

          <AppSelect
            v-model="sortMode"
            :options="SORT_OPTIONS"
            aria-label="Urutkan kuota"
          />

          <button
            type="button"
            class="inline-flex h-9 items-center gap-1.5 rounded-[6px] border border-[#EF4444]/40 bg-[#EF4444]/10 px-3 font-mono text-[11px] font-medium text-[#FCA5A5] hover:bg-[#EF4444]/20 disabled:opacity-45 cursor-pointer transition-colors"
            :disabled="bulkBusy !== null || emptyActiveCount === 0"
            @click="turnOffEmpty"
          >
            <Ban class="h-3.5 w-3.5" />
            <span>Turn off Empty</span>
          </button>

          <button
            type="button"
            class="inline-flex h-9 items-center gap-1.5 rounded-[6px] border border-[#22C55E]/40 bg-[#22C55E]/10 px-3 font-mono text-[11px] font-medium text-[#86EFAC] hover:bg-[#22C55E]/20 disabled:opacity-45 cursor-pointer transition-colors"
            :disabled="bulkBusy !== null || availableDisabledCount === 0"
            @click="turnOnAvailable"
          >
            <CheckCircle2 class="h-3.5 w-3.5" />
            <span>Turn on Available</span>
          </button>

          <button
            type="button"
            :class="[
              'inline-flex h-9 items-center gap-1.5 rounded-[6px] border px-3 font-mono text-[11px] font-medium cursor-pointer transition-colors',
              autoRefreshEnabled
                ? 'border-[#3F3F46] bg-[#18181B] text-[#E4E4E7]'
                : 'border-[#27272A] bg-[#09090B] text-[#71717A] hover:text-[#D4D4D8]',
            ]"
            @click="toggleAutoRefresh"
          >
            <Clock class="h-3.5 w-3.5 text-[#A1A1AA]" />
            <span class="tabular-nums">
              {{ autoRefreshEnabled ? `Auto-refresh (${countdownSec}s)` : "Auto-refresh off" }}
            </span>
          </button>

          <button
            type="button"
            class="cs-btn cs-btn-ghost h-9 w-9 p-0"
            :disabled="refreshingAll"
            title="Refresh semua kuota sekarang"
            aria-label="Refresh semua kuota"
            @click="fetchQuotas(false, true)"
          >
            <RefreshCw :class="['h-3.5 w-3.5', refreshingAll ? 'animate-spin' : '']" />
          </button>
        </div>
      </div>
    </section>

    <!-- Loading & Error -->
    <div v-if="loading" class="rounded-[8px] border border-[#27272A] bg-[#111114] p-6 font-mono text-[12px] text-[#71717A]">
      Memeriksa kuota akun provider...
    </div>

    <div
      v-else-if="loadError"
      class="flex items-center justify-between gap-3 rounded-[8px] border border-[#7F1D1D] bg-[#450A0A]/40 px-4 py-3 text-[13px] text-[#FCA5A5]"
    >
      <span>{{ loadError }}</span>
      <button type="button" class="cs-btn cs-btn-ghost h-8 px-3 text-[12px]" @click="fetchQuotas(false)">
        Coba lagi
      </button>
    </div>

    <!-- Empty State -->
    <section
      v-else-if="accounts.length === 0"
      class="rounded-[8px] border border-dashed border-[#27272A] bg-[#111114] px-6 py-10 text-center space-y-4"
    >
      <div class="space-y-1.5">
        <p class="text-[14px] font-medium text-[#FAFAFA]">
          Belum ada akun provider yang mendukung pengecekan kuota
        </p>
        <p class="text-[12px] text-[#71717A] max-w-xl mx-auto">
          Halaman Quota hanya menampilkan akun dari provider yang menyediakan pengecekan limit atau saldo upstream. Hubungkan salah satu provider berikut untuk mulai memantau kuota:
        </p>
      </div>

      <div class="mx-auto flex max-w-2xl flex-wrap justify-center gap-1.5">
        <button
          v-for="sp in supportedProviders"
          :key="sp.id"
          type="button"
          class="rounded-[5px] border border-[#27272A] bg-[#09090B] px-2.5 py-1 font-mono text-[11px] text-[#D4D4D8] hover:border-[#52525B] hover:text-[#FAFAFA] cursor-pointer transition-colors"
          @click="router.push(`/provider/${encodeURIComponent(sp.id)}`)"
        >
          {{ sp.name }}
        </button>
      </div>
    </section>

    <section
      v-else-if="filteredAccounts.length === 0"
      class="rounded-[8px] border border-dashed border-[#27272A] bg-[#111114] px-6 py-10 text-center space-y-2"
    >
      <p class="text-[14px] font-medium text-[#FAFAFA]">Tidak ada akun kuota yang cocok dengan filter</p>
      <button
        type="button"
        class="cs-btn cs-btn-ghost h-8 px-3 text-[12px]"
        @click="providerFilter = 'all'; accountFilter = 'all'"
      >
        Reset filter
      </button>
    </section>

    <!-- 2-Column Quota Cards Grid -->
    <section v-else class="grid grid-cols-1 gap-4 lg:grid-cols-2">
      <article
        v-for="acc in filteredAccounts"
        :key="acc.connectionId"
        :class="[
          'relative overflow-hidden rounded-[8px] border bg-[#111114] p-4 flex flex-col gap-3.5 transition-colors',
          acc.isActive ? 'border-[#27272A]' : 'border-[#1E1E22] opacity-80',
        ]"
        :style="{
          backgroundImage: acc.isActive
            ? `radial-gradient(120% 85% at 6% 0%, rgba(${accountRgb(acc.provider)}, 0.11), transparent 58%)`
            : undefined,
        }"
      >
        <!-- Card Header -->
        <div class="flex flex-col gap-2.5 sm:flex-row sm:items-start sm:justify-between sm:gap-3">
          <div class="flex items-center gap-3 min-w-0">
            <div class="flex h-9 w-9 shrink-0 items-center justify-center rounded-[7px] border border-[#27272A] bg-[#0B0B0E]">
              <ProviderIcon
                :provider-id="acc.provider"
                :name="acc.providerName"
                :text-icon="providerMeta(acc.provider).textIcon"
                :color="providerMeta(acc.provider).color"
                :size="20"
                @ambient="(rgb) => { sampledColors[acc.provider] = rgb; }"
              />
            </div>

            <div class="min-w-0">
              <div class="flex flex-wrap items-center gap-2">
                <h3 class="truncate text-[14px] font-semibold text-[#FAFAFA]">
                  {{ acc.providerName }}
                </h3>
                <span
                  v-if="acc.plan"
                  class="rounded-[4px] border border-[#27272A] bg-[#09090B] px-1.5 py-0.5 font-mono text-[10px] text-[#A1A1AA]"
                >
                  {{ acc.plan }}
                </span>
              </div>
              <div class="mt-0.5 truncate text-[12px] text-[#71717A]">
                <span>{{ acc.email || acc.name }}</span>
                <span v-if="acc.email && acc.name && acc.email !== acc.name" class="text-[#52525B]">
                  · {{ acc.name }}
                </span>
              </div>
            </div>
          </div>

          <!-- Per-Account Controls: Refresh, Edit, Delete, Toggle Switch -->
          <div class="flex shrink-0 items-center gap-1.5">
            <button
              type="button"
              class="inline-flex h-7 w-7 items-center justify-center rounded-[5px] text-[#71717A] hover:bg-[#18181B] hover:text-[#FAFAFA] cursor-pointer transition-colors"
              title="Refresh kuota akun ini"
              aria-label="Refresh kuota akun"
              :disabled="refreshingIds.has(acc.connectionId)"
              @click="refreshSingle(acc)"
            >
              <RefreshCw
                :class="['h-3.5 w-3.5', refreshingIds.has(acc.connectionId) ? 'animate-spin text-[#FAFAFA]' : '']"
              />
            </button>

            <button
              type="button"
              class="inline-flex h-7 w-7 items-center justify-center rounded-[5px] text-[#71717A] hover:bg-[#18181B] hover:text-[#FAFAFA] cursor-pointer transition-colors"
              title="Kelola koneksi provider"
              aria-label="Kelola koneksi provider"
              @click="router.push(`/provider/${encodeURIComponent(acc.provider)}`)"
            >
              <Pencil class="h-3.5 w-3.5" />
            </button>

            <button
              type="button"
              class="inline-flex h-7 w-7 items-center justify-center rounded-[5px] text-[#71717A] hover:bg-[#450A0A]/50 hover:text-[#FCA5A5] cursor-pointer transition-colors"
              title="Hapus koneksi akun"
              aria-label="Hapus koneksi akun"
              @click="confirmDeleteTarget = acc"
            >
              <Trash2 class="h-3.5 w-3.5" />
            </button>

            <button
              type="button"
              role="switch"
              :aria-label="acc.isActive ? `Nonaktifkan ${acc.name}` : `Aktifkan ${acc.name}`"
              :aria-checked="acc.isActive"
              :class="[
                'ml-1 relative inline-flex h-5 w-9 shrink-0 items-center rounded-full ring-1 ring-inset transition-colors duration-150 focus:outline-none focus-visible:ring-2 focus-visible:ring-[#71717A] cursor-pointer',
                acc.isActive ? 'ring-[#F97316] bg-[#F97316]' : 'ring-[#3F3F46] bg-[#18181B]',
              ]"
              @click="toggleAccountActive(acc)"
            >
              <span
                :class="[
                  'inline-block h-3.5 w-3.5 rounded-full transition-transform duration-150',
                  acc.isActive ? 'translate-x-[18px] bg-[#FAFAFA]' : 'translate-x-[3px] bg-[#71717A]',
                ]"
              />
            </button>
          </div>
        </div>

        <!-- Card Body: Auth/Fetch Error OR Quota Bars -->
        <div
          v-if="acc.error"
          class="flex flex-1 min-h-[104px] items-center justify-center rounded-[6px] border border-[#1E1E22] bg-[#0B0B0E]/70 px-4 py-6 text-center text-[12px] text-[#A1A1AA]"
        >
          {{ acc.error }}
        </div>

        <div
          v-else-if="acc.quotas.length === 0"
          class="flex flex-1 min-h-[84px] items-center justify-center rounded-[6px] border border-[#1E1E22] bg-[#0B0B0E]/60 px-4 py-5 text-center font-mono text-[11px] text-[#71717A]"
        >
          Tidak ada jendela kuota aktif yang dilaporkan upstream.
        </div>

        <div v-else class="space-y-2.5">
          <div class="font-mono text-[11px] text-[#71717A]">
            {{ acc.quotas.length }} {{ acc.quotas.length === 1 ? "quota" : "quotas" }}
          </div>

          <div
            v-for="q in acc.quotas"
            :key="q.id"
            class="rounded-[6px] border border-[#1E1E22] bg-[#0B0B0E] p-3 space-y-2"
          >
            <div class="flex items-center justify-between gap-2 text-[12px]">
              <span class="font-medium text-[#E4E4E7] truncate">{{ q.label }}</span>
              <span :class="['font-mono font-semibold tabular-nums shrink-0', pctTextClass(q)]">
                {{ q.unlimited ? "Unlimited" : `${Math.round(q.remainingPercent)}%` }}
              </span>
            </div>

            <div class="h-1.5 w-full overflow-hidden rounded-full bg-[#18181B]">
              <div
                :class="['h-full rounded-full transition-all duration-300', barColorClass(q)]"
                :style="{ width: q.unlimited ? '100%' : `${Math.max(0, Math.min(100, q.remainingPercent))}%` }"
              />
            </div>

            <div class="flex items-center justify-between gap-2 font-mono text-[11px] text-[#71717A] tabular-nums">
              <span>{{ formatQuotaLeftLabel(q) }}</span>
              <span v-if="q.resetAt" class="inline-flex items-center gap-1 text-[#A1A1AA]">
                <Hourglass class="h-3 w-3 text-[#71717A]" />
                <span>{{ formatResetCountdown(q.resetAt) }}</span>
              </span>
            </div>
          </div>
        </div>
      </article>
    </section>

    <!-- Delete Confirmation Modal -->
    <AppModal
      :open="Boolean(confirmDeleteTarget)"
      title="Hapus koneksi akun?"
      :subtitle="confirmDeleteTarget ? `${confirmDeleteTarget.providerName} · ${confirmDeleteTarget.email || confirmDeleteTarget.name}` : ''"
      max-width-class="max-w-md"
      @update:open="(v: boolean) => { if (!v) confirmDeleteTarget = null; }"
    >
      <p class="text-[13px] text-[#A1A1AA]">
        Koneksi akun ini akan dihapus permanen dari gateway Nexroute.
      </p>

      <template #footer>
        <div class="flex items-center justify-end gap-2">
          <button
            type="button"
            class="cs-btn cs-btn-ghost h-9 px-3 text-[12px]"
            @click="confirmDeleteTarget = null"
          >
            Batal
          </button>
          <button
            type="button"
            :disabled="deleting"
            class="cs-btn h-9 border border-[#7F1D1D] bg-[#EF4444]/20 px-3.5 text-[12px] text-[#FCA5A5] hover:bg-[#EF4444]/30"
            @click="confirmDeleteAccount"
          >
            {{ deleting ? "Menghapus..." : "Hapus Akun" }}
          </button>
        </div>
      </template>
    </AppModal>
  </div>
</template>
