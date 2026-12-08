<script setup lang="ts">
import { onBeforeUnmount, ref, watch } from "vue";
import { ExternalLink } from "@lucide/vue";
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

const tab = ref<"pat" | "oauth">("pat");
const baseUrl = ref("https://gitlab.com");
const patToken = ref("");
const oauthClientId = ref("");
const authUrl = ref("");
const stateVal = ref("");
const codeVerifier = ref("");
const redirectUri = ref("");
const callbackCode = ref("");
const busy = ref(false);
const error = ref("");

let bc: BroadcastChannel | null = null;

watch(
  () => props.open,
  (isOpen) => {
    cleanup();
    if (!isOpen) return;
    tab.value = "pat";
    baseUrl.value = "https://gitlab.com";
    patToken.value = "";
    oauthClientId.value = "";
    authUrl.value = "";
    callbackCode.value = "";
    error.value = "";
  },
);

onBeforeUnmount(cleanup);

function cleanup() {
  if (bc) {
    bc.close();
    bc = null;
  }
}

async function submitPAT() {
  if (!patToken.value.trim() || busy.value) return;
  busy.value = true;
  error.value = "";
  try {
    await apiFetch("/api/oauth/gitlab/pat", {
      method: "POST",
      body: JSON.stringify({
        token: patToken.value.trim(),
        baseUrl: baseUrl.value.trim() || "https://gitlab.com",
      }),
    });
    emit("success");
    emit("close");
  } catch (err) {
    error.value = err instanceof Error ? err.message : "Failed to verify GitLab PAT";
  } finally {
    busy.value = false;
  }
}

async function startGitLabOAuth() {
  if (!oauthClientId.value.trim() || busy.value) return;
  busy.value = true;
  error.value = "";
  try {
    const cb = `${window.location.origin}/callback`;
    const params = new URLSearchParams({
      redirect_uri: cb,
      clientId: oauthClientId.value.trim(),
      baseUrl: baseUrl.value.trim() || "https://gitlab.com",
    });
    const res = await apiFetch<{ authUrl: string; state: string; codeVerifier: string; redirectUri: string }>(
      `/api/oauth/gitlab/authorize?${params.toString()}`,
    );
    authUrl.value = res.authUrl;
    stateVal.value = res.state;
    codeVerifier.value = res.codeVerifier;
    redirectUri.value = res.redirectUri || cb;

    if (typeof BroadcastChannel !== "undefined") {
      bc = new BroadcastChannel("oauth_callback");
      bc.onmessage = (ev) => {
        if (ev.data?.code) {
          void finishOAuthExchange(String(ev.data.code));
        }
      };
    }
    window.open(res.authUrl, "_blank", "noopener,noreferrer");
  } catch (err) {
    error.value = err instanceof Error ? err.message : "Failed to initialize GitLab OAuth";
  } finally {
    busy.value = false;
  }
}

async function finishOAuthExchange(raw: string) {
  let code = raw.trim();
  if (code.includes("code=")) {
    try {
      const normalized = code.startsWith("http") ? code : `http://localhost/?${code.replace(/^\?/, "")}`;
      code = new URL(normalized).searchParams.get("code") || code;
    } catch {
      // keep raw
    }
  }
  if (!code || busy.value) return;
  busy.value = true;
  error.value = "";
  try {
    await apiFetch("/api/oauth/gitlab/exchange", {
      method: "POST",
      body: JSON.stringify({
        code,
        redirectUri: redirectUri.value,
        codeVerifier: codeVerifier.value,
        state: stateVal.value,
        meta: {
          clientId: oauthClientId.value.trim(),
          baseUrl: baseUrl.value.trim() || "https://gitlab.com",
        },
      }),
    });
    emit("success");
    emit("close");
  } catch (err) {
    error.value = err instanceof Error ? err.message : "GitLab token exchange failed";
  } finally {
    busy.value = false;
  }
}
</script>

<template>
  <AppModal :open="open" title="Connect GitLab Duo" size="md" @close="emit('close')">
    <div class="space-y-4">
      <OAuthRiskNotice />
      <div class="flex gap-2">
        <button
          type="button"
          :class="[
            'min-h-[44px] sm:min-h-0 sm:h-8 rounded-[6px] px-3 text-[12px] font-medium cursor-pointer transition-colors',
            tab === 'pat' ? 'bg-[#F4F4F5] text-[#09090B] font-semibold' : 'border border-[#27272A] bg-[#09090B] text-[#A1A1AA] hover:border-[#3F3F46] hover:text-[#FAFAFA]',
          ]"
          @click="tab = 'pat'"
        >
          Personal Access Token
        </button>
        <button
          type="button"
          :class="[
            'min-h-[44px] sm:min-h-0 sm:h-8 rounded-[6px] px-3 text-[12px] font-medium cursor-pointer transition-colors',
            tab === 'oauth' ? 'bg-[#F4F4F5] text-[#09090B] font-semibold' : 'border border-[#27272A] bg-[#09090B] text-[#A1A1AA] hover:border-[#3F3F46] hover:text-[#FAFAFA]',
          ]"
          @click="tab = 'oauth'"
        >
          OAuth PKCE App
        </button>
      </div>

      <label class="block space-y-1">
        <span class="text-[12px] font-medium text-[#D4D4D8]">GitLab Base URL</span>
        <input
          v-model="baseUrl"
          type="text"
          placeholder="https://gitlab.com"
          class="cs-input min-h-[44px] sm:min-h-0 sm:h-9 w-full px-3 text-[12px] font-mono"
        />
      </label>

      <!-- PAT Tab -->
      <div v-if="tab === 'pat'" class="space-y-3">
        <label class="block space-y-1">
          <span class="text-[12px] font-medium text-[#D4D4D8]">Personal Access Token (api, read_user scopes) *</span>
          <input
            v-model="patToken"
            type="password"
            placeholder="glpat-..."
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
            :disabled="busy || !patToken.trim()"
            @click="submitPAT"
          >
            {{ busy ? "Verifying..." : "Connect PAT" }}
          </button>
        </div>
      </div>

      <!-- OAuth App Tab -->
      <div v-else class="space-y-3">
        <label class="block space-y-1">
          <span class="text-[12px] font-medium text-[#D4D4D8]">OAuth Application Client ID *</span>
          <input
            v-model="oauthClientId"
            type="text"
            placeholder="GitLab OAuth application ID"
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
            class="cs-btn cs-btn-primary min-h-[44px] sm:min-h-0 sm:h-9 px-3.5 text-[12px]"
            :disabled="busy || !oauthClientId.trim()"
            @click="startGitLabOAuth"
          >
            <ExternalLink class="h-3.5 w-3.5" />
            <span>Authorize on GitLab</span>
          </button>
        </div>

        <div v-if="authUrl" class="space-y-1.5 border-t border-[#1E1E22] pt-3">
          <label class="block text-[12px] text-[#D4D4D8]">Or paste redirected callback URL / code</label>
          <div class="flex gap-2">
            <input
              v-model="callbackCode"
              type="text"
              placeholder="Paste callback URL or code..."
              class="cs-input min-h-[44px] sm:min-h-0 sm:h-9 flex-1 px-3 text-[12px] font-mono"
            />
            <button
              type="button"
              class="cs-btn cs-btn-primary min-h-[44px] sm:min-h-0 sm:h-9 px-3 text-[12px]"
              :disabled="busy || !callbackCode.trim()"
              @click="finishOAuthExchange(callbackCode)"
            >
              Exchange
            </button>
          </div>
        </div>
      </div>
    </div>
  </AppModal>
</template>
