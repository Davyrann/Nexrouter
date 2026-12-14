<script setup lang="ts">
import { computed, reactive, ref, watch } from "vue";
import { Check, ExternalLink } from "@lucide/vue";
import AppModal from "@/components/AppModal.vue";
import AppSelect, { type SelectOption } from "@/components/AppSelect.vue";
import { apiFetch, type ProxyPoolDTO } from "@/lib/api";
import type { XrouterProviderMeta } from "@/data/xrouterProviders";

const props = withDefaults(
  defineProps<{
    open: boolean;
    providerId: string;
    providerName: string;
    meta?: XrouterProviderMeta;
    authModeOverride?: string;
    defaultBaseUrl?: string;
    proxyPools: ProxyPoolDTO[];
    existingNames: string[];
  }>(),
  {
    meta: undefined,
    authModeOverride: "",
    defaultBaseUrl: "",
  },
);

const emit = defineEmits<{
  close: [];
  saved: [];
}>();

const entryMode = ref<"single" | "bulk">("single");
const saving = ref(false);
const validating = ref(false);
const validationResult = ref<"valid" | "invalid" | null>(null);
const validateError = ref("");
const submitError = ref("");

// Single credential form
const form = reactive({
  name: "",
  apiKey: "",
  baseUrl: "",
  ollamaHost: "http://localhost:11434",
  priority: 1,
  proxyPoolId: "",
  proxyUrl: "",
  defaultModel: "",
  region: "",
});

// Special provider specific inputs
const azure = reactive({
  azureEndpoint: "",
  deployment: "",
  apiVersion: "2024-10-21",
  organization: "",
  deploymentMode: "single" as "single" | "pool",
  deploymentNamesText: "",
});

const cloudflare = reactive({
  accountId: "",
});

const geminiCookies = reactive({
  psid: "",
  psidts: "",
  psidcc: "",
});

const grokCookies = reactive({
  sso: "",
  ssoRw: "",
});

// Bulk mode state
const bulkText = ref("");
const bulkSummary = ref<{ added: number; failed: number } | null>(null);

const effectiveAuthType = computed(() => {
  if (props.authModeOverride) return props.authModeOverride;
  return props.meta?.authType || "apikey";
});

const isCookie = computed(() => effectiveAuthType.value === "cookie");
const isAzure = computed(() => props.providerId === "azure");
const isCloudflare = computed(() => props.providerId === "cloudflare-ai");
const isOllamaLocal = computed(() => props.providerId === "ollama-local");
const isGeminiWeb = computed(() => props.providerId === "gemini-web");
const isGrokWeb = computed(() => props.providerId === "grok-web");
const isXaiApiKey = computed(() => props.providerId === "xai");
const isCompatible = computed(
  () =>
    props.providerId.startsWith("openai-compatible-") ||
    props.providerId.startsWith("anthropic-compatible-") ||
    props.providerId.startsWith("custom-"),
);

const regionOptions = computed<SelectOption[]>(() =>
  (props.meta?.regions || []).map((r) => ({
    value: r.id,
    label: r.name || r.label || r.id,
  })),
);

const proxyOptions = computed<SelectOption[]>(() => [
  { value: "", label: "None / Direct" },
  ...props.proxyPools.map((p) => ({ value: p.id, label: p.name, description: p.url })),
]);

const credentialLabel = computed(() => {
  if (props.providerId === "qoder" || props.providerId === "qoder-cn") return "Personal Access Token";
  if (isCookie.value) return "Session Cookie / Token";
  return "API Key";
});

watch(
  () => props.open,
  (isOpen) => {
    if (!isOpen) return;
    entryMode.value = "single";
    validationResult.value = null;
    validateError.value = "";
    submitError.value = "";
    bulkText.value = "";
    bulkSummary.value = null;
    form.name = `${props.providerName} ${props.existingNames.length + 1}`;
    form.apiKey = "";
    form.baseUrl = props.defaultBaseUrl || "";
    form.ollamaHost = "http://localhost:11434";
    form.priority = 1;
    form.proxyPoolId = "";
    form.proxyUrl = "";
    form.defaultModel = "";
    form.region = props.meta?.defaultRegion || props.meta?.regions?.[0]?.id || "";
    azure.azureEndpoint = "";
    azure.deployment = "";
    azure.apiVersion = "2024-10-21";
    azure.organization = "";
    azure.deploymentMode = "single";
    azure.deploymentNamesText = "";
    cloudflare.accountId = "";
    geminiCookies.psid = "";
    geminiCookies.psidts = "";
    geminiCookies.psidcc = "";
    grokCookies.sso = "";
    grokCookies.ssoRw = "";
  },
);

function syncGeminiCookie(psidRaw: string, psidtsRaw: string, psidccRaw: string) {
  // Auto-split pasted full cookie string from field 1.
  if (psidRaw.includes("__Secure-1PSID=")) {
    const m1 = psidRaw.match(/__Secure-1PSID=([^;]+)/);
    const m2 = psidRaw.match(/__Secure-1PSIDTS=([^;]+)/);
    const m3 = psidRaw.match(/__Secure-1PSIDCC=([^;]+)/);
    if (m1) geminiCookies.psid = m1[1].trim();
    if (m2) geminiCookies.psidts = m2[1].trim();
    if (m3) geminiCookies.psidcc = m3[1].trim();
  } else {
    geminiCookies.psid = psidRaw;
    geminiCookies.psidts = psidtsRaw;
    geminiCookies.psidcc = psidccRaw;
  }
  const parts: string[] = [];
  if (geminiCookies.psid.trim()) parts.push(`__Secure-1PSID=${geminiCookies.psid.trim()}`);
  if (geminiCookies.psidts.trim()) parts.push(`__Secure-1PSIDTS=${geminiCookies.psidts.trim()}`);
  if (geminiCookies.psidcc.trim()) parts.push(`__Secure-1PSIDCC=${geminiCookies.psidcc.trim()}`);
  form.apiKey = parts.join("; ");
}

function syncGrokCookie(ssoRaw: string, ssoRwRaw: string) {
  if (ssoRaw.includes("sso=")) {
    const m1 = ssoRaw.match(/(?:^|;\s*)sso=([^;]+)/);
    const m2 = ssoRaw.match(/sso-rw=([^;]+)/);
    if (m1) grokCookies.sso = m1[1].trim();
    if (m2) grokCookies.ssoRw = m2[1].trim();
  } else {
    grokCookies.sso = ssoRaw;
    grokCookies.ssoRw = ssoRwRaw;
  }
  const parts: string[] = [];
  if (grokCookies.sso.trim()) parts.push(`sso=${grokCookies.sso.trim()}`);
  if (grokCookies.ssoRw.trim()) parts.push(`sso-rw=${grokCookies.ssoRw.trim()}`);
  form.apiKey = parts.join("; ");
}

function buildSpecificData(): Record<string, unknown> {
  const psd: Record<string, unknown> = {};
  if (form.region) psd.region = form.region;
  if (isOllamaLocal.value) psd.baseUrl = form.ollamaHost.trim() || "http://localhost:11434";
  if (isCloudflare.value) psd.accountId = cloudflare.accountId.trim();
  if (isAzure.value) {
    psd.azureEndpoint = azure.azureEndpoint.trim();
    psd.deployment = azure.deployment.trim();
    psd.apiVersion = azure.apiVersion.trim() || "2024-10-21";
    psd.organization = azure.organization.trim();
    if (azure.deploymentMode === "pool") {
      psd.deploymentMode = "pool";
      psd.deploymentNames = azure.deploymentNamesText
        .split(/[\n,]/)
        .map((s) => s.trim())
        .filter(Boolean);
    }
  }
  if (isCompatible.value && form.defaultModel.trim()) {
    psd.defaultModel = form.defaultModel.trim();
  }
  return psd;
}

async function runValidate() {
  validating.value = true;
  validationResult.value = null;
  validateError.value = "";
  try {
    const res = await apiFetch<{ valid: boolean; error?: string | null }>("/api/providers/validate", {
      method: "POST",
      body: JSON.stringify({
        provider: props.providerId,
        apiKey: form.apiKey.trim(),
        providerSpecificData: buildSpecificData(),
      }),
    });
    validationResult.value = res.valid ? "valid" : "invalid";
    validateError.value = res.error || "";
  } catch (err) {
    validationResult.value = "invalid";
    validateError.value = err instanceof Error ? err.message : "Validation failed";
  } finally {
    validating.value = false;
  }
}

const canSaveSingle = computed(() => {
  if (saving.value) return false;
  if (!isOllamaLocal.value && !form.apiKey.trim()) return false;
  if (isCloudflare.value && !cloudflare.accountId.trim()) return false;
  if (isAzure.value && (!azure.azureEndpoint.trim() || !azure.deployment.trim())) return false;
  return true;
});

async function submitSingle() {
  if (!canSaveSingle.value) return;
  saving.value = true;
  submitError.value = "";
  try {
    const psd = buildSpecificData();
    const resolvedBaseUrl = isOllamaLocal.value
      ? form.ollamaHost.trim() || "http://localhost:11434"
      : form.baseUrl.trim() || undefined;

    await apiFetch("/api/providers", {
      method: "POST",
      body: JSON.stringify({
        provider: props.providerId,
        authType: isCookie.value ? "cookie" : "apikey",
        name: form.name.trim() || props.providerName,
        apiKey: form.apiKey.trim(),
        baseUrl: resolvedBaseUrl,
        priority: Number(form.priority) || 1,
        proxyPoolId: form.proxyPoolId || undefined,
        proxyUrl: form.proxyUrl.trim() || undefined,
        testStatus: validationResult.value === "valid" ? "active" : undefined,
        providerSpecificData: Object.keys(psd).length ? psd : undefined,
      }),
    });
    emit("saved");
    emit("close");
  } catch (err) {
    submitError.value = err instanceof Error ? err.message : "Failed to save connection";
  } finally {
    saving.value = false;
  }
}

async function submitBulk() {
  const lines = bulkText.value
    .split("\n")
    .map((l) => l.trim())
    .filter((l) => l && !l.startsWith("#"));
  if (!lines.length || saving.value) return;

  saving.value = true;
  submitError.value = "";
  let added = 0;
  let failed = 0;

  for (let i = 0; i < lines.length; i++) {
    const parts = lines[i].split("|").map((s) => s.trim());
    let name = `${props.providerName} ${props.existingNames.length + i + 1}`;
    let apiKey = parts[0];
    const psd: Record<string, unknown> = form.region ? { region: form.region } : {};

    if (parts.length === 2) {
      name = parts[0] || name;
      apiKey = parts[1];
    } else if (parts.length >= 3 && isCloudflare.value) {
      name = parts[0] || name;
      apiKey = parts[1];
      psd.accountId = parts[2];
    }

    if (!apiKey) {
      failed++;
      continue;
    }

    try {
      await apiFetch("/api/providers", {
        method: "POST",
        body: JSON.stringify({
          provider: props.providerId,
          authType: isCookie.value ? "cookie" : "apikey",
          name,
          apiKey,
          priority: Number(form.priority) || 1,
          proxyPoolId: form.proxyPoolId || undefined,
          providerSpecificData: Object.keys(psd).length ? psd : undefined,
        }),
      });
      added++;
    } catch {
      failed++;
    }
  }

  saving.value = false;
  bulkSummary.value = { added, failed };
  if (added > 0) {
    emit("saved");
  }
}
</script>

<template>
  <AppModal
    :open="open"
    :title="`Add ${providerName} ${credentialLabel}`"
    size="md"
    @close="emit('close')"
  >
    <div class="space-y-4">
      <div class="flex gap-2">
        <button
          type="button"
          :class="[
            'min-h-[44px] sm:min-h-0 sm:h-8 rounded-[6px] px-3 text-[12px] font-medium transition-colors cursor-pointer',
            entryMode === 'single'
              ? 'bg-[#F4F4F5] text-[#09090B] font-semibold'
              : 'border border-[#27272A] bg-[#09090B] text-[#A1A1AA] hover:border-[#3F3F46] hover:text-[#FAFAFA]',
          ]"
          @click="entryMode = 'single'"
        >
          Single
        </button>
        <button
          type="button"
          :class="[
            'min-h-[44px] sm:min-h-0 sm:h-8 rounded-[6px] px-3 text-[12px] font-medium transition-colors cursor-pointer',
            entryMode === 'bulk'
              ? 'bg-[#F4F4F5] text-[#09090B] font-semibold'
              : 'border border-[#27272A] bg-[#09090B] text-[#A1A1AA] hover:border-[#3F3F46] hover:text-[#FAFAFA]',
          ]"
          @click="entryMode = 'bulk'"
        >
          Bulk Add
        </button>
      </div>

      <!-- Bulk Mode -->
      <div v-if="entryMode === 'bulk'" class="space-y-3">
        <p class="text-[12px] text-[#71717A]">
          <template v-if="isCloudflare">
            One entry per line: <code class="font-mono text-[#D4D4D8]">name|apiKey|accountId</code> or <code class="font-mono text-[#D4D4D8]">apiKey</code>.
          </template>
          <template v-else>
            One entry per line: <code class="font-mono text-[#D4D4D8]">name|key</code> or <code class="font-mono text-[#D4D4D8]">key</code>.
          </template>
        </p>
        <textarea
          v-model="bulkText"
          rows="6"
          :placeholder="isCloudflare ? 'Account 1|cf_token_1|acct_123' : 'Production|sk-...'"
          class="cs-input w-full p-3 text-[12px] font-mono placeholder:text-[#52525B]"
        />
        <div
          v-if="bulkSummary"
          class="rounded-[6px] border border-[#27272A] bg-[#09090B] px-3 py-2 text-[12px] text-[#22C55E]"
        >
          Added {{ bulkSummary.added }} credentials<span v-if="bulkSummary.failed > 0">, {{ bulkSummary.failed }} failed</span>.
        </div>
        <div class="flex justify-end gap-2 pt-1">
          <button
            type="button"
            class="cs-btn cs-btn-ghost min-h-[44px] sm:min-h-0 sm:h-9 px-3 text-[12px]"
            @click="emit('close')"
          >
            Close
          </button>
          <button
            type="button"
            class="cs-btn cs-btn-primary min-h-[44px] sm:min-h-0 sm:h-9 px-4 text-[12px]"
            :disabled="saving || !bulkText.trim()"
            @click="submitBulk"
          >
            {{ saving ? "Adding..." : "Add All Keys" }}
          </button>
        </div>
      </div>

      <!-- Single Mode -->
      <form v-else class="space-y-3.5" @submit.prevent="submitSingle">
        <label class="block space-y-1.5">
          <span class="text-[12px] font-medium text-[#D4D4D8]">Name</span>
          <input
            v-model="form.name"
            type="text"
            placeholder="Production Key"
            class="cs-input min-h-[44px] sm:min-h-0 sm:h-9 w-full px-3 text-[13px]"
          />
        </label>

        <!-- Ollama Local Host -->
        <div v-if="isOllamaLocal" class="space-y-1.5">
          <span class="text-[12px] font-medium text-[#D4D4D8]">Ollama Host URL</span>
          <div class="flex gap-2">
            <input
              v-model="form.ollamaHost"
              type="text"
              placeholder="http://localhost:11434"
              class="cs-input min-h-[44px] sm:min-h-0 sm:h-9 flex-1 px-3 text-[12px] font-mono"
            />
            <button
              type="button"
              class="cs-btn cs-btn-secondary min-h-[44px] sm:min-h-0 sm:h-9 px-3 text-[12px]"
              :disabled="validating || saving"
              @click="runValidate"
            >
              {{ validating ? "Checking..." : "Check" }}
            </button>
          </div>
        </div>

        <!-- Gemini Web 3-Cookie Input -->
        <div v-else-if="isGeminiWeb" class="space-y-2.5 rounded-[8px] border border-[#27272A] bg-[#09090B] p-3.5">
          <div class="flex items-center justify-between">
            <span class="text-[12px] font-semibold text-[#FAFAFA]">Google Gemini Web Cookies</span>
            <span class="text-[11px] text-[#71717A]">Auto-splits pasted string</span>
          </div>
          <label class="block space-y-1">
            <span class="text-[11px] font-mono text-[#D4D4D8]">1. __Secure-1PSID *</span>
            <input
              :value="geminiCookies.psid"
              type="text"
              placeholder="g.a000... or paste full Cookie header"
              class="cs-input min-h-[44px] sm:min-h-0 sm:h-9 w-full px-3 text-[12px] font-mono"
              @input="syncGeminiCookie(($event.target as HTMLInputElement).value, geminiCookies.psidts, geminiCookies.psidcc)"
            />
          </label>
          <label class="block space-y-1">
            <span class="text-[11px] font-mono text-[#D4D4D8]">2. __Secure-1PSIDTS *</span>
            <input
              :value="geminiCookies.psidts"
              type="text"
              placeholder="sidts-..."
              class="cs-input min-h-[44px] sm:min-h-0 sm:h-9 w-full px-3 text-[12px] font-mono"
              @input="syncGeminiCookie(geminiCookies.psid, ($event.target as HTMLInputElement).value, geminiCookies.psidcc)"
            />
          </label>
          <div class="space-y-1">
            <span class="text-[11px] font-mono text-[#71717A]">3. __Secure-1PSIDCC (Optional)</span>
            <div class="flex gap-2">
              <input
                :value="geminiCookies.psidcc"
                type="text"
                placeholder="AKEy..."
                class="cs-input min-h-[44px] sm:min-h-0 sm:h-9 flex-1 px-3 text-[12px] font-mono"
                @input="syncGeminiCookie(geminiCookies.psid, geminiCookies.psidts, ($event.target as HTMLInputElement).value)"
              />
              <button
                type="button"
                class="cs-btn cs-btn-secondary min-h-[44px] sm:min-h-0 sm:h-9 px-3 text-[12px]"
                :disabled="!form.apiKey.trim() || validating"
                @click="runValidate"
              >
                {{ validating ? "Checking..." : "Check" }}
              </button>
            </div>
          </div>
        </div>

        <!-- Grok Web 2-Cookie Input -->
        <div v-else-if="isGrokWeb" class="space-y-2.5 rounded-[8px] border border-[#27272A] bg-[#09090B] p-3.5">
          <span class="block text-[12px] font-semibold text-[#FAFAFA]">Grok Web Session Cookies</span>
          <label class="block space-y-1">
            <span class="text-[11px] font-mono text-[#D4D4D8]">1. sso *</span>
            <input
              :value="grokCookies.sso"
              type="text"
              placeholder="Paste sso cookie value"
              class="cs-input min-h-[44px] sm:min-h-0 sm:h-9 w-full px-3 text-[12px] font-mono"
              @input="syncGrokCookie(($event.target as HTMLInputElement).value, grokCookies.ssoRw)"
            />
          </label>
          <div class="space-y-1">
            <span class="text-[11px] font-mono text-[#71717A]">2. sso-rw (Optional)</span>
            <div class="flex gap-2">
              <input
                :value="grokCookies.ssoRw"
                type="text"
                placeholder="Paste sso-rw cookie value"
                class="cs-input min-h-[44px] sm:min-h-0 sm:h-9 flex-1 px-3 text-[12px] font-mono"
                @input="syncGrokCookie(grokCookies.sso, ($event.target as HTMLInputElement).value)"
              />
              <button
                type="button"
                class="cs-btn cs-btn-secondary min-h-[44px] sm:min-h-0 sm:h-9 px-3 text-[12px]"
                :disabled="!form.apiKey.trim() || validating"
                @click="runValidate"
              >
                {{ validating ? "Checking..." : "Check" }}
              </button>
            </div>
          </div>
        </div>

        <!-- Standard API Key / Cookie input with Check -->
        <div v-else class="space-y-1.5">
          <div class="flex items-center justify-between">
            <span class="text-[12px] font-medium text-[#D4D4D8]">{{ credentialLabel }}</span>
            <a
              v-if="meta?.apiKeyUrl"
              :href="meta.apiKeyUrl"
              target="_blank"
              rel="noopener noreferrer"
              class="inline-flex items-center gap-1 text-[11px] text-[#A1A1AA] hover:text-[#FAFAFA] hover:underline"
            >
              <span>Get Key</span>
              <ExternalLink class="h-3 w-3" />
            </a>
          </div>
          <div class="flex gap-2">
            <input
              v-model="form.apiKey"
              :type="isCookie ? 'text' : 'password'"
              :placeholder="isCookie ? 'Paste session cookie or token...' : 'sk-...'"
              class="cs-input min-h-[44px] sm:min-h-0 sm:h-9 flex-1 px-3 text-[12px] font-mono"
            />
            <button
              type="button"
              class="cs-btn cs-btn-secondary min-h-[44px] sm:min-h-0 sm:h-9 px-3 text-[12px]"
              :disabled="!form.apiKey.trim() || validating || saving"
              @click="runValidate"
            >
              {{ validating ? "Checking..." : "Check" }}
            </button>
          </div>
        </div>

        <p v-if="isXaiApiKey" class="text-[12px] text-[#71717A]">
          Use a direct xAI API key from console.x.ai instead of Grok Build OAuth.
        </p>
        <p v-if="isCookie && meta?.authHint" class="text-[12px] text-[#71717A]">
          {{ meta.authHint }}
        </p>

        <!-- Validation feedback -->
        <div v-if="validationResult" class="flex items-center gap-2 text-[12px]">
          <span
            :class="[
              'inline-flex items-center gap-1 rounded-[4px] border px-2 py-0.5 font-mono text-[11px] font-medium',
              validationResult === 'valid'
                ? 'border-[#27272A] bg-[#18181B] text-[#22C55E]'
                : 'border-[#7F1D1D] bg-[#450A0A]/40 text-[#FCA5A5]',
            ]"
          >
            <Check v-if="validationResult === 'valid'" class="h-3 w-3" />
            {{ validationResult === "valid" ? "valid" : "invalid" }}
          </span>
          <span v-if="validateError" class="text-[#FCA5A5]">{{ validateError }}</span>
        </div>

        <!-- Region selector (Xiaomi Tokenplan) -->
        <div v-if="regionOptions.length > 0" class="space-y-1.5">
          <span class="text-[12px] font-medium text-[#D4D4D8]">Region</span>
          <AppSelect v-model="form.region" :options="regionOptions" full-width surface="elevated" />
        </div>

        <!-- Cloudflare AI Account ID -->
        <div v-if="isCloudflare" class="rounded-[8px] border border-[#27272A] bg-[#09090B] p-3.5 space-y-2">
          <span class="text-[12px] font-semibold text-[#FAFAFA]">Cloudflare Workers AI</span>
          <label class="block space-y-1">
            <span class="text-[11px] text-[#71717A]">Account ID *</span>
            <input
              v-model="cloudflare.accountId"
              type="text"
              placeholder="abc123def456..."
              class="cs-input min-h-[44px] sm:min-h-0 sm:h-9 w-full px-3 text-[12px] font-mono"
            />
          </label>
        </div>

        <!-- Azure OpenAI Fields -->
        <div v-if="isAzure" class="rounded-[8px] border border-[#27272A] bg-[#09090B] p-3.5 space-y-2.5">
          <span class="text-[12px] font-semibold text-[#FAFAFA]">Azure OpenAI Configuration</span>
          <label class="block space-y-1">
            <span class="text-[11px] text-[#71717A]">Azure Endpoint *</span>
            <input
              v-model="azure.azureEndpoint"
              type="text"
              placeholder="https://your-resource.openai.azure.com"
              class="cs-input min-h-[44px] sm:min-h-0 sm:h-9 w-full px-3 text-[12px] font-mono"
            />
          </label>
          <div class="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
            <label class="block space-y-1">
              <span class="text-[11px] text-[#71717A]">Deployment Name *</span>
              <input
                v-model="azure.deployment"
                type="text"
                placeholder="gpt-4o"
                class="cs-input min-h-[44px] sm:min-h-0 sm:h-9 w-full px-3 text-[12px] font-mono"
              />
            </label>
            <label class="block space-y-1">
              <span class="text-[11px] text-[#71717A]">API Version</span>
              <input
                v-model="azure.apiVersion"
                type="text"
                placeholder="2024-10-21"
                class="cs-input min-h-[44px] sm:min-h-0 sm:h-9 w-full px-3 text-[12px] font-mono"
              />
            </label>
          </div>
          <label class="block space-y-1">
            <span class="text-[11px] text-[#71717A]">Organization (Optional)</span>
            <input
              v-model="azure.organization"
              type="text"
              placeholder="org-id"
              class="cs-input min-h-[44px] sm:min-h-0 sm:h-9 w-full px-3 text-[12px] font-mono"
            />
          </label>
        </div>

        <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
          <label class="block space-y-1.5">
            <span class="text-[12px] font-medium text-[#D4D4D8]">Priority</span>
            <input
              v-model.number="form.priority"
              type="number"
              min="1"
              class="cs-input min-h-[44px] sm:min-h-0 sm:h-9 w-full px-3 text-[13px] font-mono"
            />
          </label>
          <div class="space-y-1.5">
            <span class="text-[12px] font-medium text-[#D4D4D8]">Proxy Pool</span>
            <AppSelect v-model="form.proxyPoolId" :options="proxyOptions" full-width surface="elevated" />
          </div>
        </div>

        <p v-if="submitError" class="text-[12px] text-[#FCA5A5]">{{ submitError }}</p>

        <div class="flex justify-end gap-2 pt-2">
          <button
            type="button"
            class="cs-btn cs-btn-ghost min-h-[44px] sm:min-h-0 sm:h-9 px-3 text-[12px]"
            @click="emit('close')"
          >
            Cancel
          </button>
          <button
            type="submit"
            class="cs-btn cs-btn-primary min-h-[44px] sm:min-h-0 sm:h-9 px-4 text-[12px]"
            :disabled="!canSaveSingle"
          >
            {{ saving ? "Saving..." : "Save" }}
          </button>
        </div>
      </form>
    </div>
  </AppModal>
</template>
