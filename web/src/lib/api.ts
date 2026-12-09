export interface ApiErrorShape {
  error?:
    | {
        message?: string;
        code?: string;
      }
    | string;
  message?: string;
}

export async function apiFetch<T>(url: string, init?: RequestInit): Promise<T> {
  const headers = new Headers(init?.headers);
  if (init?.body && !headers.has("Content-Type")) {
    headers.set("Content-Type", "application/json");
  }

  const res = await fetch(url, {
    ...init,
    headers,
    credentials: "include",
  });

  const text = await res.text();
  let data: unknown = null;
  if (text) {
    try {
      data = JSON.parse(text);
    } catch {
      data = text;
    }
  }

  if (!res.ok) {
    if (res.status === 401 && !url.startsWith("/api/auth/") && typeof window !== "undefined") {
      if (!window.location.pathname.startsWith("/login")) {
        const redir = encodeURIComponent(window.location.pathname + window.location.search);
        window.location.replace(`/login?redirect=${redir}`);
      }
    }
    const errObj = (typeof data === "object" && data !== null ? data : {}) as ApiErrorShape;
    const errStr = typeof errObj.error === "string" ? errObj.error : errObj.error?.message;
    const message = errStr || errObj.message || `HTTP ${res.status}`;
    throw new Error(message);
  }

  return data as T;
}

export interface ProviderStrategyCfg {
  fallbackStrategy?: string;
  stickyRoundRobinLimit?: number;
  proxyPoolId?: string;
  rotateStrategy?: string;
}

export interface ProviderOverrideCfg {
  headers?: Record<string, string>;
  connectTimeoutMs?: number;
  baseUrl?: string;
}

export interface GatewaySettings {
  requireLogin: boolean;
  requireApiKey: boolean;
  accountStrategy: string;
  stickyRoundRobinLimit: number;
  comboStrategy: string;
  comboStickyRoundRobinLimit: number;
  autoPruneDeadConnections?: boolean;
  autoPruneExpiredKeys?: boolean;
  cacheAffinityEnabled: boolean;
  rtkEnabled?: boolean;
  contextPruningEnabled?: boolean;
  maxMessagesLimit?: number;
  contextPruningLevel?: string;
  semanticCacheEnabled?: boolean;
  semanticCacheTtlSec?: number;
  semanticCacheMaxEntries?: number;
  cavemanEnabled?: boolean;
  cavemanLevel?: string;
  ponytailEnabled?: boolean;
  ponytailLevel?: string;
  guardrailsEnabled?: boolean;
  toolCallFallback?: boolean;
  outboundProxy: string;
  outboundNoProxy: string;
  enableObservability?: boolean;
  observabilityMaxRecords?: number;
  providerStrategies?: Record<string, ProviderStrategyCfg>;
  providerOverrides?: Record<string, ProviderOverrideCfg>;
}

export interface ProxyPoolDTO {
  id: string;
  name: string;
  url: string;
  proxyUrl?: string;
  protocol: string;
  type?: string;
  source?: "manual" | "harvested" | "relay";
  noProxy?: string;
  strictProxy?: boolean;
  egressIp?: string;
  loc?: string;
  isActive: boolean;
  lastLatencyMs: number;
  lastStatus: string;
  testStatus?: string;
  lastError: string;
  lastTestedAt?: string;
  boundCount?: number;
  createdAt: string;
}

export interface HarvestStatusDTO {
  running: boolean;
  loopIntervalMinutes: number;
  targetCount: number;
  lastRunAt?: string;
  lastAdded: number;
  lastTested: number;
  lastMessage: string;
}

export interface AutoScanStatusDTO {
  running: boolean;
  intervalMinutes: number;
  lastRunAt?: string;
  lastScanned: number;
  lastPruned: number;
  lastMessage: string;
}

export interface ShareTokenDTO {
  token: string;
  apiKeyId: string;
  label: string;
  expiresAt?: string;
  createdAt: string;
  lastUsedAt?: string;
}

export interface ApiKeyDTO {
  id: string;
  name: string;
  keyMasked: string;
  keyPrefix: string;
  isActive: boolean;
  tokenLimit: number;
  usedTokens: number;
  resetInterval: string;
  allowedModels: string[];
  rpmLimit: number;
  tpmLimit: number;
  ipWhitelist: string[];
  expiresAt: string | null;
  systemPrompt: string;
  shareTokens?: ShareTokenDTO[];
  createdAt: string;
}

export interface ProviderConnectionDTO {
  id: string;
  provider: string;
  authType: string;
  name: string;
  email?: string;
  priority: number;
  isActive: boolean;
  hasApiKey: boolean;
  apiKeyMasked: string;
  baseUrl?: string;
  proxyUrl?: string;
  proxyPoolId?: string;
  testStatus: string;
  lastError?: string;
  expiresAt?: string;
  cooldownUntil?: string | null;
  providerSpecificData?: Record<string, unknown>;
  createdAt: string;
  updatedAt: string;
}

export interface CatalogProviderDTO {
  id: string;
  name: string;
  defaultBaseUrl: string;
  baseUrl: string;
  wireFormat: string;
  authType: string;
  requiresKey: boolean;
  models: string[];
  description: string;
}

export interface ProviderNodeDTO {
  id: string;
  type: string;
  name: string;
  prefix: string;
  baseUrl: string;
  apiType?: string;
  models: string[];
}

export interface ComboDTO {
  id: string;
  name: string;
  kind: string;
  strategy: "fallback" | "round-robin" | "expiry-first" | "fusion" | string;
  models: string[];
  judgeModel?: string;
  stickyLimit: number;
  contextWindow: number;
  capabilityAutoSwitch: boolean;
  createdAt: string;
  updatedAt: string;
}

export interface ModelCapabilitiesDTO {
  vision?: boolean;
  pdf?: boolean;
  audioInput?: boolean;
  videoInput?: boolean;
  tools?: boolean;
  reasoning?: boolean;
}

export interface ModelPricingDTO {
  inputPer1M?: number;
  outputPer1M?: number;
  cachedPer1M?: number;
}

export interface ModelCatalogDTO {
  id: string;
  provider: string;
  model: string;
  name: string;
  wireFormat?: string;
  contextWindow?: number;
  kind?: string;
  disabled?: boolean;
  capabilities?: ModelCapabilitiesDTO;
  pricing?: ModelPricingDTO;
}

export interface StudioModelDTO {
  id: string;
  name: string;
  target: string;
  systemPrompt?: string;
  description?: string;
  isActive: boolean;
  createdAt?: string;
  updatedAt?: string;
}

export interface ModelOverrideDTO {
  targetModel?: string;
  systemPrompt?: string;
}

export interface UsageTotalsDTO {
  requests: number;
  promptTokens: number;
  completionTokens: number;
  cachedTokens: number;
  totalTokens: number;
  cost: number;
  errors: number;
  avgLatencyMs: number;
}

export interface UsageBreakdownRowDTO {
  key: string;
  label: string;
  requests: number;
  promptTokens: number;
  completionTokens: number;
  cachedTokens: number;
  totalTokens: number;
  cost: number;
  errors: number;
}

export interface UsageDailyPointDTO {
  date: string;
  requests: number;
  totalTokens: number;
  promptTokens: number;
  completionTokens: number;
  cost: number;
}

export interface UsageActiveRequestDTO {
  id: string;
  model: string;
  provider: string;
  account: string;
  count: number;
  startedAt: string;
  status: string;
}

export interface UsageRecentRequestDTO {
  id: string;
  timestamp: string;
  provider: string;
  model: string;
  apiKeyName: string;
  status: number;
  promptTokens: number;
  completionTokens: number;
  cachedTokens: number;
  totalTokens: number;
  cost: number;
  latencyMs: number;
}

export interface UsageTokenSavingsDTO {
  enabled?: boolean;
  entries?: number;
  maxEntries?: number;
  ttlSec?: number;
  hits?: number;
  exactHits?: number;
  semanticHits?: number;
  misses?: number;
  cacheHits?: number;
  cacheMisses?: number;
  savedPromptTokens?: number;
  rtkSavedTokens?: number;
  pruningSavedTokens?: number;
}

export interface UsageStatsResponseDTO {
  period: string;
  totals: UsageTotalsDTO;
  byProvider: UsageBreakdownRowDTO[];
  byModel: UsageBreakdownRowDTO[];
  byApiKey: UsageBreakdownRowDTO[];
  byDay: UsageDailyPointDTO[];
  activeRequests: UsageActiveRequestDTO[];
  recentRequests: UsageRecentRequestDTO[];
  tokenSavings: UsageTokenSavingsDTO;
}

export interface RequestDetailSummaryDTO {
  id: string;
  timestamp: string;
  status: number;
  method: string;
  provider: string;
  model: string;
  requestedModel?: string;
  connectionId?: string;
  latencyMs: number;
  ttftMs: number;
  promptTokens: number;
  completionTokens: number;
  totalTokens: number;
  cost: number;
  error?: string;
}

export interface RequestDetailFullDTO extends RequestDetailSummaryDTO {
  path?: string;
  apiKeyName?: string;
  stream?: boolean;
  sourceFormat?: string;
  targetFormat?: string;
  routeTrace?: string[];
  requestBody?: unknown;
  responseBody?: unknown;
  providerRequest?: unknown;
  responseText?: string;
  thinking?: string;
}

export interface QuotaWindowDTO {
  id: string;
  label: string;
  used: number;
  limit: number;
  remaining: number;
  remainingPercent: number;
  unlimited?: boolean;
  unit?: string;
  resetAt?: string;
}

export interface ProviderQuotaAccountDTO {
  connectionId: string;
  provider: string;
  providerName: string;
  name: string;
  email?: string;
  authType: string;
  isActive: boolean;
  testStatus: string;
  plan?: string;
  fetchedAt: string;
  cached?: boolean;
  error?: string;
  quotas: QuotaWindowDTO[];
}

export interface SupportedQuotaProviderDTO {
  id: string;
  name: string;
}

export interface TeamDTO {
  id: string;
  name: string;
  keyMasked: string;
  apiKeyMasked?: string;
  dailyBudgetUsd: number;
  monthlyBudgetUsd: number;
  dailySpendLimitUsd?: number;
  monthlySpendLimitUsd?: number;
  dailyLimit: number;
  monthlyLimit: number;
  dailySpentUsd?: number;
  monthlySpentUsd?: number;
  rpmLimit: number;
  allowedModels: string[];
  allowedProviders: string[];
  isActive: boolean;
  enabled: boolean;
  description?: string;
  createdAt: string;
}

export interface CustomPluginConfigDTO {
  enabled: boolean;
  models: string[];
  level?: string;
}

export type CustomPluginsMapDTO = Record<string, CustomPluginConfigDTO>;

export interface ModelBypassRuleDTO {
  id: string;
  name: string;
  description?: string;
  enabled: boolean;
  targetType: "all" | "models" | "keys";
  targetModels: string[];
  targetKeys: string[];
  position: "system_dual" | "system_append" | "system_prepend";
  normalizeTriggers: boolean;
  content: string;
  priority: number;
  createdAt?: string;
  updatedAt?: string;
}
