<script setup lang="ts">
import { computed, onMounted, provide, ref, watch } from "vue";
import { useRoute } from "vue-router";
import { Menu } from "@lucide/vue";
import AppSidebar from "@/components/AppSidebar.vue";
import NexrouterLogo from "@/components/NexrouterLogo.vue";
import { NAV_ITEMS } from "@/data/navigation";
import { useLiveSyncHost } from "@/lib/liveSync";

export interface GatewayHealthState {
  loading: boolean;
  online: boolean | null;
  payload: Record<string, unknown> | null;
  error: string | null;
  refresh: () => Promise<void>;
}

const route = useRoute();
const mobileOpen = ref(false);
const collapsed = ref(false);

const healthLoading = ref(true);
const backendOnline = ref<boolean | null>(null);
const healthPayload = ref<Record<string, unknown> | null>(null);
const healthError = ref<string | null>(null);

const { status: liveStatus, health: sseHealth } = useLiveSyncHost();

watch(sseHealth, (next) => {
  if (!next) return;
  healthPayload.value = next;
  backendOnline.value = true;
  healthLoading.value = false;
  healthError.value = null;
});

watch(liveStatus, (st) => {
  if (st === "live") {
    backendOnline.value = true;
    healthLoading.value = false;
  } else if (st === "offline") {
    backendOnline.value = false;
  }
});

const activeNav = computed(
  () =>
    NAV_ITEMS.find(
      (item) => route.path === item.path || route.path.startsWith(`${item.path}/`),
    ) ?? NAV_ITEMS[0],
);

async function probeHealth() {
  healthLoading.value = true;
  healthError.value = null;
  try {
    const res = await fetch("/api/health");
    if (!res.ok) {
      throw new Error(`HTTP ${res.status}`);
    }
    healthPayload.value = (await res.json()) as Record<string, unknown>;
    backendOnline.value = true;
  } catch (err) {
    backendOnline.value = false;
    healthPayload.value = null;
    healthError.value = err instanceof Error ? err.message : "Tidak dapat menghubungi gateway";
  } finally {
    healthLoading.value = false;
  }
}

provide("gatewayHealth", {
  loading: healthLoading,
  online: backendOnline,
  payload: healthPayload,
  error: healthError,
  refresh: probeHealth,
});

onMounted(probeHealth);
</script>

<template>
  <div class="min-h-screen bg-[#09090B] text-[#F4F4F5] overflow-x-clip">
    <AppSidebar
      v-model:mobile-open="mobileOpen"
      v-model:collapsed="collapsed"
      :backend-online="backendOnline"
    />

    <div
      :class="[
        'flex min-h-screen min-w-0 flex-col transition-[padding] duration-200 ease-[cubic-bezier(0.32,0.72,0,1)] pb-safe pr-safe',
        collapsed ? 'lg:pl-[76px]' : 'lg:pl-[264px]',
      ]"
    >
      <!-- Console Topbar -->
      <header
        class="sticky top-0 z-30 flex h-[60px] items-center justify-between gap-4 border-b border-[#1E1E22] bg-[#09090B]/90 px-4 backdrop-blur-md sm:px-7 pt-safe"
      >
        <div class="flex items-center gap-3 min-w-0">
          <button
            type="button"
            class="inline-flex h-10 w-10 shrink-0 items-center justify-center rounded-[6px] border border-[#27272A] bg-[#111114] text-[#F4F4F5] hover:bg-[#18181B] focus:outline-none focus-visible:ring-2 focus-visible:ring-[#71717A] lg:hidden cursor-pointer transition-colors duration-150"
            aria-label="Buka menu navigasi"
            @click="mobileOpen = true"
          >
            <Menu class="h-4 w-4" />
          </button>

          <NexrouterLogo :size="28" class="lg:hidden" />

          <div class="flex items-baseline gap-2.5 min-w-0">
            <span class="hidden sm:inline font-mono text-[12px] text-[#71717A] shrink-0">
              ~/{{ activeNav.group.toLowerCase() }}/
            </span>
            <h1 class="font-display truncate text-[16px] font-semibold leading-tight tracking-tight text-[#FAFAFA]">
              {{ activeNav.label }}
            </h1>
          </div>
        </div>

        <div class="flex items-center gap-2.5">
          <span
            class="inline-flex h-7 items-center gap-2 rounded-[6px] border border-[#27272A] bg-[#111114] px-2.5 font-mono text-[11px] font-medium text-[#D4D4D8]"
          >
            <span
              :class="[
                'h-1.5 w-1.5 rounded-full',
                liveStatus === 'live'
                  ? 'bg-[#22C55E]'
                  : liveStatus === 'reconnecting'
                    ? 'bg-[#F59E0B] animate-pulse'
                    : backendOnline === false || liveStatus === 'offline'
                      ? 'bg-[#EF4444]'
                      : 'bg-[#71717A]',
              ]"
            />
            <span class="hidden sm:inline">
              {{
                liveStatus === "live"
                  ? "gateway:live"
                  : liveStatus === "reconnecting"
                    ? "gateway:sync"
                    : backendOnline === false || liveStatus === "offline"
                      ? "gateway:offline"
                      : "gateway:init"
              }}
            </span>
            <span class="sm:hidden">{{ liveStatus === "live" ? "live" : "api" }}</span>
          </span>
        </div>
      </header>

      <main class="flex-1 min-w-0 p-4 sm:p-7">
        <RouterView />
      </main>
    </div>
  </div>
</template>
