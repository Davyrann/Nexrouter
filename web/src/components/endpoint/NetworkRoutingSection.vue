<script setup lang="ts">
import { computed, inject, onMounted, ref, type Ref } from "vue";
import { Check, Cloud, Copy, Globe, Laptop, Radio } from "@lucide/vue";
import type { GatewaySettings } from "@/lib/api";
import AppModal from "@/components/AppModal.vue";

interface InjectedHealth {
  loading: Ref<boolean>;
  online: Ref<boolean | null>;
  payload: Ref<Record<string, unknown> | null>;
  error: Ref<string | null>;
  refresh: () => Promise<void>;
}

const props = defineProps<{
  settings: GatewaySettings | null;
  savingRequireKey: boolean;
}>();

const emit = defineEmits<{
  toggleRequireApiKey: [value: boolean];
}>();

const gatewayHealth = inject<InjectedHealth>("gatewayHealth");

const copiedId = ref<string | null>(null);
const allowDashboardOverTunnel = ref(false);
const activeGuide = ref<"cloudflare" | "tailscale" | null>(null);

const origin = computed(() => {
  if (typeof window === "undefined") return "http://127.0.0.1:20128";
  return window.location.origin;
});

const localEndpointUrl = computed(() => `${origin.value}/v1`);

const guideDetails = computed(() => {
  if (activeGuide.value === "cloudflare") {
    return {
      title: "Cloudflare Tunnel",
      description:
        "Ekspos Nexrouter ke internet publik secara aman lewat TLS Cloudflare tanpa membuka port router.",
      command: "cloudflared tunnel --url http://127.0.0.1:20128",
      note: "Daemon tunnel otomatis di backend Go belum aktif. Jalankan perintah di atas melalui terminal untuk sementara.",
    };
  }
  return {
    title: "Tailscale Mesh",
    description:
      "Bagikan endpoint Nexrouter melalui Tailscale Funnel atau jaringan tailnet privat Anda.",
    command: "tailscale funnel 20128",
    note: "Integrasi status Tailscale otomatis di backend Go belum aktif. Jalankan perintah di atas melalui terminal Tailscale CLI.",
  };
});

async function copyText(text: string, id: string) {
  try {
    await navigator.clipboard.writeText(text);
    copiedId.value = id;
    setTimeout(() => {
      if (copiedId.value === id) copiedId.value = null;
    }, 1800);
  } catch {
    // Clipboard unavailable
  }
}

onMounted(() => {
  allowDashboardOverTunnel.value = localStorage.getItem("nexrouter.allowDashboardOverTunnel") === "true";
});

function toggleDashboardOverTunnel() {
  allowDashboardOverTunnel.value = !allowDashboardOverTunnel.value;
  localStorage.setItem("nexrouter.allowDashboardOverTunnel", String(allowDashboardOverTunnel.value));
}
</script>

<template>
  <section id="network-routing" class="rounded-[8px] border border-[#27272A] bg-[#111114] p-4 sm:p-5 space-y-4">
    <div class="flex items-center justify-between gap-3">
      <div class="flex items-center gap-2.5">
        <Radio class="h-4 w-4 text-[#A1A1AA] shrink-0" />
        <h2 class="font-mono text-[12px] font-semibold uppercase tracking-[0.06em] text-[#FAFAFA]">
          network.routing
        </h2>
      </div>
      <span class="text-[11px] font-mono text-[#71717A]">3 interfaces</span>
    </div>

    <div class="space-y-2">
      <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-3 rounded-[6px] border border-[#27272A] bg-[#09090B] px-4 py-3">
        <div class="flex items-center gap-3.5 min-w-0">
          <div class="flex h-8 w-8 shrink-0 items-center justify-center rounded-[6px] border border-[#27272A] bg-[#18181B] text-[#D4D4D8]">
            <Laptop class="h-4 w-4" />
          </div>
          <div class="min-w-0 space-y-0.5">
            <div class="flex flex-wrap items-center gap-2">
              <span class="text-[13px] font-semibold text-[#FAFAFA]">Local Host</span>
              <span
                class="inline-flex h-5 items-center gap-1.5 rounded-[4px] border border-[#27272A] bg-[#18181B] px-1.5 text-[10px] font-mono font-medium uppercase text-[#D4D4D8]"
              >
                <span
                  :class="[
                    'h-1.5 w-1.5 rounded-full',
                    gatewayHealth?.online.value === false ? 'bg-[#EF4444]' : 'bg-[#22C55E]',
                  ]"
                />
                <span>{{ gatewayHealth?.online.value === false ? "Offline" : "Active" }}</span>
              </span>
            </div>
            <div class="truncate text-[12px] font-mono text-[#71717A]">
              {{ localEndpointUrl }}
            </div>
          </div>
        </div>

        <button
          type="button"
          class="cs-btn cs-btn-ghost h-8 shrink-0 px-3 text-[12px]"
          @click="copyText(localEndpointUrl, 'local-url')"
        >
          <Check v-if="copiedId === 'local-url'" class="h-3.5 w-3.5 text-[#22C55E]" />
          <Copy v-else class="h-3.5 w-3.5 text-[#A1A1AA]" />
          <span>{{ copiedId === "local-url" ? "Copied" : "Copy URL" }}</span>
        </button>
      </div>

      <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-3 rounded-[6px] border border-[#27272A] bg-[#09090B] px-4 py-3">
        <div class="flex items-center gap-3.5 min-w-0">
          <div class="flex h-8 w-8 shrink-0 items-center justify-center rounded-[6px] border border-[#27272A] bg-[#18181B] text-[#D4D4D8]">
            <Cloud class="h-4 w-4" />
          </div>
          <div class="min-w-0 space-y-0.5">
            <div class="flex flex-wrap items-center gap-2">
              <span class="text-[13px] font-semibold text-[#FAFAFA]">Cloudflare Tunnel</span>
              <span class="inline-flex h-5 items-center rounded-[4px] border border-[#27272A] bg-[#18181B] px-1.5 text-[10px] font-mono font-medium uppercase text-[#A1A1AA]">
                Manual CLI
              </span>
            </div>
            <div class="text-[12px] text-[#71717A]">
              Public internet access without open ports
            </div>
          </div>
        </div>

        <button
          type="button"
          class="cs-btn cs-btn-ghost h-8 shrink-0 px-3 text-[12px]"
          @click="activeGuide = 'cloudflare'"
        >
          <Cloud class="h-3.5 w-3.5 text-[#A1A1AA]" />
          <span>CLI Guide</span>
        </button>
      </div>

      <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-3 rounded-[6px] border border-[#27272A] bg-[#09090B] px-4 py-3">
        <div class="flex items-center gap-3.5 min-w-0">
          <div class="flex h-8 w-8 shrink-0 items-center justify-center rounded-[6px] border border-[#27272A] bg-[#18181B] text-[#D4D4D8]">
            <Globe class="h-4 w-4" />
          </div>
          <div class="min-w-0 space-y-0.5">
            <div class="flex flex-wrap items-center gap-2">
              <span class="text-[13px] font-semibold text-[#FAFAFA]">Tailscale Mesh</span>
              <span class="inline-flex h-5 items-center rounded-[4px] border border-[#27272A] bg-[#18181B] px-1.5 text-[10px] font-mono font-medium uppercase text-[#A1A1AA]">
                Manual CLI
              </span>
              <span class="inline-flex h-5 items-center rounded-[4px] border border-[#27272A] bg-[#18181B] px-1.5 text-[10px] font-mono font-medium text-[#D4D4D8]">
                :20128
              </span>
            </div>
            <div class="text-[12px] font-mono text-[#71717A]">
              Funnel https://...ts.net -&gt; 127.0.0.1:20128
            </div>
          </div>
        </div>

        <button
          type="button"
          class="cs-btn cs-btn-ghost h-8 shrink-0 px-3 text-[12px]"
          @click="activeGuide = 'tailscale'"
        >
          <Globe class="h-3.5 w-3.5 text-[#A1A1AA]" />
          <span>CLI Guide</span>
        </button>
      </div>
    </div>

    <div class="flex flex-col md:flex-row md:items-center justify-between gap-4 border-t border-[#1E1E22] pt-4">
      <div class="flex items-center gap-3">
        <button
          type="button"
          role="switch"
          aria-label="Require API Key Authentication"
          :aria-checked="Boolean(settings?.requireApiKey)"
          :disabled="!settings || savingRequireKey"
          :class="[
            'relative inline-flex h-5 w-9 shrink-0 items-center rounded-full ring-1 ring-inset transition-colors duration-150 focus:outline-none focus-visible:ring-2 focus-visible:ring-[#71717A] cursor-pointer disabled:opacity-50',
            settings?.requireApiKey
              ? 'ring-[#F4F4F5] bg-[#F4F4F5]'
              : 'ring-[#3F3F46] bg-[#18181B]',
          ]"
          @click="settings && emit('toggleRequireApiKey', !settings.requireApiKey)"
        >
          <span
            :class="[
              'inline-block h-3.5 w-3.5 rounded-full transition-transform duration-150',
              settings?.requireApiKey ? 'translate-x-[18px] bg-[#09090B]' : 'translate-x-[3px] bg-[#71717A]',
            ]"
          />
        </button>
        <div class="min-w-0">
          <div class="text-[13px] font-medium text-[#FAFAFA]">
            Require API Key Authentication
          </div>
          <div class="font-mono text-[11px] text-[#71717A]">
            {{
              settings?.requireApiKey
                ? "enabled: rejects unauthenticated requests with 401"
                : "disabled: unauthenticated requests currently allowed"
            }}
          </div>
        </div>
      </div>

      <div class="flex items-center gap-3 md:border-l md:border-[#1E1E22] md:pl-5">
        <button
          type="button"
          role="switch"
          aria-label="Allow Dashboard over Tunnel"
          :aria-checked="allowDashboardOverTunnel"
          :class="[
            'relative inline-flex h-5 w-9 shrink-0 items-center rounded-full ring-1 ring-inset transition-colors duration-150 focus:outline-none focus-visible:ring-2 focus-visible:ring-[#71717A] cursor-pointer',
            allowDashboardOverTunnel
              ? 'ring-[#F4F4F5] bg-[#F4F4F5]'
              : 'ring-[#3F3F46] bg-[#18181B]',
          ]"
          @click="toggleDashboardOverTunnel"
        >
          <span
            :class="[
              'inline-block h-3.5 w-3.5 rounded-full transition-transform duration-150',
              allowDashboardOverTunnel ? 'translate-x-[18px] bg-[#09090B]' : 'translate-x-[3px] bg-[#71717A]',
            ]"
          />
        </button>
        <div class="min-w-0">
          <div class="text-[13px] font-medium text-[#FAFAFA]">
            Allow Dashboard over Tunnel
          </div>
          <div class="font-mono text-[11px] text-[#71717A]">
            expose web console via tunnel url
          </div>
        </div>
      </div>
    </div>

    <!-- CLI Setup Modal -->
    <AppModal
      :open="activeGuide !== null"
      :title="guideDetails.title"
      :subtitle="guideDetails.description"
      size="md"
      @close="activeGuide = null"
    >
      <template #icon>
        <div class="flex h-9 w-9 shrink-0 items-center justify-center rounded-[6px] border border-[#27272A] bg-[#18181B] text-[#FAFAFA]">
          <Cloud v-if="activeGuide === 'cloudflare'" class="h-4 w-4" />
          <Globe v-else class="h-4 w-4" />
        </div>
      </template>

      <div class="space-y-3">
        <div class="flex items-center gap-2 rounded-[6px] border border-[#27272A] bg-[#09090B] p-3">
          <code class="flex-1 min-w-0 break-all text-[12px] text-[#F4F4F5]">
            {{ guideDetails.command }}
          </code>
          <button
            type="button"
            class="cs-btn cs-btn-ghost h-8 px-2.5 text-[12px] shrink-0"
            @click="copyText(guideDetails.command, 'guide-cmd')"
          >
            <Check v-if="copiedId === 'guide-cmd'" class="h-3.5 w-3.5 text-[#22C55E]" />
            <Copy v-else class="h-3.5 w-3.5" />
            <span>{{ copiedId === "guide-cmd" ? "Copied" : "Copy" }}</span>
          </button>
        </div>

        <p class="text-[12px] text-[#A1A1AA]">
          {{ guideDetails.note }}
        </p>
      </div>

      <template #footer>
        <button
          type="button"
          class="cs-btn cs-btn-primary h-9 w-full text-[13px]"
          @click="activeGuide = null"
        >
          Tutup
        </button>
      </template>
    </AppModal>
  </section>
</template>
