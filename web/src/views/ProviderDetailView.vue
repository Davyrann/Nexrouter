<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from "vue";
import { useRoute, useRouter } from "vue-router";
import {
  AlertTriangle,
  ArrowLeft,
  Check,
  ChevronDown,
  ChevronUp,
  Copy,
  Cpu,
  ExternalLink,
  Globe,
  KeyRound,
  Pencil,
  Play,
  Plus,
  RefreshCw,
  Trash2,
  Upload,
} from "@lucide/vue";
import {
  apiFetch,
  type CatalogProviderDTO,
  type GatewaySettings,
  type ProviderConnectionDTO,
  type ProviderNodeDTO,
  type ProxyPoolDTO,
} from "@/lib/api";
import { XROUTER_PROVIDERS } from "@/data/xrouterProviders";
import {
  MEDIA_ENGINE_BY_ID,
  findMediaProviderMeta,
  getEngineProviderModels,
  type MediaEngineId,
} from "@/data/mediaEngines";
import { useLiveTopics } from "@/lib/liveSync";
import { parseHexAmbient } from "@/lib/providerAmbient";
import AppModal from "@/components/AppModal.vue";
import AppSelect, { type SelectOption } from "@/components/AppSelect.vue";
import ProviderIcon from "@/components/provider/ProviderIcon.vue";
import OAuthConnectModal from "@/components/provider/OAuthConnectModal.vue";
import AddCredentialModal from "@/components/provider/AddCredentialModal.vue";
import KiroAuthModal from "@/components/provider/KiroAuthModal.vue";
import CursorAuthModal from "@/components/provider/CursorAuthModal.vue";
import ZedAuthModal from "@/components/provider/ZedAuthModal.vue";
import GitLabAuthModal from "@/components/provider/GitLabAuthModal.vue";
import XiaomiMimoAuthModal from "@/components/provider/XiaomiMimoAuthModal.vue";
import AdcodeAuthModal from "@/components/provider/AdcodeAuthModal.vue";
import IFlowCookieModal from "@/components/provider/IFlowCookieModal.vue";
import BulkOAuthImportModal from "@/components/provider/BulkOAuthImportModal.vue";
import NoAuthProxyCard from "@/components/provider/NoAuthProxyCard.vue";
import OAuthRiskNotice from "@/components/provider/OAuthRiskNotice.vue";

interface ModelCatalogItem {
  id: string;
  provider: string;
  model: string;
  name: string;
  disabled?: boolean;
}

const route = useRoute();
const router = useRouter();

const providerId = computed(() => String(route.params.id || ""));

const loading = ref(true);
const hasLoaded = ref(false);
const loadError = ref<string | null>(null);
const actionFeedback = ref<{ type: "success" | "error"; text: string } | null>(null);

const connections = ref<ProviderConnectionDTO[]>([]);
const backendCatalog = ref<CatalogProviderDTO[]>([]);
const providerNodes = ref<ProviderNodeDTO[]>([]);
const proxyPools = ref<ProxyPoolDTO[]>([]);
const settings = ref<GatewaySettings | null>(null);
const catalogModels = ref<ModelCatalogItem[]>([]);
const modelAliases = ref<Record<string, string>>({});
const disabledModelsMap = ref<Record<string, string[]>>({});
const syncedUpstreamModels = ref<string[]>([]);

// Selection & testing
const selectedConnIds = ref<Set<string>>(new Set());
const testingAll = ref(false);
const testingConnId = ref<string | null>(null);
const testResultsByConn = ref<Record<string, { ok: boolean; text: string }>>({});

// Strategy dropdowns
const proxyRotation = ref("none");
const fallbackStrategy = ref("fill-first");

const PROXY_ROTATION_OPTIONS: SelectOption[] = [
  { value: "none", label: "None (per-connection)" },
  { value: "round-robin", label: "Round-robin" },
  { value: "random", label: "Random" },
];

const STRATEGY_OPTIONS: SelectOption[] = [
  { value: "fill-first", label: "Fill first" },
  { value: "round-robin", label: "Round-robin" },
  { value: "least-loaded", label: "Least loaded" },
];

const modelFilter = ref<"all" | "enabled" | "disabled">("all");
const MODEL_FILTER_OPTIONS: SelectOption[] = [
  { value: "all", label: "Models: All" },
  { value: "enabled", label: "Models: Active" },
  { value: "disabled", label: "Models: Disabled" },
];

// Modals state
const showAddConnModal = ref(false);
const showCredentialModal = ref(false);
const credentialAuthOverride = ref("");
const showOAuthModal = ref(false);
const reconnectConnId = ref<string | null>(null);
const showKiroModal = ref(false);
const showCursorModal = ref(false);
const showZedModal = ref(false);
const showGitLabModal = ref(false);
const showXiaomiMimoModal = ref(false);
const showAdcodeModal = ref(false);
const showIFlowCookieModal = ref(false);
const showBulkOAuthModal = ref(false);
const savingConn = ref(false);
const connFormError = ref<string | null>(null);
const editingConn = ref<ProviderConnectionDTO | null>(null);
const connForm = reactive({
  name: "",
  apiKey: "",
  baseUrl: "",
  priority: 1,
  proxyUrl: "",
});

const showEditDetailsModal = ref(false);
const savingDetails = ref(false);
const detailsError = ref<string | null>(null);
const detailsForm = reactive({
  name: "",
  prefix: "",
  baseUrl: "",
  apiType: "chat",
  connectTimeoutMs: "",
});
const API_TYPE_OPTIONS: SelectOption[] = [
  { value: "chat", label: "Chat Completions", description: "/chat/completions" },
  { value: "responses", label: "OpenAI Responses", description: "/responses" },
];

const showProxyModal = ref(false);
const proxyTargetConn = ref<ProviderConnectionDTO | null>(null);
const proxyForm = reactive({
  proxyPoolId: "",
  proxyUrl: "",
});
const savingProxy = ref(false);

const confirmDeleteConn = ref<ProviderConnectionDTO | null>(null);
const confirmDeleteNode = ref(false);
const deletingBusy = ref(false);

// Models input, sync, bulk toggle & per-model test state
const newModelId = ref("");
const addingModel = ref(false);
const importingModels = ref(false);
const bulkTogglingModels = ref(false);
const copiedModelId = ref<string | null>(null);
const testingModelId = ref<string | null>(null);
const modelTestResults = ref<Record<string, { ok: boolean; latencyMs: number; message: string }>>({});

// Resolve provider identity (custom node vs built-in/xrouter)
const customNode = computed(
  () => providerNodes.value.find((n) => n.id === providerId.value) ?? null,
);

const xrouterMeta = computed(
  () => XROUTER_PROVIDERS.find((p) => p.id === providerId.value) ?? null,
);

const mediaProviderMeta = computed(
  () => findMediaProviderMeta(providerId.value),
);

const sourceEngine = computed(() => {
  const raw = typeof route.query.engine === "string" ? (route.query.engine as MediaEngineId) : null;
  return raw && MEDIA_ENGINE_BY_ID[raw] ? MEDIA_ENGINE_BY_ID[raw] : null;
});

const backRouteTarget = computed(() => sourceEngine.value?.path ?? "/provider");
const backRouteLabel = computed(() =>
  sourceEngine.value ? `../${sourceEngine.value.label.toLowerCase()}` : "../providers",
);

const backendMeta = computed(
  () => backendCatalog.value.find((p) => p.id === providerId.value) ?? null,
);

const providerName = computed(
  () =>
    customNode.value?.name ||
    xrouterMeta.value?.name ||
    mediaProviderMeta.value?.name ||
    backendMeta.value?.name ||
    providerId.value,
);

const providerColor = computed(() => {
  if (customNode.value) {
    if (customNode.value.type === "anthropic-compatible") return "#D97757";
    if (/moonshot|kimi/i.test(customNode.value.name || "")) return "#6366F1";
    return "#10A37F";
  }
  return xrouterMeta.value?.color || mediaProviderMeta.value?.color || "#A1A1AA";
});

const sampledDetailRgb = ref<string | null>(null);
const detailAmbientRgb = computed(() => sampledDetailRgb.value || parseHexAmbient(providerColor.value).rgb);

const providerTextIcon = computed(() => {
  if (customNode.value) {
    return customNode.value.type === "anthropic-compatible" ? "AC" : "OC";
  }
  return (
    xrouterMeta.value?.textIcon ||
    mediaProviderMeta.value?.textIcon ||
    providerId.value.slice(0, 2).toUpperCase()
  );
});

const providerIconId = computed(() => {
  if (customNode.value) {
    if (customNode.value.type === "anthropic-compatible") return "custom-anthropic";
    if (/moonshot|kimi/i.test(customNode.value.name || "")) return "custom-moonshot";
    return "custom-openai";
  }
  return providerId.value;
});

const detailsTitle = computed(() => {
  if (customNode.value) {
    return customNode.value.type === "anthropic-compatible"
      ? "Anthropic Compatible Details"
      : "OpenAI Compatible Details";
  }
  return `${providerName.value} Details`;
});

const effectiveBaseUrl = computed(() => {
  if (customNode.value) return customNode.value.baseUrl;
  const overrideUrl = settings.value?.providerOverrides?.[providerId.value]?.baseUrl;
  return (
    overrideUrl ||
    backendMeta.value?.baseUrl ||
    xrouterMeta.value?.baseUrl ||
    mediaProviderMeta.value?.baseUrl ||
    ""
  );
});

const wireFormatLabel = computed(() => {
  if (customNode.value) {
    if (customNode.value.type === "anthropic-compatible") return "Anthropic Messages";
    return customNode.value.apiType === "responses" ? "OpenAI Responses" : "Chat Completions";
  }
  const fmt =
    backendMeta.value?.wireFormat ||
    xrouterMeta.value?.wireFormat ||
    mediaProviderMeta.value?.wireFormat ||
    "openai";
  if (fmt === "claude") return "Anthropic Messages";
  if (fmt === "gemini") return "Google Gemini";
  if (fmt === "ollama") return "Ollama";
  if (fmt === "openai-responses") return "OpenAI Responses";
  if (fmt === "captcha") return "Captcha Solver";
  return "Chat Completions";
});

const defaultAuthType = computed(() => {
  if (customNode.value) return "apikey";
  if (xrouterMeta.value?.authType === "cookie") return "cookie";
  if (xrouterMeta.value?.authType === "oauth") return "oauth";
  if (xrouterMeta.value?.noAuth || mediaProviderMeta.value?.noAuth) return "none";
  return "apikey";
});

const isCompatibleProvider = computed(
  () =>
    Boolean(customNode.value) ||
    providerId.value.startsWith("openai-compatible-") ||
    providerId.value.startsWith("anthropic-compatible-") ||
    providerId.value.startsWith("custom-"),
);

const isFreeNoAuth = computed(
  () =>
    !customNode.value &&
    Boolean(
      xrouterMeta.value?.noAuth ||
        (xrouterMeta.value?.category === "free" && xrouterMeta.value?.authType === "none"),
    ),
);

const authModes = computed(() => xrouterMeta.value?.authModes || []);

const isOAuthProvider = computed(
  () =>
    !isCompatibleProvider.value &&
    (xrouterMeta.value?.authType === "oauth" || authModes.value.includes("oauth")),
);

const supportsApiKeyAuth = computed(
  () =>
    isCompatibleProvider.value ||
    xrouterMeta.value?.authType === "apikey" ||
    xrouterMeta.value?.authType === "cookie" ||
    mediaProviderMeta.value?.authType === "apikey" ||
    authModes.value.includes("apikey") ||
    authModes.value.includes("pat"),
);

const hasDualAuthModes = computed(
  () =>
    isOAuthProvider.value &&
    supportsApiKeyAuth.value &&
    !["gitlab", "xiaomi-mimo", "kiro", "iflow"].includes(providerId.value),
);

const supportsBulkOAuthImport = computed(
  () => providerId.value === "codex" || providerId.value === "grok-cli",
);

const supportsReconnect = computed(() => {
  if (!isOAuthProvider.value) return false;
  return !["kiro", "cursor", "zed", "gitlab", "xiaomi-mimo", "adcode"].includes(providerId.value);
});

const oauthButtonLabel = computed(() => {
  if (hasDualAuthModes.value || providerId.value === "iflow") return "OAuth";
  return `Connect ${providerName.value}`;
});

const apiKeyButtonLabel = computed(() => {
  if (providerId.value === "qoder" || providerId.value === "qoder-cn") return "Personal Access Token";
  if (xrouterMeta.value?.authType === "cookie") return "Add Cookie";
  return "API Key";
});

const primarySingleButtonLabel = computed(() => {
  if (isOAuthProvider.value) return `Connect ${providerName.value}`;
  if (xrouterMeta.value?.authType === "cookie") return "Add Cookie";
  return "Add API Key";
});

const providerConnections = computed(() =>
  connections.value
    .filter((c) => c.provider === providerId.value)
    .sort((a, b) => a.priority - b.priority || a.createdAt.localeCompare(b.createdAt)),
);

const allSelected = computed(
  () =>
    providerConnections.value.length > 0 &&
    providerConnections.value.every((c) => selectedConnIds.value.has(c.id)),
);

const proxyPoolOptions = computed<SelectOption[]>(() => [
  { value: "", label: "Custom URL / None" },
  ...proxyPools.value.map((p) => ({
    value: p.id,
    label: `${p.name} (${p.protocol || "http"})`,
    description: p.url,
  })),
]);

// Build Available Models list for custom node OR built-in provider
interface DisplayModelRow {
  modelId: string;
  qualifiedId: string;
  name: string;
  disabled: boolean;
  removable: boolean;
  fromUpstream?: boolean;
}

const allProviderModels = computed<DisplayModelRow[]>(() => {
  if (customNode.value) {
    const prefix = customNode.value.prefix || customNode.value.id;
    return (customNode.value.models || []).map((m) => ({
      modelId: m,
      qualifiedId: `${prefix}/${m}`,
      name: m,
      disabled: false,
      removable: true,
    }));
  }

  const disabledSet = new Set(
    (disabledModelsMap.value[providerId.value] || []).map((m) => m.toLowerCase()),
  );

  const fromBackend = catalogModels.value
    .filter((m) => m.provider === providerId.value)
    .map((m) => ({
      modelId: m.model,
      qualifiedId: m.id,
      name: m.name || m.model,
      disabled: Boolean(m.disabled) || disabledSet.has(m.model.toLowerCase()),
      removable: false,
    }));

  const existingIds = new Set(fromBackend.map((m) => m.modelId.toLowerCase()));
  const engineCuratedModels = sourceEngine.value
    ? getEngineProviderModels(sourceEngine.value.id, providerId.value).map((m) => m.id)
    : [];
  const mediaFallbackModels = mediaProviderMeta.value?.models.map((m) => m.id) ?? [];
  const seededModels = [
    ...engineCuratedModels,
    ...mediaFallbackModels,
    ...(xrouterMeta.value?.sampleModels || []),
  ];
  const fromXrouter = seededModels
    .filter((m) => {
      const k = m.toLowerCase();
      if (existingIds.has(k)) return false;
      existingIds.add(k);
      return true;
    })
    .map((m) => ({
      modelId: m,
      qualifiedId: `${providerId.value}/${m}`,
      name: m,
      disabled: disabledSet.has(m.toLowerCase()),
      removable: false,
    }));

  const fromUpstream = syncedUpstreamModels.value
    .filter((m) => m && !existingIds.has(m.toLowerCase()))
    .map((m) => {
      existingIds.add(m.toLowerCase());
      return {
        modelId: m,
        qualifiedId: `${providerId.value}/${m}`,
        name: m,
        disabled: disabledSet.has(m.toLowerCase()),
        removable: false,
        fromUpstream: true,
      };
    });

  // Also include aliases pointing to this provider
  const aliasRows: DisplayModelRow[] = [];
  for (const [alias, target] of Object.entries(modelAliases.value)) {
    if (target.startsWith(`${providerId.value}/`)) {
      aliasRows.push({
        modelId: alias,
        qualifiedId: alias,
        name: `Alias -> ${target}`,
        disabled: false,
        removable: true,
      });
    }
  }

  return [...fromBackend, ...fromXrouter, ...fromUpstream, ...aliasRows];
});

const toggleableModels = computed(() =>
  allProviderModels.value.filter((m) => !m.removable),
);
const enabledToggleableCount = computed(
  () => toggleableModels.value.filter((m) => !m.disabled).length,
);
const disabledToggleableCount = computed(
  () => toggleableModels.value.filter((m) => m.disabled).length,
);

const availableModels = computed<DisplayModelRow[]>(() => {
  if (customNode.value) return allProviderModels.value;
  if (modelFilter.value === "enabled") return allProviderModels.value.filter((m) => !m.disabled);
  if (modelFilter.value === "disabled") return allProviderModels.value.filter((m) => m.disabled);
  return allProviderModels.value;
});

let inFlightSilentRefresh: Promise<void> | null = null;

async function refreshAll(silent: boolean) {
  if (silent && inFlightSilentRefresh) {
    return inFlightSilentRefresh;
  }
  const run = (async () => {
    if (!silent && !hasLoaded.value) {
      loading.value = true;
      loadError.value = null;
    }
    try {
      const [provRes, nodesRes, settingsRes, modelsRes, poolsRes] = await Promise.all([
        apiFetch<{ connections?: ProviderConnectionDTO[]; catalog?: CatalogProviderDTO[] }>("/api/providers"),
        apiFetch<{ nodes?: ProviderNodeDTO[] }>("/api/provider-nodes"),
        apiFetch<{ settings: GatewaySettings }>("/api/settings"),
        apiFetch<{
          models?: ModelCatalogItem[];
          aliases?: Record<string, string>;
          disabled?: Record<string, string[]>;
        }>("/api/models"),
        apiFetch<{ pools?: ProxyPoolDTO[]; proxies?: ProxyPoolDTO[] }>("/api/proxy-pools"),
      ]);

      connections.value = provRes.connections ?? [];
      backendCatalog.value = provRes.catalog ?? [];
      providerNodes.value = nodesRes.nodes ?? [];
      settings.value = settingsRes.settings;
      catalogModels.value = modelsRes.models ?? [];
      modelAliases.value = modelsRes.aliases ?? {};
      disabledModelsMap.value = modelsRes.disabled ?? {};
      proxyPools.value = poolsRes.pools ?? poolsRes.proxies ?? [];
      hasLoaded.value = true;
      loadError.value = null;

      const strat = settings.value?.providerStrategies?.[providerId.value];
      proxyRotation.value = strat?.rotateStrategy || "none";
      fallbackStrategy.value = strat?.fallbackStrategy || settings.value?.accountStrategy || "fill-first";
    } catch (err) {
      if (!silent || !hasLoaded.value) {
        loadError.value = err instanceof Error ? err.message : "Gagal memuat detail provider";
      }
    } finally {
      if (!silent) {
        loading.value = false;
      }
    }
  })();

  if (silent) {
    inFlightSilentRefresh = run.finally(() => {
      inFlightSilentRefresh = null;
    });
    return inFlightSilentRefresh;
  }
  return run;
}

async function loadAll() {
  await refreshAll(hasLoaded.value);
}

watch(providerId, () => {
  hasLoaded.value = false;
  selectedConnIds.value = new Set();
  testResultsByConn.value = {};
  modelTestResults.value = {};
  syncedUpstreamModels.value = [];
  actionFeedback.value = null;
  void refreshAll(false);
});

onMounted(() => refreshAll(false));
useLiveTopics(["providers", "nodes", "models", "settings", "proxies", "reconnect"], () => {
  void refreshAll(true);
});

async function saveStrategySettings() {
  if (!settings.value) return;
  try {
    const current = settings.value.providerStrategies ?? {};
    const nextStrategies = {
      ...current,
      [providerId.value]: {
        ...(current[providerId.value] ?? {}),
        rotateStrategy: proxyRotation.value,
        fallbackStrategy: fallbackStrategy.value,
      },
    };
    const res = await apiFetch<{ settings: GatewaySettings }>("/api/settings", {
      method: "PATCH",
      body: JSON.stringify({
        providerStrategies: nextStrategies,
        _reason: `provider.${providerId.value}.strategy`,
      }),
    });
    settings.value = res.settings;
    actionFeedback.value = { type: "success", text: "Strategi routing provider diperbarui." };
  } catch (err) {
    actionFeedback.value = {
      type: "error",
      text: err instanceof Error ? err.message : "Gagal menyimpan strategi provider",
    };
  }
}

function toggleSelectAll() {
  if (allSelected.value) {
    selectedConnIds.value = new Set();
  } else {
    selectedConnIds.value = new Set(providerConnections.value.map((c) => c.id));
  }
}

function toggleSelectConn(id: string) {
  const next = new Set(selectedConnIds.value);
  if (next.has(id)) next.delete(id);
  else next.add(id);
  selectedConnIds.value = next;
}

function openOAuthConnectModal(reconnectId: string | null = null) {
  reconnectConnId.value = reconnectId;
  switch (providerId.value) {
    case "kiro":
      showKiroModal.value = true;
      break;
    case "cursor":
      showCursorModal.value = true;
      break;
    case "zed":
      showZedModal.value = true;
      break;
    case "gitlab":
      showGitLabModal.value = true;
      break;
    case "xiaomi-mimo":
      showXiaomiMimoModal.value = true;
      break;
    case "adcode":
      showAdcodeModal.value = true;
      break;
    default:
      showOAuthModal.value = true;
      break;
  }
}

function openCredentialModal(authOverride = "") {
  credentialAuthOverride.value = authOverride;
  showCredentialModal.value = true;
}

function openAddConnection() {
  if (isOAuthProvider.value) {
    openOAuthConnectModal(null);
    return;
  }
  openCredentialModal("");
}

function openEditConnection(conn: ProviderConnectionDTO) {
  editingConn.value = conn;
  connFormError.value = null;
  connForm.name = conn.name;
  connForm.apiKey = "";
  connForm.baseUrl = conn.baseUrl || "";
  connForm.priority = conn.priority || 1;
  connForm.proxyUrl = conn.proxyUrl || "";
  showAddConnModal.value = true;
}

async function submitConnection() {
  if (!connForm.name.trim()) {
    connFormError.value = "Nama koneksi wajib diisi.";
    return;
  }
  if (!editingConn.value && !xrouterMeta.value?.noAuth && !connForm.apiKey.trim()) {
    connFormError.value = defaultAuthType.value === "cookie" ? "Session cookie wajib diisi." : "API key wajib diisi.";
    return;
  }

  savingConn.value = true;
  connFormError.value = null;
  try {
    if (editingConn.value) {
      const payload: Record<string, unknown> = {
        name: connForm.name.trim(),
        baseUrl: connForm.baseUrl.trim(),
        priority: Math.max(1, Number(connForm.priority) || 1),
        proxyUrl: connForm.proxyUrl.trim(),
      };
      if (connForm.apiKey.trim()) {
        payload.apiKey = connForm.apiKey.trim();
      }
      await apiFetch(`/api/providers/${encodeURIComponent(editingConn.value.id)}`, {
        method: "PUT",
        body: JSON.stringify(payload),
      });
    } else {
      await apiFetch("/api/providers", {
        method: "POST",
        body: JSON.stringify({
          provider: providerId.value,
          authType: defaultAuthType.value,
          name: connForm.name.trim(),
          apiKey: connForm.apiKey.trim(),
          baseUrl: connForm.baseUrl.trim(),
          priority: Math.max(1, Number(connForm.priority) || 1),
          proxyUrl: connForm.proxyUrl.trim(),
          isActive: true,
        }),
      });
    }
    showAddConnModal.value = false;
    await loadAll();
  } catch (err) {
    connFormError.value = err instanceof Error ? err.message : "Gagal menyimpan koneksi";
  } finally {
    savingConn.value = false;
  }
}

async function toggleConnectionActive(conn: ProviderConnectionDTO) {
  const nextActive = !conn.isActive;
  connections.value = connections.value.map((c) =>
    c.id === conn.id ? { ...c, isActive: nextActive } : c,
  );
  try {
    await apiFetch(`/api/providers/${encodeURIComponent(conn.id)}`, {
      method: "PUT",
      body: JSON.stringify({ isActive: nextActive }),
    });
  } catch (err) {
    connections.value = connections.value.map((c) =>
      c.id === conn.id ? { ...c, isActive: !nextActive } : c,
    );
    actionFeedback.value = {
      type: "error",
      text: err instanceof Error ? err.message : "Gagal mengubah status koneksi",
    };
  }
}

async function shiftPriority(conn: ProviderConnectionDTO, delta: -1 | 1) {
  const nextPriority = Math.max(1, (conn.priority || 1) + delta);
  if (nextPriority === conn.priority) return;
  try {
    await apiFetch(`/api/providers/${encodeURIComponent(conn.id)}`, {
      method: "PUT",
      body: JSON.stringify({ priority: nextPriority }),
    });
    await loadAll();
  } catch (err) {
    actionFeedback.value = {
      type: "error",
      text: err instanceof Error ? err.message : "Gagal mengubah prioritas",
    };
  }
}

async function testSingleConnection(conn: ProviderConnectionDTO) {
  testingConnId.value = conn.id;
  try {
    const res = await apiFetch<{ valid?: boolean; ok?: boolean; latencyMs?: number; error?: string }>(
      `/api/providers/${encodeURIComponent(conn.id)}/test`,
      { method: "POST" },
    );
    const ok = Boolean(res.valid ?? res.ok);
    testResultsByConn.value = {
      ...testResultsByConn.value,
      [conn.id]: {
        ok,
        text: ok
          ? `OK${res.latencyMs !== undefined ? ` (${res.latencyMs} ms)` : ""}`
          : res.error || "Test gagal",
      },
    };
    await loadAll();
  } catch (err) {
    testResultsByConn.value = {
      ...testResultsByConn.value,
      [conn.id]: {
        ok: false,
        text: err instanceof Error ? err.message : "Test gagal",
      },
    };
  } finally {
    testingConnId.value = null;
  }
}

async function testConnectionsOneByOne() {
  const targets = providerConnections.value.filter((c) => c.isActive);
  if (targets.length === 0) {
    actionFeedback.value = { type: "error", text: "Tidak ada koneksi aktif untuk diuji." };
    return;
  }
  testingAll.value = true;
  actionFeedback.value = null;
  try {
    const res = await apiFetch<{
      results: Array<{
        connectionId: string;
        valid: boolean;
        latencyMs?: number;
        error?: string;
        message?: string;
      }>;
      summary: { total: number; passed: number; failed: number };
    }>("/api/providers/test-batch", {
      method: "POST",
      body: JSON.stringify({ mode: "provider", providerId: providerId.value }),
    });

    const nextMap = { ...testResultsByConn.value };
    for (const r of res.results || []) {
      nextMap[r.connectionId] = {
        ok: Boolean(r.valid),
        text: r.valid
          ? `OK${r.latencyMs !== undefined ? ` (${r.latencyMs} ms)` : ""}`
          : r.error || r.message || "Test gagal",
      };
    }
    testResultsByConn.value = nextMap;

    const { passed, total } = res.summary || { passed: 0, total: 0 };
    actionFeedback.value = {
      type: passed === total ? "success" : "error",
      text: `Pengujian selesai: ${passed}/${total} koneksi berhasil.`,
    };
    await loadAll();
  } catch (err) {
    actionFeedback.value = {
      type: "error",
      text: err instanceof Error ? err.message : "Gagal menguji koneksi",
    };
  } finally {
    testingAll.value = false;
  }
}

function openProxyModal(conn: ProviderConnectionDTO | null) {
  proxyTargetConn.value = conn;
  proxyForm.proxyPoolId = conn?.proxyPoolId || "";
  proxyForm.proxyUrl = conn?.proxyUrl || "";
  showProxyModal.value = true;
}

async function saveProxyAssignment() {
  const targetIds = proxyTargetConn.value
    ? [proxyTargetConn.value.id]
    : selectedConnIds.value.size > 0
      ? Array.from(selectedConnIds.value)
      : providerConnections.value.map((c) => c.id);

  if (targetIds.length === 0) {
    showProxyModal.value = false;
    return;
  }

  savingProxy.value = true;
  try {
    const res = await apiFetch<{ updated: number }>("/api/providers/apply-proxy", {
      method: "POST",
      body: JSON.stringify({
        providerId: providerId.value,
        connectionIds: targetIds,
        proxyPoolId: proxyForm.proxyPoolId,
        proxyUrl: proxyForm.proxyUrl.trim(),
      }),
    });
    showProxyModal.value = false;
    actionFeedback.value = {
      type: "success",
      text: `Proxy diterapkan ke ${res.updated ?? targetIds.length} koneksi.`,
    };
    await loadAll();
  } catch (err) {
    actionFeedback.value = {
      type: "error",
      text: err instanceof Error ? err.message : "Gagal menerapkan proxy",
    };
  } finally {
    savingProxy.value = false;
  }
}

async function deleteConnection() {
  if (!confirmDeleteConn.value) return;
  deletingBusy.value = true;
  try {
    await apiFetch(`/api/providers/${encodeURIComponent(confirmDeleteConn.value.id)}`, {
      method: "DELETE",
    });
    confirmDeleteConn.value = null;
    await loadAll();
  } catch (err) {
    actionFeedback.value = {
      type: "error",
      text: err instanceof Error ? err.message : "Gagal menghapus koneksi",
    };
  } finally {
    deletingBusy.value = false;
  }
}

function openEditDetails() {
  detailsError.value = null;
  if (customNode.value) {
    detailsForm.name = customNode.value.name;
    detailsForm.prefix = customNode.value.prefix;
    detailsForm.baseUrl = customNode.value.baseUrl;
    detailsForm.apiType = customNode.value.apiType || "chat";
  } else {
    detailsForm.name = providerName.value;
    detailsForm.baseUrl = effectiveBaseUrl.value;
    const timeout = settings.value?.providerOverrides?.[providerId.value]?.connectTimeoutMs;
    detailsForm.connectTimeoutMs = timeout ? String(timeout) : "";
  }
  showEditDetailsModal.value = true;
}

async function saveEditDetails() {
  savingDetails.value = true;
  detailsError.value = null;
  try {
    if (customNode.value) {
      await apiFetch(`/api/provider-nodes/${encodeURIComponent(customNode.value.id)}`, {
        method: "PUT",
        body: JSON.stringify({
          name: detailsForm.name.trim(),
          prefix: detailsForm.prefix.trim(),
          baseUrl: detailsForm.baseUrl.trim(),
          apiType: detailsForm.apiType,
        }),
      });
    } else if (settings.value) {
      const overrides = { ...(settings.value.providerOverrides ?? {}) };
      overrides[providerId.value] = {
        ...(overrides[providerId.value] ?? {}),
        baseUrl: detailsForm.baseUrl.trim(),
        connectTimeoutMs: Number(detailsForm.connectTimeoutMs) || 0,
      };
      await apiFetch("/api/settings", {
        method: "PATCH",
        body: JSON.stringify({
          providerOverrides: overrides,
          _reason: `provider.${providerId.value}.override`,
        }),
      });
    }
    showEditDetailsModal.value = false;
    await loadAll();
  } catch (err) {
    detailsError.value = err instanceof Error ? err.message : "Gagal memperbarui detail provider";
  } finally {
    savingDetails.value = false;
  }
}

async function deleteCustomNode() {
  if (!customNode.value) return;
  deletingBusy.value = true;
  try {
    await apiFetch(`/api/provider-nodes/${encodeURIComponent(customNode.value.id)}`, {
      method: "DELETE",
    });
    confirmDeleteNode.value = false;
    router.push("/provider");
  } catch (err) {
    actionFeedback.value = {
      type: "error",
      text: err instanceof Error ? err.message : "Gagal menghapus custom provider",
    };
  } finally {
    deletingBusy.value = false;
  }
}

async function addModel() {
  const raw = newModelId.value.trim();
  if (!raw) return;
  addingModel.value = true;
  actionFeedback.value = null;
  try {
    if (customNode.value) {
      const existing = customNode.value.models ?? [];
      if (existing.includes(raw)) {
        newModelId.value = "";
        return;
      }
      await apiFetch(`/api/provider-nodes/${encodeURIComponent(customNode.value.id)}`, {
        method: "PUT",
        body: JSON.stringify({ models: [...existing, raw] }),
      });
    } else {
      await apiFetch("/api/models/alias", {
        method: "PUT",
        body: JSON.stringify({
          alias: raw,
          target: `${providerId.value}/${raw}`,
        }),
      });
    }
    newModelId.value = "";
    await refreshAll(true);
  } catch (err) {
    actionFeedback.value = {
      type: "error",
      text: err instanceof Error ? err.message : "Gagal menambahkan model",
    };
  } finally {
    addingModel.value = false;
  }
}

async function removeOrToggleModel(row: DisplayModelRow) {
  try {
    if (customNode.value) {
      const nextModels = (customNode.value.models ?? []).filter((m) => m !== row.modelId);
      await apiFetch(`/api/provider-nodes/${encodeURIComponent(customNode.value.id)}`, {
        method: "PUT",
        body: JSON.stringify({ models: nextModels }),
      });
    } else if (row.removable) {
      await apiFetch(`/api/models/alias?alias=${encodeURIComponent(row.modelId)}`, {
        method: "DELETE",
      });
    } else {
      const res = await apiFetch<{ disabled?: Record<string, string[]> }>("/api/models/disabled", {
        method: "POST",
        body: JSON.stringify({
          provider: providerId.value,
          model: row.modelId,
          disabled: !row.disabled,
        }),
      });
      if (res.disabled) disabledModelsMap.value = res.disabled;
    }
    await refreshAll(true);
  } catch (err) {
    actionFeedback.value = {
      type: "error",
      text: err instanceof Error ? err.message : "Gagal memperbarui model",
    };
  }
}

async function bulkSetModelsDisabled(disabled: boolean) {
  if (customNode.value || bulkTogglingModels.value) return;
  const targets = toggleableModels.value.filter((m) => m.disabled !== disabled);
  if (targets.length === 0) return;

  bulkTogglingModels.value = true;
  actionFeedback.value = null;
  try {
    let latestDisabled: Record<string, string[]> | null = null;
    for (const row of targets) {
      const res = await apiFetch<{ disabled?: Record<string, string[]> }>("/api/models/disabled", {
        method: "POST",
        body: JSON.stringify({
          provider: providerId.value,
          model: row.modelId,
          disabled,
        }),
      });
      if (res.disabled) latestDisabled = res.disabled;
    }
    if (latestDisabled) disabledModelsMap.value = latestDisabled;
    await refreshAll(true);
    actionFeedback.value = {
      type: "success",
      text: disabled
        ? `${targets.length} model dinonaktifkan pada ${providerName.value}.`
        : `${targets.length} model diaktifkan pada ${providerName.value}.`,
    };
  } catch (err) {
    actionFeedback.value = {
      type: "error",
      text: err instanceof Error ? err.message : "Gagal memperbarui status semua model",
    };
  } finally {
    bulkTogglingModels.value = false;
  }
}

async function testSingleModel(row: DisplayModelRow) {
  if (row.disabled || testingModelId.value === row.qualifiedId) return;
  testingModelId.value = row.qualifiedId;
  const started = performance.now();
  try {
    const res = await fetch("/api/dashboard/chat/completions", {
      method: "POST",
      credentials: "include",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({
        model: row.qualifiedId,
        messages: [{ role: "user", content: "Reply with OK" }],
        max_tokens: 8,
        stream: false,
      }),
    });
    const latencyMs = Math.max(1, Math.round(performance.now() - started));
    const rawText = await res.text();

    let errMsg = "";
    if (!res.ok) {
      try {
        const parsed = JSON.parse(rawText) as { error?: { message?: string } | string; message?: string };
        errMsg =
          (typeof parsed.error === "string" ? parsed.error : parsed.error?.message) ||
          parsed.message ||
          `HTTP ${res.status}`;
      } catch {
        errMsg = rawText.trim().slice(0, 140) || `HTTP ${res.status}`;
      }
      modelTestResults.value = {
        ...modelTestResults.value,
        [row.qualifiedId]: { ok: false, latencyMs, message: errMsg },
      };
      return;
    }

    modelTestResults.value = {
      ...modelTestResults.value,
      [row.qualifiedId]: { ok: true, latencyMs, message: "OK" },
    };
  } catch (err) {
    const latencyMs = Math.max(1, Math.round(performance.now() - started));
    modelTestResults.value = {
      ...modelTestResults.value,
      [row.qualifiedId]: {
        ok: false,
        latencyMs,
        message: err instanceof Error ? err.message : "Network error",
      },
    };
  } finally {
    if (testingModelId.value === row.qualifiedId) {
      testingModelId.value = null;
    }
  }
}

async function importFromModelsEndpoint() {
  importingModels.value = true;
  actionFeedback.value = null;
  try {
    if (customNode.value) {
      const res = await apiFetch<{ discovered: number; imported: number }>(
        `/api/provider-nodes/${encodeURIComponent(customNode.value.id)}/import-models`,
        { method: "POST" },
      );
      await refreshAll(true);
      actionFeedback.value = {
        type: "success",
        text: `Sinkronisasi selesai: ditemukan ${res.discovered} model, ${res.imported} model baru ditambahkan.`,
      };
    } else {
      const res = await apiFetch<{ models?: string[]; count?: number }>(
        `/api/providers/${encodeURIComponent(providerId.value)}/fetch-models`,
        { method: "POST" },
      );
      const list = Array.isArray(res.models) ? res.models : [];
      syncedUpstreamModels.value = list;
      actionFeedback.value = {
        type: "success",
        text: `Sinkronisasi selesai: terdeteksi ${res.count ?? list.length} model dari upstream /models.`,
      };
    }
  } catch (err) {
    actionFeedback.value = {
      type: "error",
      text: err instanceof Error ? err.message : "Gagal mengambil daftar model dari upstream",
    };
  } finally {
    importingModels.value = false;
  }
}

async function copyModelId(id: string) {
  try {
    await navigator.clipboard.writeText(id);
    copiedModelId.value = id;
    setTimeout(() => {
      if (copiedModelId.value === id) copiedModelId.value = null;
    }, 1800);
  } catch {
    // Clipboard unavailable
  }
}
</script>

<template>
  <div class="mx-auto w-full max-w-6xl space-y-5">
    <!-- Breadcrumb & Provider Title -->
    <div class="space-y-3">
      <RouterLink
        :to="backRouteTarget"
        class="inline-flex items-center gap-1.5 font-mono text-[12px] font-medium text-[#71717A] hover:text-[#FAFAFA] transition-colors"
      >
        <ArrowLeft class="h-3.5 w-3.5" />
        <span>{{ backRouteLabel }}</span>
      </RouterLink>

      <div class="flex flex-wrap items-center justify-between gap-4">
        <div class="flex items-center gap-3.5 min-w-0">
          <div
            class="flex h-10 w-10 shrink-0 items-center justify-center rounded-[6px] border bg-[#18181B] p-2 transition-all duration-200"
            :style="{
              borderColor: `rgba(${detailAmbientRgb}, 0.36)`,
              backgroundImage: `radial-gradient(circle at 50% 50%, rgba(${detailAmbientRgb}, 0.22), rgba(24, 24, 27, 0.92))`,
              boxShadow: `0 0 22px -5px rgba(${detailAmbientRgb}, 0.52)`,
            }"
          >
            <ProviderIcon
              :provider-id="providerIconId"
              :name="providerName"
              :text-icon="providerTextIcon"
              :color="providerColor"
              :size="24"
              @ambient="(rgb) => { sampledDetailRgb = rgb; }"
            />
          </div>
          <div class="min-w-0">
            <h2 class="font-display truncate text-[20px] font-semibold leading-tight text-[#FAFAFA]">
              {{ providerName }}
            </h2>
            <p class="font-mono text-[11px] text-[#71717A]">
              {{ providerConnections.length }} {{ providerConnections.length === 1 ? "connection" : "connections" }}
            </p>
          </div>
        </div>

        <div
          v-if="xrouterMeta?.website || xrouterMeta?.apiKeyUrl || mediaProviderMeta?.website || mediaProviderMeta?.apiKeyUrl"
          class="flex flex-wrap items-center gap-2"
        >
          <a
            v-if="xrouterMeta?.website || mediaProviderMeta?.website"
            :href="xrouterMeta?.website || mediaProviderMeta?.website"
            target="_blank"
            rel="noopener noreferrer"
            class="cs-btn cs-btn-ghost h-8 px-3 text-[12px]"
          >
            <span>Website</span>
            <ExternalLink class="h-3.5 w-3.5" />
          </a>
          <a
            v-if="xrouterMeta?.apiKeyUrl || mediaProviderMeta?.apiKeyUrl"
            :href="xrouterMeta?.apiKeyUrl || mediaProviderMeta?.apiKeyUrl"
            target="_blank"
            rel="noopener noreferrer"
            class="cs-btn cs-btn-ghost h-8 px-3 text-[12px]"
          >
            <span>Get API Key</span>
            <ExternalLink class="h-3.5 w-3.5" />
          </a>
        </div>
      </div>
    </div>

    <!-- Global Feedback Banner -->
    <div
      v-if="actionFeedback"
      :class="[
        'rounded-[6px] border px-4 py-3 text-[13px]',
        actionFeedback.type === 'success'
          ? 'border-[#27272A] bg-[#111114] text-[#D4D4D8]'
          : 'border-[#7F1D1D] bg-[#450A0A]/40 text-[#FCA5A5]',
      ]"
    >
      {{ actionFeedback.text }}
    </div>

    <div v-if="loading" class="rounded-[8px] border border-[#27272A] bg-[#111114] p-6 font-mono text-[12px] text-[#71717A]">
      Memuat detail provider...
    </div>

    <div
      v-else-if="loadError"
      class="flex items-center justify-between gap-3 rounded-[8px] border border-[#7F1D1D] bg-[#450A0A]/40 px-4 py-3 text-[13px] text-[#FCA5A5]"
    >
      <span>{{ loadError }}</span>
      <button type="button" class="cs-btn cs-btn-ghost h-8 px-3 text-[12px]" @click="loadAll">
        Coba lagi
      </button>
    </div>

    <template v-else>
      <!-- Section 1: Provider Details -->
      <section
        class="relative overflow-hidden rounded-[8px] border border-[#27272A] bg-[#111114] p-4 sm:p-5"
        :style="{
          backgroundImage: `radial-gradient(280px circle at 24px 0px, rgba(${detailAmbientRgb}, 0.11), transparent 72%)`,
          borderColor: `rgba(${detailAmbientRgb}, 0.24)`,
        }"
      >
        <span
          aria-hidden="true"
          class="pointer-events-none absolute inset-0 rounded-[7px] p-[1px]"
          :style="{
            background: `radial-gradient(200px circle at 28px 0px, rgba(${detailAmbientRgb}, 0.6), rgba(${detailAmbientRgb}, 0.16) 48%, transparent 78%)`,
            WebkitMask: 'linear-gradient(#000 0 0) content-box, linear-gradient(#000 0 0)',
            WebkitMaskComposite: 'xor',
            mask: 'linear-gradient(#000 0 0) content-box, linear-gradient(#000 0 0)',
            maskComposite: 'exclude',
          }"
        />
        <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-4">
          <div class="min-w-0 space-y-1">
            <h3 class="font-display text-[15px] font-semibold text-[#FAFAFA]">
              {{ detailsTitle }}
            </h3>
            <p class="truncate text-[12px] font-mono text-[#71717A]">
              {{ wireFormatLabel }} · {{ effectiveBaseUrl || "Default Gateway URL" }}
            </p>
            <p v-if="xrouterMeta?.authHint" class="text-[12px] text-[#A1A1AA] pt-1">
              {{ xrouterMeta.authHint }}
            </p>
          </div>

          <div v-if="!isFreeNoAuth" class="flex flex-wrap items-center gap-2 shrink-0">
            <!-- Dual-mode providers -->
            <template v-if="hasDualAuthModes">
              <button
                type="button"
                class="cs-btn cs-btn-secondary min-h-[44px] sm:min-h-0 sm:h-9 px-3.5 text-[12px]"
                @click="openOAuthConnectModal(null)"
              >
                <KeyRound class="h-3.5 w-3.5" />
                <span>{{ oauthButtonLabel }}</span>
              </button>
              <button
                type="button"
                class="cs-btn cs-btn-primary min-h-[44px] sm:min-h-0 sm:h-9 px-3.5 text-[12px]"
                @click="openCredentialModal('apikey')"
              >
                <Plus class="h-3.5 w-3.5" />
                <span>{{ apiKeyButtonLabel }}</span>
              </button>
            </template>

            <!-- iFlow: OAuth + Cookie -->
            <template v-else-if="providerId === 'iflow'">
              <button
                type="button"
                class="cs-btn cs-btn-primary min-h-[44px] sm:min-h-0 sm:h-9 px-3.5 text-[12px]"
                @click="openOAuthConnectModal(null)"
              >
                <Plus class="h-3.5 w-3.5" />
                <span>OAuth</span>
              </button>
              <button
                type="button"
                class="cs-btn cs-btn-secondary min-h-[44px] sm:min-h-0 sm:h-9 px-3.5 text-[12px]"
                @click="showIFlowCookieModal = true"
              >
                <KeyRound class="h-3.5 w-3.5" />
                <span>Cookie</span>
              </button>
            </template>

            <!-- Codex / Grok CLI: Connect + Bulk JSON Import -->
            <template v-else-if="supportsBulkOAuthImport">
              <button
                type="button"
                class="cs-btn cs-btn-primary min-h-[44px] sm:min-h-0 sm:h-9 px-3.5 text-[12px]"
                @click="openOAuthConnectModal(null)"
              >
                <Plus class="h-3.5 w-3.5" />
                <span>{{ primarySingleButtonLabel }}</span>
              </button>
              <button
                type="button"
                class="cs-btn cs-btn-secondary min-h-[44px] sm:min-h-0 sm:h-9 px-3 text-[12px]"
                @click="showBulkOAuthModal = true"
              >
                <Upload class="h-3.5 w-3.5" />
                <span>Bulk Add</span>
              </button>
            </template>

            <!-- Single mode -->
            <button
              v-else
              type="button"
              class="cs-btn cs-btn-primary min-h-[44px] sm:min-h-0 sm:h-9 px-3.5 text-[12px]"
              @click="openAddConnection"
            >
              <Plus class="h-3.5 w-3.5" />
              <span>{{ primarySingleButtonLabel }}</span>
            </button>

            <button
              type="button"
              class="cs-btn cs-btn-ghost min-h-[44px] sm:min-h-0 sm:h-9 px-3 text-[12px]"
              @click="openEditDetails"
            >
              <Pencil class="h-3.5 w-3.5" />
              <span>Edit</span>
            </button>
            <button
              v-if="customNode"
              type="button"
              class="cs-btn min-h-[44px] sm:min-h-0 sm:h-9 border border-[#7F1D1D] bg-[#450A0A]/40 px-3 text-[12px] text-[#FCA5A5] hover:bg-[#7F1D1D]/50"
              @click="confirmDeleteNode = true"
            >
              <Trash2 class="h-3.5 w-3.5" />
              <span>Delete</span>
            </button>
          </div>

          <div v-else class="flex flex-wrap items-center gap-2 shrink-0">
            <button
              type="button"
              class="cs-btn cs-btn-ghost min-h-[44px] sm:min-h-0 sm:h-9 px-3 text-[12px]"
              @click="openEditDetails"
            >
              <Pencil class="h-3.5 w-3.5" />
              <span>Edit</span>
            </button>
          </div>
        </div>

        <!-- OAuth Risk & Provider Notice Banners -->
        <OAuthRiskNotice
          v-if="isOAuthProvider"
          class="mt-3"
          :extra-note="xrouterMeta?.deprecationNotice"
        />
        <div
          v-else-if="xrouterMeta?.deprecationNotice"
          class="mt-3 flex items-start gap-2.5 rounded-[6px] border border-[#78350F] bg-[#451A03]/30 px-3.5 py-2.5 text-[12px] text-[#FDE68A]"
        >
          <AlertTriangle class="mt-0.5 h-4 w-4 shrink-0 text-[#F59E0B]" />
          <span>{{ xrouterMeta.deprecationNotice }}</span>
        </div>
        <div
          v-if="xrouterMeta?.notice?.text || mediaProviderMeta?.description"
          class="mt-3 rounded-[6px] border border-[#27272A] bg-[#09090B] px-3.5 py-2.5 text-[12px] text-[#A1A1AA]"
        >
          <span>{{ xrouterMeta?.notice?.text || mediaProviderMeta?.description }}</span>
          <a
            v-if="xrouterMeta?.notice?.apiKeyUrl || xrouterMeta?.notice?.signupUrl || mediaProviderMeta?.apiKeyUrl"
            :href="xrouterMeta?.notice?.apiKeyUrl || xrouterMeta?.notice?.signupUrl || mediaProviderMeta?.apiKeyUrl"
            target="_blank"
            rel="noopener noreferrer"
            class="ml-2 text-[#FAFAFA] underline underline-offset-2"
          >
            Open provider console
          </a>
        </div>
      </section>

      <!-- Section 2: No-Auth Proxy Card OR Connections -->
      <NoAuthProxyCard
        v-if="isFreeNoAuth"
        :provider-id="providerId"
        :proxy-pools="proxyPools"
        :settings="settings"
        @updated="(s) => (settings = s)"
      />

      <section v-else class="rounded-[8px] border border-[#27272A] bg-[#111114] p-4 sm:p-5 space-y-4">
        <!-- Header Row: Title + Primary Toolbar Actions -->
        <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-3">
          <div class="flex items-center gap-2">
            <h3 class="font-mono text-[12px] font-semibold uppercase tracking-[0.06em] text-[#FAFAFA]">
              connections
            </h3>
            <span class="font-mono text-[11px] text-[#71717A]">
              ({{ providerConnections.length }})
            </span>
          </div>

          <div class="grid grid-cols-2 sm:flex sm:items-center gap-2">
            <button
              type="button"
              class="cs-btn cs-btn-ghost h-9 px-3 text-[12px]"
              :disabled="providerConnections.length === 0"
              @click="openProxyModal(null)"
            >
              <Globe class="h-3.5 w-3.5 text-[#A1A1AA]" />
              <span>Apply Proxy</span>
            </button>

            <button
              type="button"
              class="cs-btn cs-btn-ghost h-9 px-3 text-[12px]"
              :disabled="testingAll || providerConnections.length === 0"
              @click="testConnectionsOneByOne"
            >
              <RefreshCw :class="['h-3.5 w-3.5 text-[#A1A1AA]', testingAll ? 'animate-spin' : '']" />
              <span>{{ testingAll ? "Testing..." : "Test Connections" }}</span>
            </button>
          </div>
        </div>

        <!-- Routing Controls Strip -->
        <div class="grid gap-3 sm:grid-cols-2 rounded-[6px] border border-[#27272A] bg-[#09090B] p-3.5">
          <div class="space-y-1.5">
            <span class="block font-mono text-[11px] font-medium text-[#71717A]">
              proxy_rotation
            </span>
            <AppSelect
              v-model="proxyRotation"
              :options="PROXY_ROTATION_OPTIONS"
              aria-label="Proxy rotation"
              full-width
              surface="elevated"
              @update:model-value="saveStrategySettings"
            />
          </div>

          <div class="space-y-1.5">
            <span class="block font-mono text-[11px] font-medium text-[#71717A]">
              fallback_strategy
            </span>
            <AppSelect
              v-model="fallbackStrategy"
              :options="STRATEGY_OPTIONS"
              aria-label="Fallback strategy"
              full-width
              surface="elevated"
              @update:model-value="saveStrategySettings"
            />
          </div>
        </div>

        <!-- Select All Row -->
        <div v-if="providerConnections.length > 0" class="flex items-center gap-2.5 px-1">
          <input
            id="select-all-connections"
            type="checkbox"
            :checked="allSelected"
            class="h-4 w-4 rounded-[4px] border-[#3F3F46] bg-[#09090B] accent-[#F4F4F5] cursor-pointer"
            @change="toggleSelectAll"
          />
          <label for="select-all-connections" class="font-mono text-[12px] text-[#A1A1AA] cursor-pointer">
            Select All
          </label>
        </div>

        <!-- Empty State -->
        <div
          v-if="providerConnections.length === 0"
          class="rounded-[6px] border border-dashed border-[#27272A] bg-[#09090B] px-5 py-8 text-center space-y-2"
        >
          <KeyRound class="mx-auto h-5 w-5 text-[#71717A]" />
          <div class="text-[14px] font-medium text-[#FAFAFA]">Belum ada koneksi terdaftar</div>
          <p class="text-[12px] text-[#71717A]">
            Klik tombol <strong class="text-[#D4D4D8]">{{ isOAuthProvider ? oauthButtonLabel : primarySingleButtonLabel }}</strong> di atas untuk menambahkan kredensial pertama.
          </p>
        </div>

        <!-- Connection Rows -->
        <div v-else class="space-y-2">
          <div
            v-for="conn in providerConnections"
            :key="conn.id"
            class="flex flex-col sm:flex-row sm:items-center justify-between gap-3 rounded-[6px] border border-[#27272A] bg-[#09090B] px-4 py-3"
          >
            <div class="flex items-center gap-3 min-w-0">
              <input
                type="checkbox"
                :checked="selectedConnIds.has(conn.id)"
                :aria-label="`Pilih ${conn.name}`"
                class="h-4 w-4 shrink-0 rounded-[4px] border-[#3F3F46] bg-[#111114] accent-[#F4F4F5] cursor-pointer"
                @change="toggleSelectConn(conn.id)"
              />

              <div class="flex flex-col items-center shrink-0">
                <button
                  type="button"
                  class="rounded p-0.5 text-[#71717A] hover:text-[#FAFAFA] cursor-pointer"
                  aria-label="Naikkan prioritas"
                  @click="shiftPriority(conn, -1)"
                >
                  <ChevronUp class="h-3.5 w-3.5" />
                </button>
                <button
                  type="button"
                  class="rounded p-0.5 text-[#71717A] hover:text-[#FAFAFA] cursor-pointer"
                  aria-label="Turunkan prioritas"
                  @click="shiftPriority(conn, 1)"
                >
                  <ChevronDown class="h-3.5 w-3.5" />
                </button>
              </div>

              <div class="flex h-8 w-8 shrink-0 items-center justify-center rounded-[6px] border border-[#27272A] bg-[#18181B] text-[#A1A1AA]">
                <KeyRound class="h-3.5 w-3.5" />
              </div>

              <div class="min-w-0 space-y-1">
                <div class="flex flex-wrap items-center gap-2">
                  <span class="truncate text-[13px] font-semibold text-[#FAFAFA]">{{ conn.name }}</span>
                  <code v-if="conn.apiKeyMasked" class="text-[11px] font-mono text-[#71717A]">
                    {{ conn.apiKeyMasked }}
                  </code>
                </div>

                <div class="flex flex-wrap items-center gap-2 text-[11px]">
                  <span
                    :class="[
                      'inline-flex items-center rounded-[4px] px-2 py-0.5 font-mono',
                      !conn.isActive
                        ? 'cs-ambient-idle'
                        : conn.testStatus === 'error' || conn.testStatus === 'expired'
                          ? 'cs-ambient-err'
                          : 'cs-ambient-ok',
                    ]"
                  >
                    {{ !conn.isActive ? "disabled" : conn.testStatus === "unknown" ? "active" : conn.testStatus }}
                  </span>

                  <span class="font-mono text-[#71717A]">{{ conn.authType === "oauth" ? "oauth" : conn.authType === "cookie" ? "cookie" : "apikey" }}</span>
                  <span class="font-mono text-[#71717A]">#{{ conn.priority || 1 }}</span>

                  <span
                    v-if="conn.proxyUrl || conn.proxyPoolId"
                    class="rounded-[4px] border border-[#27272A] bg-[#111114] px-1.5 py-0.5 font-mono text-[#D4D4D8]"
                  >
                    proxy
                  </span>

                  <span
                    v-if="testResultsByConn[conn.id]"
                    :class="['font-mono', testResultsByConn[conn.id].ok ? 'text-[#22C55E]' : 'text-[#FCA5A5]']"
                  >
                    {{ testResultsByConn[conn.id].text }}
                  </span>
                  <span v-else-if="conn.lastError" class="truncate text-[#FCA5A5]">
                    {{ conn.lastError }}
                  </span>
                </div>
              </div>
            </div>

            <!-- Connection Row Actions -->
            <div class="flex flex-wrap items-center justify-between sm:justify-end gap-2 shrink-0 border-t border-[#1E1E22] pt-2.5 sm:border-t-0 sm:pt-0">
              <div class="flex items-center gap-1">
                <button
                  v-if="conn.authType === 'oauth' && supportsReconnect"
                  type="button"
                  class="inline-flex h-8 items-center gap-1 rounded-[5px] px-2.5 text-[12px] text-[#D4D4D8] hover:bg-[#18181B] hover:text-[#FAFAFA] cursor-pointer"
                  title="Reconnect OAuth Session"
                  @click="openOAuthConnectModal(conn.id)"
                >
                  <RefreshCw class="h-3.5 w-3.5" />
                  <span class="hidden md:inline">Reconnect</span>
                </button>
                <button
                  type="button"
                  class="inline-flex h-8 items-center gap-1 rounded-[5px] px-2.5 text-[12px] text-[#D4D4D8] hover:bg-[#18181B] hover:text-[#FAFAFA] cursor-pointer"
                  title="Test Connection"
                  :disabled="testingConnId === conn.id"
                  @click="testSingleConnection(conn)"
                >
                  <RefreshCw :class="['h-3.5 w-3.5', testingConnId === conn.id ? 'animate-spin' : '']" />
                  <span class="hidden md:inline">Test</span>
                </button>
                <button
                  type="button"
                  class="inline-flex h-8 items-center gap-1 rounded-[5px] px-2.5 text-[12px] text-[#D4D4D8] hover:bg-[#18181B] hover:text-[#FAFAFA] cursor-pointer"
                  @click="openProxyModal(conn)"
                >
                  <Globe class="h-3.5 w-3.5" />
                  <span>Proxy</span>
                </button>
                <button
                  type="button"
                  class="inline-flex h-8 items-center gap-1 rounded-[5px] px-2.5 text-[12px] text-[#D4D4D8] hover:bg-[#18181B] hover:text-[#FAFAFA] cursor-pointer"
                  @click="openEditConnection(conn)"
                >
                  <Pencil class="h-3.5 w-3.5" />
                  <span>Edit</span>
                </button>
                <button
                  type="button"
                  class="inline-flex h-8 items-center gap-1 rounded-[5px] px-2.5 text-[12px] text-[#71717A] hover:bg-[#450A0A]/50 hover:text-[#FCA5A5] cursor-pointer"
                  @click="confirmDeleteConn = conn"
                >
                  <Trash2 class="h-3.5 w-3.5" />
                  <span>Delete</span>
                </button>
              </div>

              <button
                type="button"
                role="switch"
                :aria-label="`Toggle ${conn.name}`"
                :aria-checked="conn.isActive"
                :class="[
                  'relative inline-flex h-5 w-9 shrink-0 items-center rounded-full ring-1 ring-inset transition-colors duration-150 focus:outline-none focus-visible:ring-2 focus-visible:ring-[#71717A] cursor-pointer',
                  conn.isActive ? 'ring-[#F4F4F5] bg-[#F4F4F5]' : 'ring-[#3F3F46] bg-[#18181B]',
                ]"
                @click="toggleConnectionActive(conn)"
              >
                <span
                  :class="[
                    'inline-block h-3.5 w-3.5 rounded-full transition-transform duration-150',
                    conn.isActive ? 'translate-x-[18px] bg-[#09090B]' : 'translate-x-[3px] bg-[#71717A]',
                  ]"
                />
              </button>
            </div>
          </div>
        </div>
      </section>

      <!-- Section 3: Available Models -->
      <section class="rounded-[8px] border border-[#27272A] bg-[#111114] p-4 sm:p-5 space-y-4">
        <div class="flex flex-wrap items-center justify-between gap-3">
          <div class="space-y-1">
            <div class="flex items-center gap-2">
              <h3 class="font-mono text-[12px] font-semibold uppercase tracking-[0.06em] text-[#FAFAFA]">
                models.catalog
              </h3>
              <span class="font-mono text-[11px] text-[#71717A]">({{ availableModels.length }})</span>
            </div>
            <p class="text-[12px] text-[#71717A]">
              {{
                customNode
                  ? "Add compatible models manually or import them from the /models endpoint."
                  : "Manage models for this provider or create custom aliases."
              }}
            </p>
          </div>

          <div class="flex flex-wrap items-center gap-2">
            <button
              type="button"
              class="cs-btn cs-btn-secondary h-8 px-3 text-[12px]"
              :disabled="importingModels"
              @click="importFromModelsEndpoint"
            >
              <RefreshCw :class="['h-3.5 w-3.5 text-[#A1A1AA]', importingModels ? 'animate-spin' : '']" />
              <span>{{ importingModels ? "Syncing..." : "Sync /models" }}</span>
            </button>

            <template v-if="!customNode && toggleableModels.length > 0">
              <button
                type="button"
                class="cs-btn cs-btn-ghost h-8 px-2.5 text-[12px]"
                :disabled="bulkTogglingModels || disabledToggleableCount === 0"
                @click="bulkSetModelsDisabled(false)"
              >
                Enable All
              </button>
              <button
                type="button"
                class="cs-btn cs-btn-ghost h-8 px-2.5 text-[12px]"
                :disabled="bulkTogglingModels || enabledToggleableCount === 0"
                @click="bulkSetModelsDisabled(true)"
              >
                Disable All
              </button>
            </template>

            <AppSelect
              v-if="!customNode"
              v-model="modelFilter"
              :options="MODEL_FILTER_OPTIONS"
              aria-label="Filter status model"
            />
          </div>
        </div>

        <!-- Add Model Row -->
        <form class="flex flex-col sm:flex-row sm:items-end gap-2.5" @submit.prevent="addModel">
          <label class="flex-1 block space-y-1.5">
            <span class="font-mono text-[11px] font-medium text-[#71717A]">
              {{ customNode ? "model_id" : "model_alias" }}
            </span>
            <input
              v-model="newModelId"
              type="text"
              placeholder="gpt-4o"
              class="cs-input h-9 w-full px-3 text-[12px] font-mono placeholder:text-[#52525B]"
            />
          </label>

          <div class="flex items-center gap-2 shrink-0">
            <button
              type="submit"
              class="cs-btn cs-btn-primary h-9 px-4 text-[12px]"
              :disabled="addingModel || !newModelId.trim()"
            >
              <Plus class="h-3.5 w-3.5" />
              <span>Add</span>
            </button>
          </div>
        </form>

        <!-- Models List -->
        <div
          v-if="availableModels.length === 0"
          class="rounded-[6px] border border-dashed border-[#27272A] bg-[#09090B] px-4 py-6 text-center text-[12px] text-[#71717A]"
        >
          Belum ada model terdaftar pada provider ini.
        </div>

        <div v-else class="space-y-2">
          <div
            v-for="m in availableModels"
            :key="m.qualifiedId + m.modelId"
            class="flex flex-col sm:flex-row sm:items-center justify-between gap-3 rounded-[6px] border border-[#27272A] bg-[#09090B] px-4 py-2.5"
          >
            <div class="flex items-center gap-3 min-w-0">
              <div class="flex h-8 w-8 shrink-0 items-center justify-center rounded-[6px] border border-[#27272A] bg-[#18181B] text-[#A1A1AA]">
                <Cpu class="h-3.5 w-3.5" />
              </div>
              <div class="min-w-0 space-y-0.5">
                <div class="flex flex-wrap items-center gap-2">
                  <span
                    :class="[
                      'truncate text-[13px] font-semibold font-mono',
                      m.disabled ? 'text-[#52525B] line-through' : 'text-[#FAFAFA]',
                    ]"
                  >
                    {{ m.modelId }}
                  </span>
                  <span
                    v-if="m.fromUpstream"
                    class="rounded-[4px] border border-[#27272A] bg-[#18181B] px-1.5 py-0.5 font-mono text-[10px] text-[#A1A1AA]"
                  >
                    upstream
                  </span>
                  <span
                    v-if="m.disabled"
                    class="rounded-[4px] border border-[#27272A] bg-[#18181B] px-1.5 py-0.5 font-mono text-[10px] text-[#71717A]"
                  >
                    disabled
                  </span>
                  <span
                    v-if="modelTestResults[m.qualifiedId]"
                    :class="[
                      'inline-flex items-center rounded-[4px] px-2 py-0.5 font-mono text-[10px] tabular-nums',
                      modelTestResults[m.qualifiedId].ok ? 'cs-ambient-ok' : 'cs-ambient-err',
                    ]"
                    :title="modelTestResults[m.qualifiedId].message"
                  >
                    {{
                      modelTestResults[m.qualifiedId].ok
                        ? `OK ${modelTestResults[m.qualifiedId].latencyMs}ms`
                        : `Fail ${modelTestResults[m.qualifiedId].latencyMs}ms`
                    }}
                  </span>
                </div>
                <div class="flex items-center gap-2 text-[11px] font-mono text-[#71717A]">
                  <span class="truncate">{{ m.qualifiedId }}</span>
                  <button
                    type="button"
                    class="inline-flex items-center gap-1 rounded p-0.5 text-[#71717A] hover:text-[#FAFAFA] cursor-pointer"
                    :aria-label="`Salin ${m.qualifiedId}`"
                    @click="copyModelId(m.qualifiedId)"
                  >
                    <Check v-if="copiedModelId === m.qualifiedId" class="h-3.5 w-3.5 text-[#22C55E]" />
                    <Copy v-else class="h-3.5 w-3.5" />
                  </button>
                </div>
                <p
                  v-if="modelTestResults[m.qualifiedId] && !modelTestResults[m.qualifiedId].ok"
                  class="truncate font-mono text-[10px] text-[#FCA5A5]"
                >
                  {{ modelTestResults[m.qualifiedId].message }}
                </p>
              </div>
            </div>

            <div class="flex items-center justify-end gap-1.5 shrink-0">
              <button
                type="button"
                class="cs-btn cs-btn-secondary h-8 px-2.5 text-[12px]"
                :disabled="m.disabled || testingModelId === m.qualifiedId"
                :aria-label="`Test ${m.modelId}`"
                @click="testSingleModel(m)"
              >
                <RefreshCw
                  v-if="testingModelId === m.qualifiedId"
                  class="h-3.5 w-3.5 animate-spin text-[#A1A1AA]"
                />
                <Play v-else class="h-3 w-3 text-[#A1A1AA]" />
                <span>{{ testingModelId === m.qualifiedId ? "Testing..." : "Test" }}</span>
              </button>

              <button
                v-if="m.removable"
                type="button"
                class="inline-flex h-8 w-8 items-center justify-center rounded-[5px] text-[#71717A] hover:bg-[#450A0A]/50 hover:text-[#FCA5A5] cursor-pointer"
                :aria-label="`Hapus ${m.modelId}`"
                @click="removeOrToggleModel(m)"
              >
                <Trash2 class="h-4 w-4" />
              </button>
              <button
                v-else
                type="button"
                class="cs-btn cs-btn-ghost h-8 px-3 text-[12px]"
                :disabled="bulkTogglingModels"
                @click="removeOrToggleModel(m)"
              >
                {{ m.disabled ? "Enable" : "Disable" }}
              </button>
            </div>
          </div>
        </div>
      </section>
    </template>

    <!-- Modal 1: Add / Edit Connection -->
    <AppModal
      :open="showAddConnModal"
      :title="editingConn ? `Edit Connection: ${editingConn.name}` : `Add ${providerName} API Key`"
      subtitle="Kredensial disimpan aman di database SQLite gateway."
      @close="showAddConnModal = false"
    >
      <template #icon>
        <div class="flex h-9 w-9 shrink-0 items-center justify-center rounded-[6px] border border-[#27272A] bg-[#18181B] text-[#FAFAFA]">
          <KeyRound class="h-4 w-4" />
        </div>
      </template>

      <form id="conn-form" class="space-y-4" @submit.prevent="submitConnection">
        <p v-if="connFormError" class="rounded-[6px] border border-[#7F1D1D] bg-[#450A0A]/40 px-3 py-2 text-[13px] text-[#FCA5A5]">
          {{ connFormError }}
        </p>

        <div class="grid gap-3 sm:grid-cols-3">
          <label class="sm:col-span-2 block space-y-1.5">
            <span class="text-[12px] font-medium text-[#D4D4D8]">Connection Name</span>
            <input
              v-model="connForm.name"
              type="text"
              required
              placeholder="Key 1"
              class="cs-input h-9 w-full px-3 text-[13px]"
            />
          </label>
          <label class="block space-y-1.5">
            <span class="text-[12px] font-medium text-[#D4D4D8]">Priority</span>
            <input
              v-model.number="connForm.priority"
              type="number"
              min="1"
              class="cs-input h-9 w-full px-3 font-mono text-[13px]"
            />
          </label>
        </div>

        <label class="block space-y-1.5">
          <span class="text-[12px] font-medium text-[#D4D4D8]">
            {{ editingConn ? "API Key Baru (opsional)" : defaultAuthType === "cookie" ? "Session Cookie" : "API Key / Token" }}
          </span>
          <input
            v-model="connForm.apiKey"
            type="password"
            :required="!editingConn && !xrouterMeta?.noAuth"
            :placeholder="editingConn ? 'Kosongkan jika tidak ingin mengganti' : 'sk-...'"
            class="cs-input h-9 w-full px-3 text-[12px] font-mono"
          />
        </label>

        <div class="grid gap-3 sm:grid-cols-2">
          <label class="block space-y-1.5">
            <span class="text-[12px] font-medium text-[#D4D4D8]">Base URL Override (Opsional)</span>
            <input
              v-model="connForm.baseUrl"
              type="text"
              :placeholder="effectiveBaseUrl || 'https://...'"
              class="cs-input h-9 w-full px-3 text-[12px] font-mono"
            />
          </label>
          <label class="block space-y-1.5">
            <span class="text-[12px] font-medium text-[#D4D4D8]">Outbound Proxy (Opsional)</span>
            <input
              v-model="connForm.proxyUrl"
              type="text"
              placeholder="http://127.0.0.1:7890"
              class="cs-input h-9 w-full px-3 text-[12px] font-mono"
            />
          </label>
        </div>
      </form>

      <template #footer>
        <div class="flex justify-end gap-2">
          <button type="button" class="cs-btn cs-btn-ghost h-9 px-4 text-[12px]" @click="showAddConnModal = false">
            Cancel
          </button>
          <button type="submit" form="conn-form" class="cs-btn cs-btn-primary h-9 px-4 text-[12px]" :disabled="savingConn">
            {{ savingConn ? "Saving..." : editingConn ? "Save Changes" : "Add Key" }}
          </button>
        </div>
      </template>
    </AppModal>

    <!-- Modal 2: Edit Provider Details / Override -->
    <AppModal
      :open="showEditDetailsModal"
      :title="`Edit ${providerName}`"
      subtitle="Perbarui konfigurasi endpoint dan timeout untuk provider ini."
      @close="showEditDetailsModal = false"
    >
      <template #icon>
        <div class="flex h-9 w-9 shrink-0 items-center justify-center rounded-[6px] border border-[#27272A] bg-[#18181B] text-[#FAFAFA]">
          <Pencil class="h-4 w-4" />
        </div>
      </template>

      <form id="edit-details-form" class="space-y-4" @submit.prevent="saveEditDetails">
        <p v-if="detailsError" class="rounded-[6px] border border-[#7F1D1D] bg-[#450A0A]/40 px-3 py-2 text-[13px] text-[#FCA5A5]">
          {{ detailsError }}
        </p>

        <div v-if="customNode" class="grid gap-3 sm:grid-cols-2">
          <label class="block space-y-1.5">
            <span class="text-[12px] font-medium text-[#D4D4D8]">Display Name</span>
            <input
              v-model="detailsForm.name"
              type="text"
              required
              class="cs-input h-9 w-full px-3 text-[13px]"
            />
          </label>
          <label class="block space-y-1.5">
            <span class="text-[12px] font-medium text-[#D4D4D8]">Model Prefix</span>
            <input
              v-model="detailsForm.prefix"
              type="text"
              required
              class="cs-input h-9 w-full px-3 text-[12px] font-mono"
            />
          </label>
        </div>

        <label class="block space-y-1.5">
          <span class="text-[12px] font-medium text-[#D4D4D8]">Base URL</span>
          <input
            v-model="detailsForm.baseUrl"
            type="text"
            class="cs-input h-9 w-full px-3 text-[12px] font-mono"
          />
        </label>

        <div v-if="customNode && customNode.type !== 'anthropic-compatible'" class="space-y-1.5">
          <span class="text-[12px] font-medium text-[#D4D4D8]">API Wire Type</span>
          <AppSelect
            v-model="detailsForm.apiType"
            :options="API_TYPE_OPTIONS"
            aria-label="API Wire Type"
            full-width
            surface="elevated"
          />
        </div>

        <label v-if="!customNode" class="block space-y-1.5">
          <span class="text-[12px] font-medium text-[#D4D4D8]">Connect Timeout (ms, opsional)</span>
          <input
            v-model="detailsForm.connectTimeoutMs"
            type="number"
            min="0"
            placeholder="15000"
            class="cs-input h-9 w-full px-3 font-mono text-[13px]"
          />
        </label>
      </form>

      <template #footer>
        <div class="flex justify-end gap-2">
          <button type="button" class="cs-btn cs-btn-ghost h-9 px-4 text-[12px]" @click="showEditDetailsModal = false">
            Cancel
          </button>
          <button type="submit" form="edit-details-form" class="cs-btn cs-btn-primary h-9 px-4 text-[12px]" :disabled="savingDetails">
            {{ savingDetails ? "Saving..." : "Save Changes" }}
          </button>
        </div>
      </template>
    </AppModal>

    <!-- Modal 3: Apply / Assign Proxy -->
    <AppModal
      :open="showProxyModal"
      :title="proxyTargetConn ? `Proxy: ${proxyTargetConn.name}` : 'Apply Proxy to Connections'"
      subtitle="Pilih proxy pool atau masukkan URL proxy keluar."
      @close="showProxyModal = false"
    >
      <template #icon>
        <div class="flex h-9 w-9 shrink-0 items-center justify-center rounded-[6px] border border-[#27272A] bg-[#18181B] text-[#FAFAFA]">
          <Globe class="h-4 w-4" />
        </div>
      </template>

      <form id="proxy-form" class="space-y-4" @submit.prevent="saveProxyAssignment">
        <div class="space-y-1.5">
          <span class="text-[12px] font-medium text-[#D4D4D8]">Proxy Pool</span>
          <AppSelect
            v-model="proxyForm.proxyPoolId"
            :options="proxyPoolOptions"
            aria-label="Pilih Proxy Pool"
            full-width
            surface="elevated"
          />
        </div>

        <label class="block space-y-1.5">
          <span class="text-[12px] font-medium text-[#D4D4D8]">Direct Proxy URL (Opsional)</span>
          <input
            v-model="proxyForm.proxyUrl"
            type="text"
            placeholder="http://user:pass@127.0.0.1:7890"
            class="cs-input h-9 w-full px-3 text-[12px] font-mono"
          />
        </label>
      </form>

      <template #footer>
        <div class="flex justify-end gap-2">
          <button type="button" class="cs-btn cs-btn-ghost h-9 px-4 text-[12px]" @click="showProxyModal = false">
            Cancel
          </button>
          <button type="submit" form="proxy-form" class="cs-btn cs-btn-primary h-9 px-4 text-[12px]" :disabled="savingProxy">
            {{ savingProxy ? "Applying..." : "Apply Proxy" }}
          </button>
        </div>
      </template>
    </AppModal>

    <!-- Modal 4: Confirm Delete Connection -->
    <AppModal
      :open="confirmDeleteConn !== null"
      title="Hapus Koneksi?"
      :subtitle="confirmDeleteConn?.name"
      size="sm"
      tone="danger"
      @close="confirmDeleteConn = null"
    >
      <template #icon>
        <div class="flex h-9 w-9 shrink-0 items-center justify-center rounded-[6px] border border-[#7F1D1D] bg-[#450A0A]/40 text-[#FCA5A5]">
          <AlertTriangle class="h-4 w-4" />
        </div>
      </template>

      <p class="text-[13px] text-[#D4D4D8]">
        Koneksi <strong>{{ confirmDeleteConn?.name }}</strong> akan dihapus dari provider ini.
      </p>

      <template #footer>
        <div class="flex justify-end gap-2">
          <button type="button" class="cs-btn cs-btn-ghost h-9 px-4 text-[12px]" @click="confirmDeleteConn = null">
            Cancel
          </button>
          <button
            type="button"
            class="cs-btn h-9 border border-[#991B1B] bg-[#DC2626] px-4 text-[12px] text-white hover:bg-[#B91C1C]"
            :disabled="deletingBusy"
            @click="deleteConnection"
          >
            {{ deletingBusy ? "Deleting..." : "Delete" }}
          </button>
        </div>
      </template>
    </AppModal>

    <!-- Modal 5: Confirm Delete Custom Node -->
    <AppModal
      :open="confirmDeleteNode"
      title="Hapus Custom Provider?"
      :subtitle="providerName"
      size="sm"
      tone="danger"
      @close="confirmDeleteNode = false"
    >
      <template #icon>
        <div class="flex h-9 w-9 shrink-0 items-center justify-center rounded-[6px] border border-[#7F1D1D] bg-[#450A0A]/40 text-[#FCA5A5]">
          <AlertTriangle class="h-4 w-4" />
        </div>
      </template>

      <p class="text-[13px] text-[#D4D4D8]">
        Custom provider <strong>{{ providerName }}</strong> beserta konfigurasinya akan dihapus permanen.
      </p>

      <template #footer>
        <div class="flex justify-end gap-2">
          <button type="button" class="cs-btn cs-btn-ghost h-9 px-4 text-[12px]" @click="confirmDeleteNode = false">
            Cancel
          </button>
          <button
            type="button"
            class="cs-btn h-9 border border-[#991B1B] bg-[#DC2626] px-4 text-[12px] text-white hover:bg-[#B91C1C]"
            :disabled="deletingBusy"
            @click="deleteCustomNode"
          >
            {{ deletingBusy ? "Deleting..." : "Delete" }}
          </button>
        </div>
      </template>
    </AppModal>

    <!-- Provider-adaptive Connection Modals -->
    <OAuthConnectModal
      :open="showOAuthModal"
      :provider-id="providerId"
      :provider-name="providerName"
      :reconnect-connection-id="reconnectConnId"
      @close="showOAuthModal = false; reconnectConnId = null"
      @success="loadAll"
    />

    <AddCredentialModal
      :open="showCredentialModal"
      :provider-id="providerId"
      :provider-name="providerName"
      :meta="xrouterMeta ?? undefined"
      :auth-mode-override="credentialAuthOverride"
      :default-base-url="effectiveBaseUrl"
      :proxy-pools="proxyPools"
      :existing-names="providerConnections.map((c) => c.name)"
      @close="showCredentialModal = false"
      @saved="loadAll"
    />

    <KiroAuthModal
      :open="showKiroModal"
      @close="showKiroModal = false"
      @success="loadAll"
    />

    <CursorAuthModal
      :open="showCursorModal"
      @close="showCursorModal = false"
      @success="loadAll"
    />

    <ZedAuthModal
      :open="showZedModal"
      @close="showZedModal = false"
      @success="loadAll"
    />

    <GitLabAuthModal
      :open="showGitLabModal"
      @close="showGitLabModal = false"
      @success="loadAll"
    />

    <XiaomiMimoAuthModal
      :open="showXiaomiMimoModal"
      @close="showXiaomiMimoModal = false"
      @success="loadAll"
    />

    <AdcodeAuthModal
      :open="showAdcodeModal"
      @close="showAdcodeModal = false"
      @success="loadAll"
    />

    <IFlowCookieModal
      :open="showIFlowCookieModal"
      @close="showIFlowCookieModal = false"
      @success="loadAll"
    />

    <BulkOAuthImportModal
      :open="showBulkOAuthModal"
      :provider-id="providerId === 'grok-cli' ? 'grok-cli' : 'codex'"
      @close="showBulkOAuthModal = false"
      @success="loadAll"
    />
  </div>
</template>
