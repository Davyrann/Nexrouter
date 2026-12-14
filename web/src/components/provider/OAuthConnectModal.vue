<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from "vue";
import { Check, Copy, ExternalLink, Loader2, RefreshCw } from "@lucide/vue";
import AppModal from "@/components/AppModal.vue";
import OAuthRiskNotice from "@/components/provider/OAuthRiskNotice.vue";
import { apiFetch } from "@/lib/api";

const DEVICE_CODE_PROVIDERS = new Set([
  "github",
  "freepi",
  "kimi",
  "kimi-coding",
  "kilocode",
  "codebuddy-cn",
  "codebuddy-intl",
  "qoder",
  "qoder-cn",
  "grok-cli",
  "muse",
  "nous",
  "glm",
  "zcode",
  "minimax-code",
  "minimax-code-global",
  "opencode-go",
  "opencode-zen",
]);

const PROXY_AUTH_PROVIDERS = new Set(["codex", "xai", "jetbrains", "aws-quick"]);

const props = withDefaults(
  defineProps<{
    open: boolean;
    providerId: string;
    providerName: string;
    reconnectConnectionId?: string | null;
    customMeta?: Record<string, string>;
  }>(),
  {
    reconnectConnectionId: null,
    customMeta: () => ({}),
  },
);

const emit = defineEmits<{
  close: [];
  success: [];
}>();

type FlowStep = "init" | "ready" | "device" | "done" | "error";

const step = ref<FlowStep>("init");
const errorMessage = ref("");
const copiedKey = ref<"url" | "code" | null>(null);

// Auth-code & loopback state
const authUrl = ref("");
const authorizeUrl = ref("");
const stateVal = ref("");
const codeVerifier = ref("");
const redirectUri = ref("");
const manualInput = ref("");
const exchanging = ref(false);
const proxyActive = ref(false);
const awsStageNotice = ref("");

// Device-code state
const userCode = ref("");
const verificationUri = ref("");
const verificationUriComplete = ref("");
const polling = ref(false);
const pollStatusText = ref("Waiting for authorization...");

let pollTimer: number | null = null;
let bc: BroadcastChannel | null = null;
let activePollId = 0;

const isDeviceFlow = computed(() => DEVICE_CODE_PROVIDERS.has(props.providerId));
const isProxyFlow = computed(() => PROXY_AUTH_PROVIDERS.has(props.providerId));
const modalTitle = computed(() =>
  props.reconnectConnectionId ? `Reconnect ${props.providerName}` : `Connect ${props.providerName}`,
);
const displayLoginUrl = computed(() => verificationUriComplete.value || verificationUri.value);

watch(
  () => props.open,
  (isOpen) => {
    cleanup();
    if (isOpen && props.providerId) {
      void startFlow();
    }
  },
);

onBeforeUnmount(() => {
  cleanup();
});

function cleanup() {
  activePollId++;
  if (pollTimer !== null) {
    window.clearTimeout(pollTimer);
    pollTimer = null;
  }
  if (bc) {
    bc.close();
    bc = null;
  }
  window.removeEventListener("message", onWindowMessage);
  window.removeEventListener("storage", onStorageEvent);
  if (proxyActive.value && props.providerId) {
    proxyActive.value = false;
    void apiFetch(`/api/oauth/${encodeURIComponent(props.providerId)}/stop-proxy`, {
      method: "POST",
      body: JSON.stringify({}),
    }).catch(() => {});
  }
}

function handleClose() {
  cleanup();
  emit("close");
}

async function copyText(val: string, kind: "url" | "code") {
  if (!val) return;
  try {
    await navigator.clipboard.writeText(val);
    copiedKey.value = kind;
    window.setTimeout(() => {
      if (copiedKey.value === kind) copiedKey.value = null;
    }, 1500);
  } catch {
    // Clipboard blocked outside secure origin.
  }
}

function openExternalUrl(url: string) {
  if (!url) return;
  window.open(url, "_blank", "noopener,noreferrer");
}

async function generatePKCEPair(): Promise<{ verifier: string; challenge: string }> {
  const bytes = new Uint8Array(32);
  window.crypto.getRandomValues(bytes);
  const verifier = toBase64Url(bytes);
  const digest = await window.crypto.subtle.digest("SHA-256", new TextEncoder().encode(verifier));
  const challenge = toBase64Url(new Uint8Array(digest));
  return { verifier, challenge };
}

function toBase64Url(bytes: Uint8Array): string {
  let str = "";
  for (const b of bytes) str += String.fromCharCode(b);
  return btoa(str).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
}

async function startFlow() {
  step.value = "init";
  errorMessage.value = "";
  manualInput.value = "";
  awsStageNotice.value = "";
  polling.value = false;
  pollStatusText.value = "Waiting for authorization...";

  try {
    if (isDeviceFlow.value) {
      await startDeviceFlow();
    } else if (props.providerId === "aws-quick") {
      await startAWSQuickFlow();
    } else if (isProxyFlow.value) {
      await startProxyOAuthFlow();
    } else {
      await startAuthCodeFlow();
    }
  } catch (err) {
    step.value = "error";
    errorMessage.value = err instanceof Error ? err.message : "Failed to initialize OAuth flow";
  }
}

async function startDeviceFlow() {
  const usesPKCE = ["qoder", "qoder-cn", "minimax-code", "minimax-code-global"].includes(props.providerId);
  let pkce = { verifier: "", challenge: "" };
  if (usesPKCE) {
    pkce = await generatePKCEPair();
    codeVerifier.value = pkce.verifier;
  }

  const data = await apiFetch<{
    device_code: string;
    user_code: string;
    verification_uri: string;
    verification_uri_complete?: string;
    interval?: number;
    extraData?: Record<string, unknown>;
  }>(`/api/oauth/${encodeURIComponent(props.providerId)}/device-code`, {
    method: "POST",
    body: JSON.stringify({
      codeChallenge: pkce.challenge || undefined,
    }),
  });

  userCode.value = data.user_code || "";
  verificationUri.value = data.verification_uri || "";
  verificationUriComplete.value = data.verification_uri_complete || "";
  step.value = "device";
  polling.value = true;

  const pollSession = ++activePollId;
  let intervalMs = Math.max(data.interval || 5, 2) * 1000;

  const tick = async () => {
    if (pollSession !== activePollId || !props.open) return;
    try {
      const res = await apiFetch<{
        success: boolean;
        pending?: boolean;
        fatal?: boolean;
        retryAfter?: number;
        error?: string;
        errorDescription?: string;
      }>(`/api/oauth/${encodeURIComponent(props.providerId)}/poll`, {
        method: "POST",
        body: JSON.stringify({
          deviceCode: data.device_code,
          codeVerifier: codeVerifier.value || undefined,
          extraData: data.extraData || undefined,
          reconnectConnectionId: props.reconnectConnectionId || undefined,
        }),
      });

      if (pollSession !== activePollId) return;

      if (res.success) {
        polling.value = false;
        step.value = "done";
        window.setTimeout(() => {
          emit("success");
          emit("close");
        }, 700);
        return;
      }

      if (res.fatal) {
        polling.value = false;
        step.value = "error";
        errorMessage.value = res.errorDescription || res.error || "Authorization rejected";
        return;
      }

      if (res.retryAfter && res.retryAfter > 0) {
        intervalMs = Math.max(res.retryAfter * 1000, 3000);
      } else if (res.error === "slow_down") {
        intervalMs = Math.min(intervalMs + 5000, 20000);
      }

      if (res.pending !== false) {
        pollTimer = window.setTimeout(() => void tick(), intervalMs);
      } else {
        polling.value = false;
        step.value = "error";
        errorMessage.value = res.errorDescription || res.error || "Authorization failed";
      }
    } catch (err) {
      if (pollSession !== activePollId) return;
      polling.value = false;
      step.value = "error";
      errorMessage.value = err instanceof Error ? err.message : "Polling failed";
    }
  };

  pollTimer = window.setTimeout(() => void tick(), Math.min(intervalMs, 3500));
}

async function startAWSQuickFlow() {
  const started = await apiFetch<{
    port: number;
    state: string;
    authUrl: string;
    authorizeUrl: string;
    redirectUri: string;
  }>(`/api/oauth/aws-quick/start-proxy`, {
    method: "POST",
    body: JSON.stringify({
      reconnectConnectionId: props.reconnectConnectionId || undefined,
    }),
  });
  proxyActive.value = true;
  stateVal.value = started.state;
  authUrl.value = started.authUrl;
  authorizeUrl.value = started.authorizeUrl;
  redirectUri.value = started.redirectUri;
  step.value = "ready";
  awsStageNotice.value = "Complete login in Amazon Quick. Loopback proxy is listening for both OIDC hops.";
  startProxyStatusPolling(started.state);
}

async function startProxyOAuthFlow() {
  const started = await apiFetch<{ port: number }>(`/api/oauth/${encodeURIComponent(props.providerId)}/start-proxy`, {
    method: "POST",
    body: JSON.stringify({
      reconnectConnectionId: props.reconnectConnectionId || undefined,
    }),
  });
  proxyActive.value = true;

  const cbPath =
    props.providerId === "codex"
      ? "/auth/callback"
      : props.providerId === "jetbrains"
        ? "/"
        : "/callback";
  const host = props.providerId === "xai" ? "127.0.0.1" : "localhost";
  const builtRedirect = `http://${host}:${started.port}${cbPath === "/" ? "" : cbPath}`;

  const data = await apiFetch<{
    authUrl: string;
    authorizeUrl?: string;
    state: string;
    codeVerifier: string;
    redirectUri: string;
  }>(
    `/api/oauth/${encodeURIComponent(props.providerId)}/authorize?redirect_uri=${encodeURIComponent(builtRedirect)}`,
  );

  authUrl.value = data.authUrl;
  authorizeUrl.value = data.authorizeUrl || data.authUrl;
  stateVal.value = data.state;
  codeVerifier.value = data.codeVerifier;
  redirectUri.value = data.redirectUri || builtRedirect;

  await apiFetch(`/api/oauth/${encodeURIComponent(props.providerId)}/register-session`, {
    method: "POST",
    body: JSON.stringify({
      state: stateVal.value,
      codeVerifier: codeVerifier.value,
      redirectUri: redirectUri.value,
      reconnectConnectionId: props.reconnectConnectionId || undefined,
    }),
  });

  step.value = "ready";
  startProxyStatusPolling(stateVal.value);
}

function startProxyStatusPolling(st: string) {
  const pollSession = ++activePollId;
  polling.value = true;

  const tick = async () => {
    if (pollSession !== activePollId || !props.open) return;
    try {
      const res = await apiFetch<{
        status: string;
        completed: boolean;
        success?: boolean;
        error?: string;
      }>(
        `/api/oauth/${encodeURIComponent(props.providerId)}/poll-proxy?state=${encodeURIComponent(st)}`,
      );
      if (pollSession !== activePollId) return;

      if (res.status === "authorizing") {
        awsStageNotice.value = "Step 1 discovery complete. Authorize the app in your browser to finish.";
      }
      if (res.completed) {
        polling.value = false;
        if (res.success) {
          step.value = "done";
          window.setTimeout(() => {
            emit("success");
            emit("close");
          }, 700);
        } else {
          step.value = "error";
          errorMessage.value = res.error || "Authorization failed";
        }
        return;
      }
      pollTimer = window.setTimeout(() => void tick(), 2000);
    } catch {
      if (pollSession === activePollId) {
        pollTimer = window.setTimeout(() => void tick(), 2500);
      }
    }
  };
  pollTimer = window.setTimeout(() => void tick(), 1800);
}

async function startAuthCodeFlow() {
  const cbUrl = `${window.location.origin}/callback`;
  const params = new URLSearchParams({ redirect_uri: cbUrl });
  for (const [k, v] of Object.entries(props.customMeta || {})) {
    if (v) params.set(k, v);
  }
  const data = await apiFetch<{
    authUrl: string;
    state: string;
    codeVerifier: string;
    redirectUri: string;
    systemId?: string;
  }>(`/api/oauth/${encodeURIComponent(props.providerId)}/authorize?${params.toString()}`);

  authUrl.value = data.authUrl;
  authorizeUrl.value = data.authUrl;
  stateVal.value = data.state;
  codeVerifier.value = data.codeVerifier;
  redirectUri.value = data.redirectUri || cbUrl;
  step.value = "ready";

  if (typeof BroadcastChannel !== "undefined") {
    bc = new BroadcastChannel("oauth_callback");
    bc.onmessage = (ev) => handleCallbackPayload(ev.data);
  }
  window.addEventListener("message", onWindowMessage);
  window.addEventListener("storage", onStorageEvent);
}

function onWindowMessage(ev: MessageEvent) {
  if (ev.origin !== window.location.origin) return;
  if (ev.data && typeof ev.data === "object" && (ev.data.type === "oauth_callback" || ev.data.code)) {
    void handleCallbackPayload(ev.data);
  }
}

function onStorageEvent(ev: StorageEvent) {
  if (ev.key !== "nexroute_oauth_callback" || !ev.newValue) return;
  try {
    const parsed = JSON.parse(ev.newValue);
    void handleCallbackPayload(parsed);
  } catch {
    // ignore malformed storage entry
  }
}

async function handleCallbackPayload(payload: Record<string, unknown>) {
  if (!payload || exchanging.value || step.value === "done") return;
  const err = typeof payload.error === "string" ? payload.error : "";
  if (err) {
    step.value = "error";
    errorMessage.value = err;
    return;
  }
  const cbState = typeof payload.state === "string" ? payload.state : "";
  if (cbState && stateVal.value && cbState !== stateVal.value) {
    return;
  }
  const code =
    typeof payload.code === "string"
      ? payload.code
      : typeof payload.token === "string"
        ? payload.token
        : typeof payload.refreshToken === "string"
          ? payload.refreshToken
          : typeof payload.access_token === "string"
            ? payload.access_token
            : "";
  if (!code) return;
  await submitExchange(code);
}

function extractCodeFromInput(raw: string): string {
  const s = raw.trim();
  if (!s) return "";
  if (props.providerId === "trae" || props.providerId === "windsurf" || props.providerId === "zed") {
    return s;
  }
  if (s.startsWith("http://") || s.startsWith("https://") || s.includes("code=")) {
    try {
      const normalized = s.startsWith("http") ? s : `http://localhost/?${s.replace(/^\?/, "")}`;
      const u = new URL(normalized);
      return u.searchParams.get("code") || u.searchParams.get("token") || s;
    } catch {
      return s;
    }
  }
  // Claude shows "code#state" in manual callback UI.
  if (props.providerId === "claude" && s.includes("#")) {
    return s.split("#")[0].trim();
  }
  return s;
}

async function submitManualCallback() {
  const val = manualInput.value.trim();
  if (!val || exchanging.value) return;

  if (isProxyFlow.value) {
    exchanging.value = true;
    errorMessage.value = "";
    try {
      const res = await apiFetch<{
        success?: boolean;
        status?: string;
        authorizeUrl?: string;
      }>(`/api/oauth/${encodeURIComponent(props.providerId)}/paste-callback`, {
        method: "POST",
        body: JSON.stringify({
          state: stateVal.value,
          url: val,
        }),
      });
      if (res.authorizeUrl && res.status === "authorizing") {
        authorizeUrl.value = res.authorizeUrl;
        awsStageNotice.value = "Discovery parsed. Open the authorization URL below to continue.";
        manualInput.value = "";
        return;
      }
      step.value = "done";
      window.setTimeout(() => {
        emit("success");
        emit("close");
      }, 700);
    } catch (err) {
      errorMessage.value = err instanceof Error ? err.message : "Failed to process callback URL";
    } finally {
      exchanging.value = false;
    }
    return;
  }

  await submitExchange(extractCodeFromInput(val));
}

async function submitExchange(code: string) {
  if (!code || exchanging.value) return;
  exchanging.value = true;
  errorMessage.value = "";
  try {
    await apiFetch(`/api/oauth/${encodeURIComponent(props.providerId)}/exchange`, {
      method: "POST",
      body: JSON.stringify({
        code,
        redirectUri: redirectUri.value,
        codeVerifier: codeVerifier.value,
        state: stateVal.value,
        meta: props.customMeta,
        reconnectConnectionId: props.reconnectConnectionId || undefined,
      }),
    });
    step.value = "done";
    window.setTimeout(() => {
      emit("success");
      emit("close");
    }, 700);
  } catch (err) {
    step.value = "error";
    errorMessage.value = err instanceof Error ? err.message : "Token exchange failed";
  } finally {
    exchanging.value = false;
  }
}
</script>

<template>
  <AppModal :open="open" :title="modalTitle" size="md" @close="handleClose">
    <div class="space-y-4">
      <OAuthRiskNotice v-if="step !== 'done'" />
      <!-- Loading -->
      <div v-if="step === 'init'" class="py-8 text-center space-y-3">
        <Loader2 class="mx-auto h-7 w-7 animate-spin text-[#FAFAFA]" />
        <p class="text-[13px] text-[#71717A]">Preparing OAuth session...</p>
      </div>

      <!-- Device Code UI -->
      <div v-else-if="step === 'device'" class="space-y-4 text-center">
        <p class="text-[13px] text-[#A1A1AA]">Visit the login URL below and authorize:</p>

        <div class="rounded-[6px] border border-[#27272A] bg-[#09090B] px-4 py-3 space-y-2">
          <div class="font-mono text-[11px] font-medium uppercase tracking-[0.06em] text-[#71717A]">
            Login URL
          </div>
          <div class="flex flex-col sm:flex-row sm:items-center justify-center gap-2.5">
            <span class="break-all font-mono text-[12px] text-[#FAFAFA]">
              {{ displayLoginUrl }}
            </span>
            <div class="flex items-center justify-center gap-1.5 shrink-0">
              <button
                type="button"
                class="cs-btn cs-btn-ghost min-h-[44px] sm:min-h-0 sm:h-8 px-2.5 text-[12px]"
                title="Copy login URL"
                @click="copyText(displayLoginUrl, 'url')"
              >
                <Check v-if="copiedKey === 'url'" class="h-3.5 w-3.5 text-[#22C55E]" />
                <Copy v-else class="h-3.5 w-3.5" />
              </button>
              <button
                type="button"
                class="cs-btn cs-btn-ghost min-h-[44px] sm:min-h-0 sm:h-8 px-2.5 text-[12px]"
                @click="openExternalUrl(displayLoginUrl)"
              >
                <ExternalLink class="h-3.5 w-3.5" />
                <span>Open</span>
              </button>
            </div>
          </div>
        </div>

        <div
          v-if="userCode"
          class="rounded-[6px] border border-[#27272A] bg-[#09090B] px-4 py-4 space-y-1.5"
        >
          <div class="font-mono text-[11px] font-medium uppercase tracking-[0.06em] text-[#71717A]">
            Your Code
          </div>
          <div class="flex items-center justify-center gap-2.5">
            <span class="font-mono text-[22px] font-bold tracking-[0.14em] text-[#FAFAFA]">
              {{ userCode }}
            </span>
            <button
              type="button"
              class="inline-flex min-h-[44px] min-w-[44px] sm:min-h-8 sm:min-w-8 items-center justify-center rounded-[5px] text-[#A1A1AA] hover:bg-[#18181B] hover:text-[#FAFAFA]"
              title="Copy verification code"
              @click="copyText(userCode, 'code')"
            >
              <Check v-if="copiedKey === 'code'" class="h-4 w-4 text-[#22C55E]" />
              <Copy v-else class="h-4 w-4" />
            </button>
          </div>
        </div>

        <div class="flex items-center justify-center gap-2 pt-1 text-[13px] text-[#71717A]">
          <Loader2 v-if="polling" class="h-4 w-4 animate-spin text-[#D4D4D8]" />
          <span>{{ pollStatusText }}</span>
        </div>
      </div>

      <!-- Auth Code / Loopback Ready UI -->
      <div v-else-if="step === 'ready'" class="space-y-4">
        <p class="text-[13px] text-[#A1A1AA]">
          Open the authorization page below, sign in with your account, and complete approval.
        </p>

        <div
          v-if="awsStageNotice"
          class="rounded-[6px] border border-[#27272A] bg-[#09090B] px-3 py-2.5 text-[12px] text-[#D4D4D8]"
        >
          {{ awsStageNotice }}
        </div>

        <div class="rounded-[6px] border border-[#27272A] bg-[#09090B] p-3.5 space-y-2.5">
          <div class="font-mono text-[11px] font-medium uppercase tracking-[0.06em] text-[#71717A]">
            Authorization URL
          </div>
          <div class="break-all font-mono text-[11px] text-[#D4D4D8]">
            {{ authorizeUrl || authUrl }}
          </div>
          <div class="flex flex-wrap gap-2 pt-1">
            <button
              type="button"
              class="cs-btn cs-btn-primary min-h-[44px] sm:min-h-0 sm:h-9 px-3.5 text-[12px]"
              @click="openExternalUrl(authorizeUrl || authUrl)"
            >
              <ExternalLink class="h-3.5 w-3.5" />
              <span>Open Login Page</span>
            </button>
            <button
              type="button"
              class="cs-btn cs-btn-ghost min-h-[44px] sm:min-h-0 sm:h-9 px-3 text-[12px]"
              @click="copyText(authorizeUrl || authUrl, 'url')"
            >
              <Check v-if="copiedKey === 'url'" class="h-3.5 w-3.5 text-[#22C55E]" />
              <Copy v-else class="h-3.5 w-3.5" />
              <span>{{ copiedKey === "url" ? "Copied" : "Copy URL" }}</span>
            </button>
          </div>
        </div>

        <div v-if="isProxyFlow && polling" class="flex items-center gap-2 text-[12px] text-[#71717A]">
          <Loader2 class="h-3.5 w-3.5 animate-spin text-[#FAFAFA]" />
          <span>Listening on local callback proxy...</span>
        </div>

        <div class="space-y-2 border-t border-[#1E1E22] pt-3">
          <label class="block text-[12px] font-medium text-[#D4D4D8]">
            {{ isProxyFlow ? "Or paste redirected callback URL / token" : "Or paste callback URL or authorization code" }}
          </label>
          <div class="flex flex-col sm:flex-row gap-2">
            <input
              v-model="manualInput"
              type="text"
              :placeholder="providerId === 'codex' ? 'http://localhost:1455/auth/callback?code=... or JWT' : 'Paste callback URL or code...'"
              class="cs-input min-h-[44px] sm:min-h-0 sm:h-9 flex-1 px-3 text-[12px] font-mono placeholder:text-[#52525B]"
            />
            <button
              type="button"
              class="cs-btn cs-btn-secondary min-h-[44px] sm:min-h-0 sm:h-9 px-3.5 text-[12px]"
              :disabled="!manualInput.trim() || exchanging"
              @click="submitManualCallback"
            >
              {{ exchanging ? "Connecting..." : "Complete" }}
            </button>
          </div>
          <p v-if="errorMessage" class="text-[12px] text-[#FCA5A5]">{{ errorMessage }}</p>
        </div>
      </div>

      <!-- Success -->
      <div v-else-if="step === 'done'" class="py-6 text-center space-y-2">
        <div class="mx-auto flex h-10 w-10 items-center justify-center rounded-[8px] border border-[#27272A] bg-[#18181B] text-[#22C55E]">
          <Check class="h-5 w-5" />
        </div>
        <div class="text-[14px] font-semibold text-[#FAFAFA]">Connected to {{ providerName }}</div>
        <p class="text-[12px] text-[#71717A]">Credential saved and ready to route requests.</p>
      </div>

      <!-- Error -->
      <div v-else class="space-y-4">
        <div class="rounded-[6px] border border-[#7F1D1D] bg-[#450A0A]/40 p-3.5 text-[13px] text-[#FCA5A5]">
          {{ errorMessage || "Authorization could not be completed." }}
        </div>
        <div class="flex justify-end gap-2">
          <button
            type="button"
            class="cs-btn cs-btn-ghost min-h-[44px] sm:min-h-0 sm:h-9 px-3 text-[12px]"
            @click="handleClose"
          >
            Close
          </button>
          <button
            type="button"
            class="cs-btn cs-btn-primary min-h-[44px] sm:min-h-0 sm:h-9 px-3.5 text-[12px]"
            @click="startFlow"
          >
            <RefreshCw class="h-3.5 w-3.5" />
            <span>Retry</span>
          </button>
        </div>
      </div>
    </div>
  </AppModal>
</template>
