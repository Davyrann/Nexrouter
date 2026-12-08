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
  cacheAffinityEnabled: boolean;
  outboundProxy: string;
  outboundNoProxy: string;
  providerStrategies?: Record<string, ProviderStrategyCfg>;
  providerOverrides?: Record<string, ProviderOverrideCfg>;
}

export interface ProxyPoolDTO {
  id: string;
  name: string;
  url: string;
  protocol: string;
  isActive: boolean;
  lastLatencyMs: number;
  lastStatus: string;
  lastError: string;
  createdAt: string;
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
