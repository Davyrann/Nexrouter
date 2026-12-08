<script setup lang="ts">
import { onMounted, ref } from "vue";
import { apiFetch, type GatewaySettings } from "@/lib/api";
import { useLiveTopics } from "@/lib/liveSync";
import GatewayEndpointSection from "@/components/endpoint/GatewayEndpointSection.vue";
import NetworkRoutingSection from "@/components/endpoint/NetworkRoutingSection.vue";
import ApiKeysSection from "@/components/endpoint/ApiKeysSection.vue";

const settings = ref<GatewaySettings | null>(null);
const settingsLoading = ref(true);
const settingsError = ref<string | null>(null);
const savingRequireKey = ref(false);

async function refreshSettings(silent: boolean) {
  if (!silent) {
    settingsLoading.value = true;
    settingsError.value = null;
  }
  try {
    const res = await apiFetch<{ settings: GatewaySettings }>("/api/settings");
    settings.value = res.settings;
    settingsError.value = null;
  } catch (err) {
    if (!silent) {
      settingsError.value = err instanceof Error ? err.message : "Gagal memuat pengaturan gateway";
    }
  } finally {
    if (!silent) {
      settingsLoading.value = false;
    }
  }
}

async function loadSettings() {
  await refreshSettings(false);
}

async function handleToggleRequireApiKey(nextValue: boolean) {
  savingRequireKey.value = true;
  settingsError.value = null;
  try {
    const res = await apiFetch<{ settings: GatewaySettings }>("/api/settings", {
      method: "PATCH",
      body: JSON.stringify({
        requireApiKey: nextValue,
        _reason: "endpoint.require_api_key",
      }),
    });
    settings.value = res.settings;
  } catch (err) {
    settingsError.value = err instanceof Error ? err.message : "Gagal mengubah Require API Key";
  } finally {
    savingRequireKey.value = false;
  }
}

onMounted(() => refreshSettings(false));
useLiveTopics(["settings", "reconnect"], () => {
  void refreshSettings(true);
});
</script>

<template>
  <div class="mx-auto w-full max-w-6xl space-y-5">
    <div
      v-if="settingsError"
      class="flex items-center justify-between gap-3 rounded-[8px] border border-[#7F1D1D] bg-[#450A0A]/40 px-4 py-3 text-[13px] text-[#FCA5A5]"
    >
      <span>{{ settingsError }}</span>
      <button type="button" class="cs-btn cs-btn-ghost h-8 px-3 text-[12px]" @click="loadSettings">
        Muat ulang
      </button>
    </div>

    <div v-if="settingsLoading" class="font-mono text-[12px] text-[#71717A]">
      Memuat konfigurasi gateway...
    </div>

    <GatewayEndpointSection :settings="settings" />

    <NetworkRoutingSection
      :settings="settings"
      :saving-require-key="savingRequireKey"
      @toggle-require-api-key="handleToggleRequireApiKey"
    />

    <ApiKeysSection />
  </div>
</template>
