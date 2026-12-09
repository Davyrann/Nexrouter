<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref } from "vue";
import {
  Ban,
  Check,
  Copy,
  RefreshCw,
  Search,
  ShieldBan,
  Terminal,
  Trash2,
} from "@lucide/vue";
import { apiFetch } from "@/lib/api";

interface ConsoleLogLineDTO {
  id: string;
  timestamp: string;
  level: string;
  component: string;
  message: string;
  fields?: Record<string, unknown>;
}

interface IPBanDTO {
  ip: string;
  reason?: string;
  notes?: string;
  failedAttempts?: number;
  expiresAt?: string | null;
  createdAt?: string;
}

interface JailedIPDTO {
  ip: string;
  attempts: number;
  lockedUntil: string;
  reason?: string;
  remainingSec: number;
}

interface SecurityEventDTO {
  id?: string;
  type: string;
  severity: string;
  ip: string;
  actor?: string;
  detail?: string;
  createdAt: string;
}

const MAX_LINES = 500;

const activeTab = ref<"logs" | "bans">("logs");
const lines = ref<ConsoleLogLineDTO[]>([]);
const connected = ref(false);
const levelFilter = ref<string>("ALL");
const searchQuery = ref("");
const autoScroll = ref(true);
const copiedLogs = ref(false);
const logBoxRef = ref<HTMLElement | null>(null);

// Banned IPs state
const bans = ref<IPBanDTO[]>([]);
const jailed = ref<JailedIPDTO[]>([]);
const securityEvents = ref<SecurityEventDTO[]>([]);
const loadingBans = ref(false);
const banError = ref<string | null>(null);
const banBusy = ref<string | null>(null);
const banForm = ref({ ip: "", reason: "manual", durationMinutes: 60 });

let es: EventSource | null = null;

const filteredLines = computed(() => {
  const lvl = levelFilter.value;
  const q = searchQuery.value.trim().toLowerCase();
  return lines.value.filter((line) => {
    if (lvl !== "ALL" && line.level.toUpperCase() !== lvl) return false;
    if (q) {
      const hay = `${line.component} ${line.message} ${line.level}`.toLowerCase();
      if (!hay.includes(q)) return false;
    }
    return true;
  });
});

function scrollToBottom() {
  if (!autoScroll.value || activeTab.value !== "logs") return;
  void nextTick(() => {
    if (logBoxRef.value) {
      logBoxRef.value.scrollTop = logBoxRef.value.scrollHeight;
    }
  });
}

function connectLogStream() {
  if (es || typeof EventSource === "undefined") return;
  const source = new EventSource("/api/translator/console-logs/stream", { withCredentials: true });
  es = source;

  source.onopen = () => {
    connected.value = true;
  };

  source.onmessage = (ev) => {
    connected.value = true;
    try {
      const msg = JSON.parse(ev.data) as {
        type?: string;
        lines?: ConsoleLogLineDTO[];
        line?: ConsoleLogLineDTO;
      };
      if (msg.type === "init" && Array.isArray(msg.lines)) {
        lines.value = msg.lines.slice(-MAX_LINES);
        scrollToBottom();
      } else if (msg.type === "line" && msg.line) {
        const next = [...lines.value, msg.line];
        lines.value = next.length > MAX_LINES ? next.slice(-MAX_LINES) : next;
        scrollToBottom();
      } else if (msg.type === "clear") {
        lines.value = [];
      }
    } catch {
      // ignore keepalive / non-JSON frame
    }
  };

  source.onerror = () => {
    connected.value = false;
  };
}

async function clearConsoleLogs() {
  try {
    await apiFetch("/api/translator/console-logs", { method: "DELETE" });
    lines.value = [];
  } catch {
    // ignore
  }
}

async function copyVisibleLogs() {
  const text = filteredLines.value
    .map((l) => `${l.timestamp} [${l.level}] [${l.component}] ${l.message}`)
    .join("\n");
  if (!text) return;
  try {
    await navigator.clipboard.writeText(text);
    copiedLogs.value = true;
    window.setTimeout(() => {
      copiedLogs.value = false;
    }, 1800);
  } catch {
    // ignore
  }
}

function levelClass(level: string): string {
  switch (level.toUpperCase()) {
    case "ERROR":
      return "text-[#FCA5A5]";
    case "WARN":
      return "text-[#FBBF24]";
    case "DEBUG":
      return "text-[#71717A]";
    default:
      return "text-[#60A5FA]";
  }
}

async function loadSecurityData() {
  loadingBans.value = true;
  banError.value = null;
  try {
    const [bRes, eRes] = await Promise.all([
      apiFetch<{ bans?: IPBanDTO[]; jailed?: JailedIPDTO[] }>("/api/security/bans"),
      apiFetch<{ events?: SecurityEventDTO[] }>("/api/security/events").catch(() => ({ events: [] })),
    ]);
    bans.value = bRes.bans ?? [];
    jailed.value = bRes.jailed ?? [];
    securityEvents.value = (eRes.events ?? []).slice(0, 30);
  } catch (err) {
    banError.value = err instanceof Error ? err.message : "Gagal memuat data keamanan IP (khusus Admin)";
  } finally {
    loadingBans.value = false;
  }
}

async function addManualBan() {
  const ip = banForm.value.ip.trim();
  if (!ip || banBusy.value) return;
  banBusy.value = "add";
  banError.value = null;
  try {
    await apiFetch("/api/security/bans", {
      method: "POST",
      body: JSON.stringify({
        ip,
        reason: banForm.value.reason.trim() || "manual",
        durationMinutes: Number(banForm.value.durationMinutes) || 0,
      }),
    });
    banForm.value.ip = "";
    await loadSecurityData();
  } catch (err) {
    banError.value = err instanceof Error ? err.message : "Gagal memblokir IP";
  } finally {
    banBusy.value = null;
  }
}

async function unbanIP(ip: string, isAutoJail: boolean) {
  banBusy.value = ip;
  try {
    if (isAutoJail) {
      await apiFetch(`/api/security/jail?ip=${encodeURIComponent(ip)}`, { method: "DELETE" });
    } else {
      await apiFetch(`/api/security/bans?ip=${encodeURIComponent(ip)}`, { method: "DELETE" });
    }
    await loadSecurityData();
  } catch (err) {
    banError.value = err instanceof Error ? err.message : "Gagal membuka blokir IP";
  } finally {
    banBusy.value = null;
  }
}

onMounted(() => {
  connectLogStream();
  void loadSecurityData();
});

onBeforeUnmount(() => {
  if (es) {
    es.close();
    es = null;
  }
});
</script>

<template>
  <div class="mx-auto w-full max-w-6xl space-y-4">
    <section class="rounded-[8px] border border-[#27272A] bg-[#111114] overflow-hidden">
      <!-- Header & Tabs -->
      <div class="flex flex-col gap-3 border-b border-[#1E1E22] p-4 sm:flex-row sm:items-center sm:justify-between">
        <div class="flex flex-wrap items-center gap-2.5 min-w-0">
          <div class="flex h-8 w-8 shrink-0 items-center justify-center rounded-[6px] border border-[#27272A] bg-[#0B0B0E] text-[#F97316]">
            <Terminal class="h-4 w-4" />
          </div>
          <div class="flex flex-wrap items-center gap-1 rounded-[6px] border border-[#27272A] bg-[#0B0B0E] p-0.5 font-mono text-[11.5px]">
            <button
              type="button"
              :class="[
                'rounded-[4px] px-2.5 py-1 cursor-pointer transition-colors',
                activeTab === 'logs' ? 'bg-[#18181B] text-[#FAFAFA] font-semibold' : 'text-[#71717A] hover:text-[#E4E4E7]',
              ]"
              @click="activeTab = 'logs'"
            >
              Console Logs ({{ lines.length }})
            </button>
            <button
              type="button"
              :class="[
                'inline-flex items-center gap-1 rounded-[4px] px-2.5 py-1 cursor-pointer transition-colors',
                activeTab === 'bans' ? 'bg-[#18181B] text-[#FAFAFA] font-semibold' : 'text-[#71717A] hover:text-[#E4E4E7]',
              ]"
              @click="activeTab = 'bans'; loadSecurityData()"
            >
              <ShieldBan class="h-3.5 w-3.5" />
              <span>Banned IPs ({{ bans.length + jailed.length }})</span>
            </button>
          </div>
        </div>

        <div v-if="activeTab === 'logs'" class="flex flex-wrap items-center gap-2">
          <span
            :class="[
              'rounded-[4px] border px-2 py-0.5 font-mono text-[10.5px]',
              connected
                ? 'border-[#22C55E]/30 bg-[#22C55E]/10 text-[#4ADE80]'
                : 'border-[#7F1D1D] bg-[#450A0A]/40 text-[#FCA5A5]',
            ]"
          >
            {{ connected ? "Live SSE" : "Reconnecting" }}
          </span>
          <label class="inline-flex items-center gap-1.5 font-mono text-[11px] text-[#A1A1AA] cursor-pointer">
            <input v-model="autoScroll" type="checkbox" class="accent-[#F97316]" />
            <span>Auto-scroll</span>
          </label>
          <button
            type="button"
            class="cs-btn cs-btn-ghost h-7 px-2.5 text-[11px]"
            @click="copyVisibleLogs"
          >
            <Check v-if="copiedLogs" class="h-3.5 w-3.5 text-[#4ADE80]" />
            <Copy v-else class="h-3.5 w-3.5" />
            <span>{{ copiedLogs ? "Disalin" : "Copy" }}</span>
          </button>
          <button
            type="button"
            class="cs-btn cs-btn-ghost h-7 px-2.5 text-[11px]"
            @click="clearConsoleLogs"
          >
            <Trash2 class="h-3.5 w-3.5" />
            <span>Clear</span>
          </button>
        </div>
      </div>

      <!-- TAB 1: CONSOLE LOGS -->
      <template v-if="activeTab === 'logs'">
        <div class="flex flex-wrap items-center gap-2 border-b border-[#1E1E22] bg-[#0E0E11] px-4 py-2.5">
          <div class="relative w-full sm:w-auto sm:flex-1 sm:min-w-[200px]">
            <Search class="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-[#71717A]" />
            <input
              v-model="searchQuery"
              type="text"
              placeholder="Filter komponen atau pesan log..."
              class="h-7 w-full rounded-[5px] border border-[#27272A] bg-[#09090B] pl-8 pr-2.5 font-mono text-[11.5px] text-[#FAFAFA] focus:border-[#F97316] focus:outline-none"
            />
          </div>
          <div class="flex flex-wrap items-center gap-1 font-mono text-[10.5px]">
            <button
              v-for="lvl in ['ALL', 'INFO', 'WARN', 'ERROR', 'DEBUG']"
              :key="lvl"
              type="button"
              :class="[
                'rounded-[4px] border px-2 py-1 cursor-pointer',
                levelFilter === lvl
                  ? 'border-[#F97316] bg-[#F97316]/15 text-[#FDBA74] font-semibold'
                  : 'border-[#27272A] bg-[#09090B] text-[#71717A] hover:text-[#E4E4E7]',
              ]"
              @click="levelFilter = lvl"
            >
              {{ lvl }}
            </button>
          </div>
        </div>

        <div
          ref="logBoxRef"
          class="h-[calc(100vh-270px)] min-h-[380px] overflow-y-auto bg-[#09090B] p-3 font-mono text-[11.5px]"
        >
          <p v-if="filteredLines.length === 0" class="py-8 text-center text-[#52525B]">
            Belum ada log untuk filter saat ini.
          </p>
          <div
            v-for="(line, idx) in filteredLines"
            :key="line.id || idx"
            class="flex flex-wrap sm:flex-nowrap items-start gap-x-2 gap-y-0.5 sm:gap-2.5 rounded-[4px] px-1.5 py-1 sm:py-0.5 hover:bg-[#141418]"
          >
            <span class="w-6 sm:w-8 shrink-0 select-none text-right text-[#52525B] tabular-nums">{{ idx + 1 }}</span>
            <span class="shrink-0 text-[#52525B] tabular-nums">{{ line.timestamp.slice(11, 19) }}</span>
            <span :class="['w-12 shrink-0 font-semibold', levelClass(line.level)]">[{{ line.level }}]</span>
            <span class="shrink-0 text-[#A1A1AA]">[{{ line.component }}]</span>
            <span class="w-full sm:w-auto break-words sm:break-all text-[#E4E4E7]">{{ line.message }}</span>
          </div>
        </div>
      </template>

      <!-- TAB 2: BANNED IPS & JAIL -->
      <div v-else class="p-4 space-y-5">
        <form class="flex flex-wrap items-end gap-2.5" @submit.prevent="addManualBan">
          <label class="w-full sm:w-44 space-y-1">
            <span class="font-mono text-[11px] text-[#71717A]">IP Address</span>
            <input
              v-model="banForm.ip"
              type="text"
              placeholder="203.0.113.9"
              class="h-8 w-full rounded-[6px] border border-[#27272A] bg-[#0B0B0E] px-2.5 font-mono text-[12px] text-[#FAFAFA] focus:border-[#F97316] focus:outline-none"
            />
          </label>
          <label class="w-full sm:w-52 space-y-1">
            <span class="font-mono text-[11px] text-[#71717A]">Alasan</span>
            <input
              v-model="banForm.reason"
              type="text"
              placeholder="manual"
              class="h-8 w-full rounded-[6px] border border-[#27272A] bg-[#0B0B0E] px-2.5 font-mono text-[12px] text-[#FAFAFA] focus:border-[#F97316] focus:outline-none"
            />
          </label>
          <label class="w-full sm:w-36 space-y-1">
            <span class="font-mono text-[11px] text-[#71717A]">Durasi (menit, 0=∞)</span>
            <input
              v-model="banForm.durationMinutes"
              type="number"
              min="0"
              class="h-8 w-full rounded-[6px] border border-[#27272A] bg-[#0B0B0E] px-2.5 font-mono text-[12px] text-[#FAFAFA] focus:border-[#F97316] focus:outline-none"
            />
          </label>
          <button
            type="submit"
            :disabled="banBusy === 'add' || !banForm.ip.trim()"
            class="inline-flex h-8 items-center gap-1.5 rounded-[6px] bg-[#EF4444]/20 border border-[#7F1D1D] px-3 text-[12px] font-semibold text-[#FCA5A5] hover:bg-[#EF4444]/30 disabled:opacity-50 cursor-pointer"
          >
            <Ban class="h-3.5 w-3.5" />
            <span>Ban IP</span>
          </button>
          <button
            type="button"
            class="cs-btn cs-btn-ghost h-8 px-2.5 text-[11.5px]"
            :disabled="loadingBans"
            @click="loadSecurityData"
          >
            <RefreshCw :class="['h-3.5 w-3.5', loadingBans ? 'animate-spin' : '']" />
          </button>
        </form>

        <div
          v-if="banError"
          class="rounded-[6px] border border-[#7F1D1D] bg-[#450A0A]/40 px-3 py-2 text-[12px] text-[#FCA5A5]"
        >
          {{ banError }}
        </div>

        <div class="overflow-x-auto rounded-[6px] border border-[#1E1E22] bg-[#0B0B0E]">
          <table class="w-full text-left font-mono text-[11.5px]">
            <thead>
              <tr class="border-b border-[#1E1E22] text-[#71717A]">
                <th class="px-3 py-2 font-medium">IP</th>
                <th class="px-3 py-2 font-medium">Sumber</th>
                <th class="px-3 py-2 font-medium">Alasan</th>
                <th class="px-3 py-2 font-medium">Status</th>
                <th class="px-3 py-2 text-right font-medium">Aksi</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="b in bans" :key="`ban:${b.ip}`" class="border-b border-[#1E1E22]/60 text-[#E4E4E7]">
                <td class="px-3 py-2">{{ b.ip }}</td>
                <td class="px-3 py-2">
                  <span class="rounded bg-[#EF4444]/15 px-1.5 py-0.5 text-[10px] text-[#FCA5A5]">manual</span>
                </td>
                <td class="px-3 py-2 text-[#A1A1AA]">{{ b.reason || "—" }}</td>
                <td class="px-3 py-2 text-[#71717A]">{{ b.expiresAt ? b.expiresAt.slice(0, 19).replace("T", " ") : "permanen" }}</td>
                <td class="px-3 py-2 text-right">
                  <button
                    type="button"
                    class="cs-btn cs-btn-ghost h-6 px-2 text-[10.5px]"
                    :disabled="banBusy === b.ip"
                    @click="unbanIP(b.ip, false)"
                  >
                    Unban
                  </button>
                </td>
              </tr>
              <tr v-for="j in jailed" :key="`jail:${j.ip}`" class="border-b border-[#1E1E22]/60 text-[#E4E4E7]">
                <td class="px-3 py-2">{{ j.ip }}</td>
                <td class="px-3 py-2">
                  <span class="rounded bg-[#F59E0B]/15 px-1.5 py-0.5 text-[10px] text-[#FBBF24]">auto-jail ({{ j.attempts }}x)</span>
                </td>
                <td class="px-3 py-2 text-[#A1A1AA]">{{ j.reason || "Rate limit" }}</td>
                <td class="px-3 py-2 text-[#71717A]">{{ j.remainingSec }}s tersisa</td>
                <td class="px-3 py-2 text-right">
                  <button
                    type="button"
                    class="cs-btn cs-btn-ghost h-6 px-2 text-[10.5px]"
                    :disabled="banBusy === j.ip"
                    @click="unbanIP(j.ip, true)"
                  >
                    Unjail
                  </button>
                </td>
              </tr>
              <tr v-if="bans.length === 0 && jailed.length === 0">
                <td colspan="5" class="px-3 py-6 text-center text-[#52525B]">
                  Tidak ada IP yang sedang diblokir.
                </td>
              </tr>
            </tbody>
          </table>
        </div>

        <div v-if="securityEvents.length > 0" class="space-y-2">
          <h4 class="font-mono text-[11px] uppercase tracking-wider text-[#71717A]">
            Security Audit Events Terbaru
          </h4>
          <div class="max-h-48 overflow-y-auto rounded-[6px] border border-[#1E1E22] bg-[#0B0B0E] p-2.5 font-mono text-[11px] space-y-1">
            <div v-for="(ev, idx) in securityEvents" :key="ev.id || idx" class="flex items-center justify-between gap-2 text-[#A1A1AA]">
              <span class="truncate">
                <span class="text-[#71717A]">{{ ev.createdAt?.slice(0, 19).replace("T", " ") }}</span>
                · <span class="text-[#FAFAFA]">{{ ev.type }}</span> ({{ ev.ip }}) {{ ev.detail }}
              </span>
              <span class="shrink-0 text-[10px] text-[#71717A]">{{ ev.severity }}</span>
            </div>
          </div>
        </div>
      </div>
    </section>
  </div>
</template>
