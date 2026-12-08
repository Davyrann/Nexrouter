<script setup lang="ts">
import { onBeforeUnmount, ref, watch } from "vue";
import { Check, ExternalLink, Loader2 } from "@lucide/vue";
import AppModal from "@/components/AppModal.vue";
import OAuthRiskNotice from "@/components/provider/OAuthRiskNotice.vue";
import { apiFetch } from "@/lib/api";

const props = defineProps<{
  open: boolean;
}>();

const emit = defineEmits<{
  close: [];
  success: [];
}>();

const tab = ref<"oauth" | "auto" | "apikey">("oauth");
const busy = ref(false);
const error = ref("");
const autoDone = ref(false);

// OAuth loopback state
const authUrl = ref("");
const stateVal = ref("");
const polling = ref(false);
const pasteUrl = ref("");

// API key form
const apiKey = ref("");
const keyName = ref("Xiaomi MiMo");
const baseUrl = ref("https://api.xiaomimimo.com/v1");

let pollTimer: number | null = null;
let pollGen = 0;

watch(
  () => props.open,
  (isOpen) => {
    cleanup();
    if (!isOpen) return;
    tab.value = "oauth";
    busy.value = false;
    error.value = "";
    autoDone.value = false;
    authUrl.value = "";
    stateVal.value = "";
    pasteUrl.value = "";
    apiKey.value = "";
    keyName.value = "Xiaomi MiMo";
    baseUrl.value = "https://api.xiaomimimo.com/v1";
  },
);

onBeforeUnmount(cleanup);

function cleanup() {
  pollGen++;
  if (pollTimer !== null) {
    window.clearTimeout(pollTimer);
    pollTimer = null;
  }
  polling.value = false;
  if (authUrl.value) {
    void apiFetch("/api/oauth/xiaomi-mimo/stop-proxy", { method: "POST", body: JSON.stringify({}) }).catch(() => {});
  }
}

function openExternal(url: string) {
  if (url) window.open(url, "_blank", "noopener,noreferrer");
}

async function startBrowserOAuth() {
  busy.value = true;
  error.value = "";
  try {
    const res = await apiFetch<{ authUrl: string; state: string }>("/api/oauth/xiaomi-mimo/start-proxy", {
      method: "POST",
      body: JSON.stringify({}),
    });
    authUrl.value = res.authUrl;
    stateVal.value = res.state;
    polling.value = true;

    const gen = ++pollGen;
    const tick = async () => {
      if (gen !== pollGen || !props.open) return;
      try {
        const st = await apiFetch<{ completed: boolean; success?: boolean; error?: string }>(
          `/api/oauth/xiaomi-mimo/poll-proxy?state=${encodeURIComponent(stateVal.value)}`,
        );
        if (gen !== pollGen) return;
        if (st.completed) {
          polling.value = false;
          if (st.success) {
            emit("success");
            emit("close");
          } else {
            error.value = st.error || "Xiaomi MiMo OAuth failed";
          }
          return;
        }
        pollTimer = window.setTimeout(() => void tick(), 2000);
      } catch {
        if (gen === pollGen) {
          pollTimer = window.setTimeout(() => void tick(), 2500);
        }
      }
    };
    pollTimer = window.setTimeout(() => void tick(), 2000);
    openExternal(res.authUrl);
  } catch (err) {
    error.value = err instanceof Error ? err.message : "Failed to start Xiaomi MiMo OAuth";
  } finally {
    busy.value = false;
  }
}

async function submitPasteUrl() {
  if (!pasteUrl.value.trim() || !stateVal.value || busy.value) return;
  busy.value = true;
  error.value = "";
  try {
    await apiFetch("/api/oauth/xiaomi-mimo/paste-callback", {
      method: "POST",
      body: JSON.stringify({
        state: stateVal.value,
        url: pasteUrl.value.trim(),
      }),
    });
    emit("success");
    emit("close");
  } catch (err) {
    error.value = err instanceof Error ? err.message : "Failed to decrypt MiMo callback";
  } finally {
    busy.value = false;
  }
}

async function runAutoImport() {
  busy.value = true;
  error.value = "";
  try {
    const res = await apiFetch<{ found: boolean; error?: string }>("/api/oauth/xiaomi-mimo/auto-import");
    if (res.found) {
      autoDone.value = true;
      window.setTimeout(() => {
        emit("success");
        emit("close");
      }, 650);
    } else {
      error.value = res.error || "Local Xiaomi MiMo config not found";
    }
  } catch (err) {
    error.value = err instanceof Error ? err.message : "Auto-import failed";
  } finally {
    busy.value = false;
  }
}

async function submitAPIKey() {
  if (!apiKey.value.trim() || busy.value) return;
  busy.value = true;
  error.value = "";
  try {
    await apiFetch("/api/oauth/xiaomi-mimo/api-key", {
      method: "POST",
      body: JSON.stringify({
        apiKey: apiKey.value.trim(),
        name: keyName.value.trim() || "Xiaomi MiMo",
        baseUrl: baseUrl.value.trim() || "https://api.xiaomimimo.com/v1",
      }),
    });
    emit("success");
    emit("close");
  } catch (err) {
    error.value = err instanceof Error ? err.message : "Xiaomi MiMo key validation failed";
  } finally {
    busy.value = false;
  }
}
</script>

<template>
  <AppModal :open="open" title="Connect Xiaomi MiMo" size="md" @close="emit('close')">
    <div class="space-y-4">
      <OAuthRiskNotice v-if="tab !== 'apikey'" />
      <div class="flex flex-wrap gap-2">
        <button
          type="button"
          :class="[
            'min-h-[44px] sm:min-h-0 sm:h-8 rounded-[6px] px-3 text-[12px] font-medium cursor-pointer transition-colors',
            tab === 'oauth' ? 'bg-[#F4F4F5] text-[#09090B] font-semibold' : 'border border-[#27272A] bg-[#09090B] text-[#A1A1AA] hover:border-[#3F3F46] hover:text-[#FAFAFA]',
          ]"
          @click="tab = 'oauth'"
        >
          Browser OAuth
        </button>
        <button
          type="button"
          :class="[
            'min-h-[44px] sm:min-h-0 sm:h-8 rounded-[6px] px-3 text-[12px] font-medium cursor-pointer transition-colors',
            tab === 'auto' ? 'bg-[#F4F4F5] text-[#09090B] font-semibold' : 'border border-[#27272A] bg-[#09090B] text-[#A1A1AA] hover:border-[#3F3F46] hover:text-[#FAFAFA]',
          ]"
          @click="tab = 'auto'"
        >
          Auto-Import
        </button>
        <button
          type="button"
          :class="[
            'min-h-[44px] sm:min-h-0 sm:h-8 rounded-[6px] px-3 text-[12px] font-medium cursor-pointer transition-colors',
            tab === 'apikey' ? 'bg-[#F4F4F5] text-[#09090B] font-semibold' : 'border border-[#27272A] bg-[#09090B] text-[#A1A1AA] hover:border-[#3F3F46] hover:text-[#FAFAFA]',
          ]"
          @click="tab = 'apikey'"
        >
          API Key
        </button>
      </div>

      <!-- Browser ECDH OAuth -->
      <div v-if="tab === 'oauth'" class="space-y-3">
        <p class="text-[12px] text-[#A1A1AA]">
          Authenticates via Xiaomi MiMo encrypted X25519 callback handshake and provisions a local MiMo key.
        </p>
        <button
          type="button"
          class="cs-btn cs-btn-primary min-h-[44px] sm:min-h-0 sm:h-9 px-4 text-[12px]"
          :disabled="busy"
          @click="startBrowserOAuth"
        >
          <ExternalLink class="h-3.5 w-3.5" />
          <span>{{ authUrl ? "Re-open Login Page" : "Sign in with Xiaomi MiMo" }}</span>
        </button>

        <div v-if="polling" class="flex items-center gap-2 text-[12px] text-[#71717A]">
          <Loader2 class="h-3.5 w-3.5 animate-spin text-[#FAFAFA]" />
          <span>Waiting for Xiaomi MiMo localhost callback...</span>
        </div>

        <div v-if="authUrl" class="space-y-1.5 border-t border-[#1E1E22] pt-3">
          <label class="block text-[12px] text-[#D4D4D8]">Or paste redirected callback URL (?u=...)</label>
          <div class="flex gap-2">
            <input
              v-model="pasteUrl"
              type="text"
              placeholder="http://localhost:.../u=..."
              class="cs-input min-h-[44px] sm:min-h-0 sm:h-9 flex-1 px-3 text-[12px] font-mono"
            />
            <button
              type="button"
              class="cs-btn cs-btn-secondary min-h-[44px] sm:min-h-0 sm:h-9 px-3 text-[12px]"
              :disabled="!pasteUrl.trim() || busy"
              @click="submitPasteUrl"
            >
              Decrypt
            </button>
          </div>
        </div>
        <p v-if="error" class="text-[12px] text-[#FCA5A5]">{{ error }}</p>
      </div>

      <!-- Auto Import -->
      <div v-else-if="tab === 'auto'" class="space-y-3">
        <p class="text-[12px] text-[#A1A1AA]">
          Scans local <code class="font-mono text-[#D4D4D8]">~/.local/share/mimocode/auth.json</code> or MiMo CLI config on this host.
        </p>
        <div v-if="autoDone" class="flex items-center gap-2 rounded-[6px] border border-[#27272A] bg-[#09090B] px-3 py-2 text-[12px] text-[#22C55E]">
          <Check class="h-4 w-4" />
          <span>Xiaomi MiMo credentials imported.</span>
        </div>
        <p v-if="error" class="text-[12px] text-[#FCA5A5]">{{ error }}</p>
        <button
          type="button"
          class="cs-btn cs-btn-primary min-h-[44px] sm:min-h-0 sm:h-9 px-4 text-[12px]"
          :disabled="busy"
          @click="runAutoImport"
        >
          {{ busy ? "Scanning..." : "Auto-Import Local MiMo Config" }}
        </button>
      </div>

      <!-- API Key -->
      <div v-else class="space-y-3">
        <label class="block space-y-1">
          <span class="text-[12px] font-medium text-[#D4D4D8]">Name</span>
          <input
            v-model="keyName"
            type="text"
            class="cs-input min-h-[44px] sm:min-h-0 sm:h-9 w-full px-3 text-[12px]"
          />
        </label>
        <label class="block space-y-1">
          <span class="text-[12px] font-medium text-[#D4D4D8]">API Key (sk-...) *</span>
          <input
            v-model="apiKey"
            type="password"
            placeholder="sk-..."
            class="cs-input min-h-[44px] sm:min-h-0 sm:h-9 w-full px-3 text-[12px] font-mono"
          />
        </label>
        <label class="block space-y-1">
          <span class="text-[12px] font-medium text-[#D4D4D8]">Base URL</span>
          <input
            v-model="baseUrl"
            type="text"
            class="cs-input min-h-[44px] sm:min-h-0 sm:h-9 w-full px-3 text-[12px] font-mono"
          />
        </label>
        <p v-if="error" class="text-[12px] text-[#FCA5A5]">{{ error }}</p>
        <div class="flex justify-end gap-2">
          <button type="button" class="cs-btn cs-btn-ghost min-h-[44px] sm:min-h-0 sm:h-9 px-3 text-[12px]" @click="emit('close')">
            Cancel
          </button>
          <button
            type="button"
            class="cs-btn cs-btn-primary min-h-[44px] sm:min-h-0 sm:h-9 px-4 text-[12px]"
            :disabled="busy || !apiKey.trim()"
            @click="submitAPIKey"
          >
            {{ busy ? "Validating..." : "Save API Key" }}
          </button>
        </div>
      </div>
    </div>
  </AppModal>
</template>
