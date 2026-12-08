<script setup lang="ts">
import { computed, inject, type Ref } from "vue";
import { useRoute } from "vue-router";
import { RefreshCw, Server } from "@lucide/vue";
import { NAV_ITEMS } from "@/data/navigation";

interface InjectedHealth {
  loading: Ref<boolean>;
  online: Ref<boolean | null>;
  payload: Ref<Record<string, unknown> | null>;
  error: Ref<string | null>;
  refresh: () => Promise<void>;
}

const route = useRoute();
const gatewayHealth = inject<InjectedHealth>("gatewayHealth");

const currentItem = computed(
  () => NAV_ITEMS.find((item) => item.path === route.path) ?? NAV_ITEMS[0],
);
</script>

<template>
  <div class="mx-auto w-full max-w-6xl space-y-5">
    <!-- Console Module Frame -->
    <section class="rounded-[8px] border border-[#27272A] bg-[#111114] p-5 sm:p-6 space-y-4">
      <div class="flex flex-wrap items-center justify-between gap-4">
        <div class="flex items-center gap-3.5">
          <div class="flex h-10 w-10 shrink-0 items-center justify-center rounded-[6px] border border-[#27272A] bg-[#18181B] text-[#F4F4F5]">
            <component :is="currentItem.icon" class="h-4 w-4" />
          </div>
          <div>
            <h2 class="font-display text-[20px] font-semibold leading-tight text-[#FAFAFA]">
              {{ currentItem.label }}
            </h2>
            <p class="font-mono text-[12px] text-[#71717A]">
              module://{{ currentItem.group.toLowerCase() }}/{{ currentItem.id }}
            </p>
          </div>
        </div>

        <span class="inline-flex h-7 items-center gap-1.5 rounded-[5px] border border-[#27272A] bg-[#18181B] px-2.5 font-mono text-[11px] text-[#A1A1AA]">
          <span class="h-1.5 w-1.5 rounded-full bg-[#F59E0B]" />
          <span>placeholder</span>
        </span>
      </div>

      <p class="max-w-2xl text-[14px] leading-[1.6] text-[#A1A1AA]">
        {{ currentItem.description }}
      </p>

      <div class="rounded-[6px] border border-dashed border-[#27272A] bg-[#09090B] p-4 font-mono text-[12px] text-[#71717A]">
        Antarmuka untuk modul <strong class="text-[#F4F4F5]">{{ currentItem.label }}</strong> disiapkan sebagai kerangka console sebelum dihubungkan ke endpoint backend di bawah.
      </div>
    </section>

    <!-- Two-Column Console Diagnostics -->
    <section class="grid gap-5 lg:grid-cols-12">
      <div class="lg:col-span-7 rounded-[8px] border border-[#27272A] bg-[#111114] p-5 space-y-3.5">
        <h3 class="font-mono text-[12px] font-semibold text-[#D4D4D8]">
          &gt; endpoints.contract
        </h3>
        <ul class="divide-y divide-[#1E1E22] rounded-[6px] border border-[#27272A] bg-[#09090B]">
          <li
            v-for="ep in currentItem.endpoints"
            :key="ep"
            class="flex min-h-10 items-center px-3.5 py-2 text-[12px] font-mono text-[#D4D4D8]"
          >
            {{ ep }}
          </li>
        </ul>
      </div>

      <div
        v-if="gatewayHealth"
        class="lg:col-span-5 rounded-[8px] border border-[#27272A] bg-[#111114] p-5 flex flex-col justify-between gap-4"
      >
        <div class="space-y-3">
          <div class="flex items-center justify-between gap-2">
            <div class="flex items-center gap-2 font-mono text-[12px] font-semibold text-[#D4D4D8]">
              <Server class="h-3.5 w-3.5 text-[#71717A]" />
              <span>gateway.health</span>
            </div>
            <button
              type="button"
              class="cs-btn cs-btn-ghost h-8 px-2.5 text-[12px]"
              :disabled="gatewayHealth.loading.value"
              @click="gatewayHealth.refresh"
            >
              <RefreshCw :class="['h-3.5 w-3.5', gatewayHealth.loading.value ? 'animate-spin' : '']" />
              <span>Probe</span>
            </button>
          </div>

          <div class="rounded-[6px] border border-[#27272A] bg-[#09090B] p-3 text-[12px] font-mono leading-[1.5]">
            <div class="text-[11px] text-[#71717A] mb-1.5">GET /api/health</div>
            <div v-if="gatewayHealth.loading.value" class="text-[#71717A]">
              Memeriksa koneksi ke server gateway...
            </div>
            <div v-else-if="gatewayHealth.error.value" class="text-[#FCA5A5]">
              Gagal terhubung ({{ gatewayHealth.error.value }}). Pastikan backend Go berjalan di port 20128.
            </div>
            <div v-else class="text-[#D4D4D8] break-all">
              {{ JSON.stringify(gatewayHealth.payload.value) }}
            </div>
          </div>
        </div>

        <p class="font-mono text-[11px] text-[#71717A]">
          live response from local backend
        </p>
      </div>
    </section>
  </div>
</template>
