<script setup lang="ts">
import { onBeforeUnmount, ref, watch } from "vue";
import { Check, Copy, ExternalLink, KeyRound, Loader2 } from "@lucide/vue";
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

type Method =
  | "select"
  | "builder-id"
  | "idc"
  | "api-key"
  | "social-google"
  | "social-github"
  | "import"
  | "import-cli-proxy";

const method = ref<Method>("select");
const busy = ref(false);
const error = ref("");
const copied = ref(false);

// Builder ID / IDC
const idcStartUrl = ref("");
const idcRegion = ref("us-east-1");
const deviceData = ref<{
  device_code: string;
  user_code: string;
  verification_uri: string;
  verification_uri_complete?: string;
  extraData?: Record<string, unknown>;
} | null>(null);

// API Key / Token / CLIProxyAPI
const apiKey = ref("");
const apiKeyRegion = ref("us-east-1");
const refreshToken = ref("");
const autoDetected = ref(false);
const cliProxyJson = ref("");

// Social login
const socialState = ref<{ authUrl: string; codeVerifier: string } | null>(null);
const socialCallbackUrl = ref("");

let pollTimer: number | null = null;
let pollGen = 0;

watch(
  () => props.open,
  (isOpen) => {
    stopPolling();
    if (!isOpen) return;
    method.value = "select";
    busy.value = false;
    error.value = "";
    deviceData.value = null;
    apiKey.value = "";
    apiKeyRegion.value = "us-east-1";
    refreshToken.value = "";
    autoDetected.value = false;
    cliProxyJson.value = "";
    socialState.value = null;
    socialCallbackUrl.value = "";
  },
);

onBeforeUnmount(stopPolling);

function stopPolling() {
  pollGen++;
  if (pollTimer !== null) {
    window.clearTimeout(pollTimer);
    pollTimer = null;
  }
}

function openUrl(url: string) {
  if (url) window.open(url, "_blank", "noopener,noreferrer");
}

function goBack() {
  stopPolling();
  method.value = "select";
  error.value = "";
  deviceData.value = null;
  socialState.value = null;
}

async function copyCode(text: string) {
  try {
    await navigator.clipboard.writeText(text);
    copied.value = true;
    window.setTimeout(() => {
      copied.value = false;
    }, 1400);
  } catch {
    // ignore clipboard errors
  }
}

async function startDeviceMethod(authMethod: "builder-id" | "idc") {
  method.value = authMethod;
  if (authMethod === "idc") return; // Wait for Start URL form submit
  await triggerDeviceAuth("builder-id", "", "us-east-1");
}

async function triggerDeviceAuth(authMethod: "builder-id" | "idc", startUrl: string, region: string) {
  busy.value = true;
  error.value = "";
  deviceData.value = null;
  try {
    const res = await apiFetch<{
      device_code: string;
      user_code: string;
      verification_uri: string;
      verification_uri_complete?: string;
      interval?: number;
      extraData?: Record<string, unknown>;
    }>("/api/oauth/kiro/device-code", {
      method: "POST",
      body: JSON.stringify({ authMethod, startUrl: startUrl || undefined, region: region || "us-east-1" }),
    });
    deviceData.value = res;
    busy.value = false;
    startKiroPoll(res.device_code, res.extraData || {}, (res.interval || 5) * 1000);
  } catch (err) {
    busy.value = false;
    error.value = err instanceof Error ? err.message : "Failed to start AWS device login";
  }
}

function startKiroPoll(deviceCode: string, extraData: Record<string, unknown>, intervalMs: number) {
  const gen = ++pollGen;
  const tick = async () => {
    if (gen !== pollGen || !props.open) return;
    try {
      const res = await apiFetch<{ success: boolean; pending?: boolean; error?: string; errorDescription?: string }>(
        "/api/oauth/kiro/poll",
        {
          method: "POST",
          body: JSON.stringify({ deviceCode, extraData }),
        },
      );
      if (gen !== pollGen) return;
      if (res.success) {
        emit("success");
        emit("close");
        return;
      }
      if (res.pending) {
        pollTimer = window.setTimeout(() => void tick(), Math.max(intervalMs, 3000));
      } else {
        error.value = res.errorDescription || res.error || "AWS OIDC authorization declined";
      }
    } catch (err) {
      if (gen === pollGen) {
        error.value = err instanceof Error ? err.message : "Polling failed";
      }
    }
  };
  pollTimer = window.setTimeout(() => void tick(), 3000);
}

async function openImportMethod() {
  method.value = "import";
  busy.value = true;
  error.value = "";
  autoDetected.value = false;
  try {
    const res = await apiFetch<{ found: boolean; refreshToken?: string }>("/api/oauth/kiro/auto-import");
    if (res.found && res.refreshToken) {
      refreshToken.value = res.refreshToken;
      autoDetected.value = true;
    }
  } catch {
    // Allow manual paste if auto-detect fails
  } finally {
    busy.value = false;
  }
}

async function submitImportRefreshToken() {
  busy.value = true;
  error.value = "";
  try {
    await apiFetch("/api/oauth/kiro/import", {
      method: "POST",
      body: JSON.stringify({ refreshToken: refreshToken.value.trim() }),
    });
    emit("success");
    emit("close");
  } catch (err) {
    error.value = err instanceof Error ? err.message : "Token import failed";
  } finally {
    busy.value = false;
  }
}

async function submitApiKey() {
  busy.value = true;
  error.value = "";
  try {
    await apiFetch("/api/oauth/kiro/api-key", {
      method: "POST",
      body: JSON.stringify({ apiKey: apiKey.value.trim(), region: apiKeyRegion.value.trim() || "us-east-1" }),
    });
    emit("success");
    emit("close");
  } catch (err) {
    error.value = err instanceof Error ? err.message : "Kiro API key validation failed";
  } finally {
    busy.value = false;
  }
}

async function submitCLIProxyJson() {
  busy.value = true;
  error.value = "";
  try {
    await apiFetch("/api/oauth/kiro/import-cli-proxy", {
      method: "POST",
      body: JSON.stringify({ authJson: cliProxyJson.value.trim() }),
    });
    emit("success");
    emit("close");
  } catch (err) {
    error.value = err instanceof Error ? err.message : "CLIProxyAPI import failed";
  } finally {
    busy.value = false;
  }
}

async function startSocial(idp: "google" | "github") {
  method.value = idp === "google" ? "social-google" : "social-github";
  busy.value = true;
  error.value = "";
  try {
    const res = await apiFetch<{ authUrl: string; codeVerifier: string }>("/api/oauth/kiro/social-start", {
      method: "POST",
      body: JSON.stringify({ provider: idp }),
    });
    socialState.value = { authUrl: res.authUrl, codeVerifier: res.codeVerifier };
  } catch (err) {
    error.value = err instanceof Error ? err.message : "Failed to prepare social URL";
  } finally {
    busy.value = false;
  }
}

async function submitSocialCallback() {
  if (!socialState.value || !socialCallbackUrl.value.trim()) return;
  busy.value = true;
  error.value = "";
  try {
    await apiFetch("/api/oauth/kiro/social-exchange", {
      method: "POST",
      body: JSON.stringify({
        callbackUrl: socialCallbackUrl.value.trim(),
        codeVerifier: socialState.value.codeVerifier,
      }),
    });
    emit("success");
    emit("close");
  } catch (err) {
    error.value = err instanceof Error ? err.message : "Social login exchange failed";
  } finally {
    busy.value = false;
  }
}
</script>

<template>
  <AppModal :open="open" title="Connect Kiro AI" size="md" @close="emit('close')">
    <div class="space-y-4">
      <OAuthRiskNotice />
      <!-- Method Selector -->
      <div v-if="method === 'select'" class="grid gap-2.5 sm:grid-cols-2">
        <button
          type="button"
          class="flex items-start gap-3 rounded-[6px] border border-[#27272A] bg-[#09090B] p-3.5 text-left hover:border-[#52525B] cursor-pointer transition-colors"
          @click="startDeviceMethod('builder-id')"
        >
          <KeyRound class="mt-0.5 h-4 w-4 shrink-0 text-[#D4D4D8]" />
          <div>
            <div class="text-[13px] font-semibold text-[#FAFAFA]">AWS Builder ID</div>
            <div class="text-[11px] text-[#71717A]">Device code flow</div>
          </div>
        </button>

        <button
          type="button"
          class="flex items-start gap-3 rounded-[6px] border border-[#27272A] bg-[#09090B] p-3.5 text-left hover:border-[#52525B] cursor-pointer transition-colors"
          @click="startDeviceMethod('idc')"
        >
          <KeyRound class="mt-0.5 h-4 w-4 shrink-0 text-[#D4D4D8]" />
          <div>
            <div class="text-[13px] font-semibold text-[#FAFAFA]">IAM Identity Center</div>
            <div class="text-[11px] text-[#71717A]">Organization SSO URL + Region</div>
          </div>
        </button>

        <button
          type="button"
          class="flex items-start gap-3 rounded-[6px] border border-[#27272A] bg-[#09090B] p-3.5 text-left hover:border-[#52525B] cursor-pointer transition-colors"
          @click="method = 'api-key'"
        >
          <KeyRound class="mt-0.5 h-4 w-4 shrink-0 text-[#D4D4D8]" />
          <div>
            <div class="text-[13px] font-semibold text-[#FAFAFA]">API Key</div>
            <div class="text-[11px] text-[#71717A]">Long-lived CodeWhisperer key</div>
          </div>
        </button>

        <button
          type="button"
          class="flex items-start gap-3 rounded-[6px] border border-[#27272A] bg-[#09090B] p-3.5 text-left hover:border-[#52525B] cursor-pointer transition-colors"
          @click="openImportMethod"
        >
          <KeyRound class="mt-0.5 h-4 w-4 shrink-0 text-[#D4D4D8]" />
          <div>
            <div class="text-[13px] font-semibold text-[#FAFAFA]">Import Refresh Token</div>
            <div class="text-[11px] text-[#71717A]">Auto-detect from ~/.aws/sso/cache</div>
          </div>
        </button>

        <button
          type="button"
          class="flex items-start gap-3 rounded-[6px] border border-[#27272A] bg-[#09090B] p-3.5 text-left hover:border-[#52525B] cursor-pointer transition-colors"
          @click="startSocial('google')"
        >
          <ExternalLink class="mt-0.5 h-4 w-4 shrink-0 text-[#A1A1AA]" />
          <div>
            <div class="text-[13px] font-semibold text-[#FAFAFA]">Google Social Login</div>
            <div class="text-[11px] text-[#71717A]">Manual kiro:// callback paste</div>
          </div>
        </button>

        <button
          type="button"
          class="flex items-start gap-3 rounded-[6px] border border-[#27272A] bg-[#09090B] p-3.5 text-left hover:border-[#52525B] cursor-pointer transition-colors"
          @click="startSocial('github')"
        >
          <ExternalLink class="mt-0.5 h-4 w-4 shrink-0 text-[#A1A1AA]" />
          <div>
            <div class="text-[13px] font-semibold text-[#FAFAFA]">GitHub Social Login</div>
            <div class="text-[11px] text-[#71717A]">Manual kiro:// callback paste</div>
          </div>
        </button>

        <button
          type="button"
          class="sm:col-span-2 flex items-start gap-3 rounded-[6px] border border-[#27272A] bg-[#09090B] p-3.5 text-left hover:border-[#52525B] cursor-pointer transition-colors"
          @click="method = 'import-cli-proxy'"
        >
          <KeyRound class="mt-0.5 h-4 w-4 shrink-0 text-[#D4D4D8]" />
          <div>
            <div class="text-[13px] font-semibold text-[#FAFAFA]">Import CLIProxyAPI JSON (external_idp)</div>
            <div class="text-[11px] text-[#71717A]">Microsoft Entra ID auth_method=external_idp JSON</div>
          </div>
        </button>
      </div>

      <!-- IDC Start URL Form (before device code) -->
      <div v-else-if="method === 'idc' && !deviceData" class="space-y-3">
        <label class="block space-y-1">
          <span class="text-[12px] font-medium text-[#D4D4D8]">SSO Start URL *</span>
          <input
            v-model="idcStartUrl"
            type="text"
            placeholder="https://your-org.awsapps.com/start"
            class="cs-input min-h-[44px] sm:min-h-0 sm:h-9 w-full px-3 text-[12px] font-mono"
          />
        </label>
        <label class="block space-y-1">
          <span class="text-[12px] font-medium text-[#D4D4D8]">AWS Region</span>
          <input
            v-model="idcRegion"
            type="text"
            placeholder="us-east-1"
            class="cs-input min-h-[44px] sm:min-h-0 sm:h-9 w-full px-3 text-[12px] font-mono"
          />
        </label>
        <p v-if="error" class="text-[12px] text-[#FCA5A5]">{{ error }}</p>
        <div class="flex justify-end gap-2">
          <button type="button" class="cs-btn cs-btn-ghost min-h-[44px] sm:min-h-0 sm:h-9 px-3 text-[12px]" @click="goBack">
            Back
          </button>
          <button
            type="button"
            class="cs-btn cs-btn-primary min-h-[44px] sm:min-h-0 sm:h-9 px-4 text-[12px]"
            :disabled="busy || !idcStartUrl.trim()"
            @click="triggerDeviceAuth('idc', idcStartUrl.trim(), idcRegion.trim())"
          >
            {{ busy ? "Starting..." : "Continue" }}
          </button>
        </div>
      </div>

      <!-- AWS Device Code Active -->
      <div v-else-if="deviceData" class="space-y-4 text-center">
        <p class="text-[13px] text-[#A1A1AA]">Open the AWS verification URL and confirm your code:</p>
        <div class="rounded-[6px] border border-[#27272A] bg-[#09090B] p-3.5 space-y-2">
          <div class="break-all font-mono text-[12px] text-[#FAFAFA]">
            {{ deviceData.verification_uri_complete || deviceData.verification_uri }}
          </div>
          <button
            type="button"
            class="cs-btn cs-btn-primary min-h-[44px] sm:min-h-0 sm:h-8 px-3 text-[12px]"
            @click="openUrl(deviceData.verification_uri_complete || deviceData.verification_uri)"
          >
            <ExternalLink class="h-3.5 w-3.5" />
            <span>Open Verification Page</span>
          </button>
        </div>
        <div class="rounded-[6px] border border-[#27272A] bg-[#09090B] p-3.5">
          <div class="font-mono text-[11px] uppercase tracking-[0.06em] text-[#71717A]">User Code</div>
          <div class="mt-1 flex items-center justify-center gap-2">
            <span class="font-mono text-[20px] font-bold tracking-widest text-[#FAFAFA]">{{ deviceData.user_code }}</span>
            <button
              type="button"
              class="min-h-[44px] min-w-[44px] sm:min-h-8 sm:min-w-8 inline-flex items-center justify-center rounded text-[#A1A1AA] hover:text-[#FAFAFA]"
              @click="copyCode(deviceData.user_code)"
            >
              <Check v-if="copied" class="h-4 w-4 text-[#22C55E]" />
              <Copy v-else class="h-4 w-4" />
            </button>
          </div>
        </div>
        <div v-if="!error" class="flex items-center justify-center gap-2 text-[12px] text-[#71717A]">
          <Loader2 class="h-4 w-4 animate-spin" />
          <span>Waiting for AWS authorization...</span>
        </div>
        <p v-if="error" class="text-[12px] text-[#FCA5A5]">{{ error }}</p>
        <button type="button" class="cs-btn cs-btn-ghost min-h-[44px] sm:min-h-0 sm:h-9 px-3 text-[12px]" @click="goBack">
          Back
        </button>
      </div>

      <!-- API Key -->
      <div v-else-if="method === 'api-key'" class="space-y-3">
        <label class="block space-y-1">
          <span class="text-[12px] font-medium text-[#D4D4D8]">Kiro API Key *</span>
          <input
            v-model="apiKey"
            type="password"
            placeholder="Paste Kiro API key..."
            class="cs-input min-h-[44px] sm:min-h-0 sm:h-9 w-full px-3 text-[12px] font-mono"
          />
        </label>
        <label class="block space-y-1">
          <span class="text-[12px] font-medium text-[#D4D4D8]">AWS Region</span>
          <input
            v-model="apiKeyRegion"
            type="text"
            placeholder="us-east-1"
            class="cs-input min-h-[44px] sm:min-h-0 sm:h-9 w-full px-3 text-[12px] font-mono"
          />
        </label>
        <p v-if="error" class="text-[12px] text-[#FCA5A5]">{{ error }}</p>
        <div class="flex justify-end gap-2">
          <button type="button" class="cs-btn cs-btn-ghost min-h-[44px] sm:min-h-0 sm:h-9 px-3 text-[12px]" @click="goBack">Back</button>
          <button
            type="button"
            class="cs-btn cs-btn-primary min-h-[44px] sm:min-h-0 sm:h-9 px-4 text-[12px]"
            :disabled="busy || !apiKey.trim()"
            @click="submitApiKey"
          >
            {{ busy ? "Validating..." : "Add API Key" }}
          </button>
        </div>
      </div>

      <!-- Import Refresh Token -->
      <div v-else-if="method === 'import'" class="space-y-3">
        <div v-if="autoDetected" class="rounded-[6px] border border-[#27272A] bg-[#09090B] px-3 py-2 text-[12px] text-[#22C55E]">
          Token auto-detected from local Kiro SSO cache.
        </div>
        <label class="block space-y-1">
          <span class="text-[12px] font-medium text-[#D4D4D8]">Refresh Token (starts with aorAAAAAG...) *</span>
          <input
            v-model="refreshToken"
            type="text"
            placeholder="aorAAAAAG..."
            class="cs-input min-h-[44px] sm:min-h-0 sm:h-9 w-full px-3 text-[12px] font-mono"
          />
        </label>
        <p v-if="error" class="text-[12px] text-[#FCA5A5]">{{ error }}</p>
        <div class="flex justify-end gap-2">
          <button type="button" class="cs-btn cs-btn-ghost min-h-[44px] sm:min-h-0 sm:h-9 px-3 text-[12px]" @click="goBack">Back</button>
          <button
            type="button"
            class="cs-btn cs-btn-primary min-h-[44px] sm:min-h-0 sm:h-9 px-4 text-[12px]"
            :disabled="busy || !refreshToken.trim()"
            @click="submitImportRefreshToken"
          >
            {{ busy ? "Importing..." : "Import Token" }}
          </button>
        </div>
      </div>

      <!-- Social Manual Callback -->
      <div v-else-if="method === 'social-google' || method === 'social-github'" class="space-y-3">
        <p class="text-[12px] text-[#A1A1AA]">
          After signing in, copy the redirected <code class="font-mono text-[#D4D4D8]">kiro://...</code> URL or query parameter from your browser and paste it below.
        </p>
        <div v-if="socialState">
          <button
            type="button"
            class="cs-btn cs-btn-secondary min-h-[44px] sm:min-h-0 sm:h-9 px-3.5 text-[12px]"
            @click="openUrl(socialState.authUrl)"
          >
            <ExternalLink class="h-3.5 w-3.5" />
            <span>Open {{ method === "social-google" ? "Google" : "GitHub" }} Login</span>
          </button>
        </div>
        <label class="block space-y-1">
          <span class="text-[12px] font-medium text-[#D4D4D8]">Redirect Callback URL *</span>
          <input
            v-model="socialCallbackUrl"
            type="text"
            placeholder="kiro://kiro.kiroAgent/authenticate-success?code=..."
            class="cs-input min-h-[44px] sm:min-h-0 sm:h-9 w-full px-3 text-[12px] font-mono"
          />
        </label>
        <p v-if="error" class="text-[12px] text-[#FCA5A5]">{{ error }}</p>
        <div class="flex justify-end gap-2">
          <button type="button" class="cs-btn cs-btn-ghost min-h-[44px] sm:min-h-0 sm:h-9 px-3 text-[12px]" @click="goBack">Back</button>
          <button
            type="button"
            class="cs-btn cs-btn-primary min-h-[44px] sm:min-h-0 sm:h-9 px-4 text-[12px]"
            :disabled="busy || !socialCallbackUrl.trim()"
            @click="submitSocialCallback"
          >
            {{ busy ? "Exchanging..." : "Complete Login" }}
          </button>
        </div>
      </div>

      <!-- CLIProxyAPI JSON -->
      <div v-else-if="method === 'import-cli-proxy'" class="space-y-3">
        <label class="block space-y-1">
          <span class="text-[12px] font-medium text-[#D4D4D8]">CLIProxyAPI Auth JSON *</span>
          <textarea
            v-model="cliProxyJson"
            rows="6"
            placeholder='{"auth_method":"external_idp","access_token":"...","refresh_token":"...","client_id":"...","token_endpoint":"https://login.microsoftonline.com/.../oauth2/v2.0/token","profile_arn":"..."}'
            class="cs-input w-full p-3 text-[12px] font-mono"
          />
        </label>
        <p v-if="error" class="text-[12px] text-[#FCA5A5]">{{ error }}</p>
        <div class="flex justify-end gap-2">
          <button type="button" class="cs-btn cs-btn-ghost min-h-[44px] sm:min-h-0 sm:h-9 px-3 text-[12px]" @click="goBack">Back</button>
          <button
            type="button"
            class="cs-btn cs-btn-primary min-h-[44px] sm:min-h-0 sm:h-9 px-4 text-[12px]"
            :disabled="busy || !cliProxyJson.trim()"
            @click="submitCLIProxyJson"
          >
            {{ busy ? "Importing..." : "Import JSON" }}
          </button>
        </div>
      </div>
    </div>
  </AppModal>
</template>
