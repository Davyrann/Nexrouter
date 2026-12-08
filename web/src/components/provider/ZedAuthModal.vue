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

type Mode = "auto" | "oauth" | "manual";

const mode = ref<Mode>("auto");
const busy = ref(false);
const autoTried = ref(false);
const autoFound = ref(false);
const error = ref("");

// Browser login state
const browserAuthUrl = ref("");
const browserState = ref("");
const browserVerifier = ref("");
const browserRedirectUri = ref("");
const browserSystemId = ref("");
const manualCallbackUrl = ref("");
const polling = ref(false);

// Manual credential fields
const manualUserId = ref("");
const manualAccessToken = ref("");
const manualSystemId = ref("");

let pollTimer: number | null = null;
let pollGen = 0;

watch(
  () => props.open,
  (isOpen) => {
    cleanup();
    if (!isOpen) return;
    mode.value = "auto";
    busy.value = false;
    autoTried.value = false;
    autoFound.value = false;
    error.value = "";
    browserAuthUrl.value = "";
    manualCallbackUrl.value = "";
    manualUserId.value = "";
    manualAccessToken.value = "";
    manualSystemId.value = "";
    void tryAutoImport();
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
  if (browserAuthUrl.value) {
    void apiFetch("/api/oauth/zed/stop-proxy", { method: "POST", body: JSON.stringify({}) }).catch(() => {});
  }
}

function openExternal(url: string) {
  if (url) window.open(url, "_blank", "noopener,noreferrer");
}

async function tryAutoImport() {
  busy.value = true;
  error.value = "";
  try {
    const res = await apiFetch<{ found: boolean; error?: string }>("/api/oauth/zed/auto-import");
    autoTried.value = true;
    if (res.found) {
      autoFound.value = true;
      window.setTimeout(() => {
        emit("success");
        emit("close");
      }, 650);
    } else {
      error.value = res.error || "Local Zed credentials not detected.";
    }
  } catch (err) {
    autoTried.value = true;
    error.value = err instanceof Error ? err.message : "Auto-import failed";
  } finally {
    busy.value = false;
  }
}

async function startBrowserLogin() {
  mode.value = "oauth";
  if (browserAuthUrl.value) return;
  busy.value = true;
  error.value = "";
  try {
    const proxy = await apiFetch<{ port: number }>("/api/oauth/zed/start-proxy", {
      method: "POST",
      body: JSON.stringify({}),
    });
    const redirectUri = `http://127.0.0.1:${proxy.port}`;
    const auth = await apiFetch<{
      authUrl: string;
      state: string;
      codeVerifier: string;
      systemId?: string;
    }>(`/api/oauth/zed/authorize?redirect_uri=${encodeURIComponent(redirectUri)}`);

    browserAuthUrl.value = auth.authUrl;
    browserState.value = auth.state;
    browserVerifier.value = auth.codeVerifier;
    browserRedirectUri.value = redirectUri;
    browserSystemId.value = auth.systemId || "";

    await apiFetch("/api/oauth/zed/register-session", {
      method: "POST",
      body: JSON.stringify({
        state: auth.state,
        codeVerifier: auth.codeVerifier,
        redirectUri,
        systemId: auth.systemId || "",
      }),
    });

    polling.value = true;
    const gen = ++pollGen;
    const tick = async () => {
      if (gen !== pollGen || !props.open) return;
      try {
        const st = await apiFetch<{ completed: boolean; success?: boolean; error?: string }>(
          `/api/oauth/zed/poll-proxy?state=${encodeURIComponent(browserState.value)}`,
        );
        if (gen !== pollGen) return;
        if (st.completed) {
          polling.value = false;
          if (st.success) {
            emit("success");
            emit("close");
          } else {
            error.value = st.error || "Zed login failed";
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
  } catch (err) {
    error.value = err instanceof Error ? err.message : "Failed to start Zed browser login";
  } finally {
    busy.value = false;
  }
}

async function completeManualCallback() {
  if (!manualCallbackUrl.value.trim() || busy.value) return;
  busy.value = true;
  error.value = "";
  try {
    await apiFetch("/api/oauth/zed/exchange", {
      method: "POST",
      body: JSON.stringify({
        code: manualCallbackUrl.value.trim(),
        redirectUri: browserRedirectUri.value,
        codeVerifier: browserVerifier.value,
        state: browserState.value,
        systemId: browserSystemId.value,
      }),
    });
    emit("success");
    emit("close");
  } catch (err) {
    error.value = err instanceof Error ? err.message : "Failed to decrypt Zed callback";
  } finally {
    busy.value = false;
  }
}

async function submitManualToken() {
  if (!manualUserId.value.trim() || !manualAccessToken.value.trim() || busy.value) return;
  busy.value = true;
  error.value = "";
  try {
    await apiFetch("/api/oauth/zed/import", {
      method: "POST",
      body: JSON.stringify({
        userId: manualUserId.value.trim(),
        accessToken: manualAccessToken.value.trim(),
        systemId: manualSystemId.value.trim() || undefined,
      }),
    });
    emit("success");
    emit("close");
  } catch (err) {
    error.value = err instanceof Error ? err.message : "Failed to import Zed credentials";
  } finally {
    busy.value = false;
  }
}
</script>

<template>
  <AppModal :open="open" title="Connect Zed Hosted" size="md" @close="emit('close')">
    <div class="space-y-4">
      <OAuthRiskNotice />
      <div class="flex flex-wrap gap-2">
        <button
          type="button"
          :class="[
            'min-h-[44px] sm:min-h-0 sm:h-8 rounded-[6px] px-3 text-[12px] font-medium cursor-pointer transition-colors',
            mode === 'auto' ? 'bg-[#F4F4F5] text-[#09090B] font-semibold' : 'border border-[#27272A] bg-[#09090B] text-[#A1A1AA] hover:border-[#3F3F46] hover:text-[#FAFAFA]',
          ]"
          @click="mode = 'auto'"
        >
          Auto-Import
        </button>
        <button
          type="button"
          :class="[
            'min-h-[44px] sm:min-h-0 sm:h-8 rounded-[6px] px-3 text-[12px] font-medium cursor-pointer transition-colors',
            mode === 'oauth' ? 'bg-[#F4F4F5] text-[#09090B] font-semibold' : 'border border-[#27272A] bg-[#09090B] text-[#A1A1AA] hover:border-[#3F3F46] hover:text-[#FAFAFA]',
          ]"
          @click="startBrowserLogin"
        >
          Browser Login
        </button>
        <button
          type="button"
          :class="[
            'min-h-[44px] sm:min-h-0 sm:h-8 rounded-[6px] px-3 text-[12px] font-medium cursor-pointer transition-colors',
            mode === 'manual' ? 'bg-[#F4F4F5] text-[#09090B] font-semibold' : 'border border-[#27272A] bg-[#09090B] text-[#A1A1AA] hover:border-[#3F3F46] hover:text-[#FAFAFA]',
          ]"
          @click="mode = 'manual'"
        >
          Manual Token
        </button>
      </div>

      <!-- Auto Import -->
      <div v-if="mode === 'auto'" class="space-y-3">
        <div v-if="busy" class="py-6 text-center space-y-2">
          <Loader2 class="mx-auto h-6 w-6 animate-spin text-[#FAFAFA]" />
          <p class="text-[13px] text-[#71717A]">Checking OS credential store &amp; Zed db.sqlite...</p>
        </div>
        <div v-else-if="autoFound" class="rounded-[6px] border border-[#27272A] bg-[#09090B] px-3 py-2 text-[12px] text-[#22C55E] flex items-center gap-2">
          <Check class="h-4 w-4 shrink-0" />
          <span>Imported Zed credentials successfully.</span>
        </div>
        <div v-else class="space-y-3">
          <p class="text-[12px] text-[#A1A1AA]">
            Nexroute can import your logged-in Zed Desktop session from Windows Credential Manager, macOS Keychain, or Linux Secret Service.
          </p>
          <p v-if="autoTried && error" class="rounded-[6px] border border-[#27272A] bg-[#09090B] px-3 py-2 text-[12px] text-[#FBBF24]">
            {{ error }}
          </p>
          <div class="flex flex-wrap gap-2">
            <button type="button" class="cs-btn cs-btn-secondary min-h-[44px] sm:min-h-0 sm:h-9 px-3.5 text-[12px]" @click="tryAutoImport">
              Retry Auto-Import
            </button>
            <button type="button" class="cs-btn cs-btn-primary min-h-[44px] sm:min-h-0 sm:h-9 px-3.5 text-[12px]" @click="startBrowserLogin">
              Use Browser Login
            </button>
          </div>
        </div>
      </div>

      <!-- Browser RSA Flow -->
      <div v-else-if="mode === 'oauth'" class="space-y-3">
        <p class="text-[12px] text-[#A1A1AA]">
          Sign in on zed.dev using an ephemeral RSA-2048 keypair generated locally on your server.
        </p>
        <div v-if="browserAuthUrl" class="flex flex-wrap gap-2">
          <button
            type="button"
            class="cs-btn cs-btn-primary min-h-[44px] sm:min-h-0 sm:h-9 px-4 text-[12px]"
            @click="openExternal(browserAuthUrl)"
          >
            <ExternalLink class="h-3.5 w-3.5" />
            <span>Open zed.dev Sign In</span>
          </button>
        </div>
        <div v-if="polling" class="flex items-center gap-2 text-[12px] text-[#71717A]">
          <Loader2 class="h-3.5 w-3.5 animate-spin text-[#FAFAFA]" />
          <span>Waiting for zed.dev callback...</span>
        </div>
        <div class="space-y-1.5 border-t border-[#1E1E22] pt-3">
          <label class="block text-[12px] font-medium text-[#D4D4D8]">Or paste redirected zed.dev callback URL</label>
          <div class="flex gap-2">
            <input
              v-model="manualCallbackUrl"
              type="text"
              placeholder="http://127.0.0.1:58443/?user_id=...&access_token=..."
              class="cs-input min-h-[44px] sm:min-h-0 sm:h-9 flex-1 px-3 text-[12px] font-mono"
            />
            <button
              type="button"
              class="cs-btn cs-btn-secondary min-h-[44px] sm:min-h-0 sm:h-9 px-3 text-[12px]"
              :disabled="!manualCallbackUrl.trim() || busy"
              @click="completeManualCallback"
            >
              Decrypt
            </button>
          </div>
        </div>
        <p v-if="error" class="text-[12px] text-[#FCA5A5]">{{ error }}</p>
      </div>

      <!-- Manual User ID + Access Token -->
      <div v-else class="space-y-3">
        <label class="block space-y-1">
          <span class="text-[12px] font-medium text-[#D4D4D8]">Zed User ID *</span>
          <input
            v-model="manualUserId"
            type="text"
            placeholder="e.g. 123456"
            class="cs-input min-h-[44px] sm:min-h-0 sm:h-9 w-full px-3 text-[12px] font-mono"
          />
        </label>
        <label class="block space-y-1">
          <span class="text-[12px] font-medium text-[#D4D4D8]">Access Token *</span>
          <input
            v-model="manualAccessToken"
            type="password"
            placeholder="Paste Zed access token..."
            class="cs-input min-h-[44px] sm:min-h-0 sm:h-9 w-full px-3 text-[12px] font-mono"
          />
        </label>
        <label class="block space-y-1">
          <span class="text-[12px] font-medium text-[#D4D4D8]">System ID (Optional)</span>
          <input
            v-model="manualSystemId"
            type="text"
            placeholder="Auto-read from Zed db.sqlite if empty"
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
            :disabled="busy || !manualUserId.trim() || !manualAccessToken.trim()"
            @click="submitManualToken"
          >
            {{ busy ? "Saving..." : "Import Token" }}
          </button>
        </div>
      </div>
    </div>
  </AppModal>
</template>
