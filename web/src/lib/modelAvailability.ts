import type {
  CatalogProviderDTO,
  ComboDTO,
  ModelCatalogDTO,
  ProviderConnectionDTO,
  ProviderNodeDTO,
} from "@/lib/api";
import { XROUTER_PROVIDERS } from "@/data/xrouterProviders";

const ERROR_TEST_STATUSES = new Set(["error", "expired", "unavailable", "dead"]);

export function isConnectionConnectable(conn: ProviderConnectionDTO): boolean {
  if (!conn.isActive) return false;
  const st = (conn.testStatus || "").trim().toLowerCase();
  return !ERROR_TEST_STATUSES.has(st);
}

function buildProviderMaps(catalogProviders: CatalogProviderDTO[] = []) {
  const aliasToId = new Map<string, string>();
  const freeNoAuthIds = new Set<string>();

  for (const p of XROUTER_PROVIDERS) {
    const canon = p.id.toLowerCase();
    aliasToId.set(canon, canon);
    if (p.alias) aliasToId.set(p.alias.toLowerCase(), canon);
    if (p.aliases) {
      for (const al of p.aliases) {
        if (al) aliasToId.set(al.toLowerCase(), canon);
      }
    }
    if ((p.noAuth || p.category === "free") && p.authType === "none") {
      freeNoAuthIds.add(canon);
    }
  }

  for (const cp of catalogProviders) {
    const canon = cp.id.toLowerCase();
    if (!aliasToId.has(canon)) aliasToId.set(canon, canon);
    if (!cp.requiresKey || cp.authType === "none") {
      freeNoAuthIds.add(canon);
    }
  }

  return { aliasToId, freeNoAuthIds };
}

export interface ReadyProviderInfo {
  readyKeys: Set<string>;
  aliasToId: Map<string, string>;
  freeNoAuthIds: Set<string>;
  connectedProviderCount: number;
}

export function buildReadyProviderInfo(params: {
  connections: ProviderConnectionDTO[];
  catalogProviders?: CatalogProviderDTO[];
  providerNodes?: ProviderNodeDTO[];
}): ReadyProviderInfo {
  const { connections, catalogProviders = [], providerNodes = [] } = params;
  const { aliasToId, freeNoAuthIds } = buildProviderMaps(catalogProviders);

  const nodeById = new Map<string, ProviderNodeDTO>();
  for (const n of providerNodes) {
    nodeById.set(n.id.toLowerCase(), n);
  }

  const statsByProv = new Map<string, { total: number; connected: number }>();
  const activeConfiguredProviders = new Set<string>();

  for (const conn of connections) {
    const raw = (conn.provider || "").trim().toLowerCase();
    if (!raw) continue;
    const canon = aliasToId.get(raw) || raw;
    const ok = isConnectionConnectable(conn);

    for (const key of new Set([raw, canon])) {
      const entry = statsByProv.get(key) || { total: 0, connected: 0 };
      entry.total += 1;
      if (ok) entry.connected += 1;
      statsByProv.set(key, entry);
    }

    if (ok) {
      activeConfiguredProviders.add(raw);
    }
  }

  const readyKeys = new Set<string>();

  for (const [key, stats] of statsByProv.entries()) {
    if (stats.connected <= 0) continue;
    readyKeys.add(key);
    const node = nodeById.get(key);
    if (node?.prefix) {
      readyKeys.add(node.prefix.trim().toLowerCase());
    }
  }

  // Free / no-auth providers remain available unless user explicitly disabled all configured connections for them.
  for (const freeId of freeNoAuthIds) {
    const stats = statsByProv.get(freeId);
    if (!stats || stats.total === 0 || stats.connected > 0) {
      readyKeys.add(freeId);
    }
  }

  return {
    readyKeys,
    aliasToId,
    freeNoAuthIds,
    connectedProviderCount: activeConfiguredProviders.size,
  };
}

export function filterAvailableModels(params: {
  models: ModelCatalogDTO[];
  connections: ProviderConnectionDTO[];
  catalogProviders?: CatalogProviderDTO[];
  providerNodes?: ProviderNodeDTO[];
}): ModelCatalogDTO[] {
  const { models, connections, catalogProviders = [], providerNodes = [] } = params;
  const { readyKeys } = buildReadyProviderInfo({ connections, catalogProviders, providerNodes });
  if (readyKeys.size === 0) return [];

  const out: ModelCatalogDTO[] = [];
  const seen = new Set<string>();

  for (const m of models) {
    if (m.disabled) continue;
    const prov = (m.provider || "").trim().toLowerCase();
    if (!readyKeys.has(prov)) continue;
    out.push(m);
    seen.add(m.id.toLowerCase());
  }

  for (const node of providerNodes) {
    const nodeIdKey = node.id.toLowerCase();
    const prefixKey = (node.prefix || "").trim().toLowerCase();
    if (!readyKeys.has(nodeIdKey) && (!prefixKey || !readyKeys.has(prefixKey))) continue;

    const prefix = node.prefix || node.id;
    const wf = node.type === "anthropic-compatible" ? "claude" : "openai";
    for (const modelName of node.models || []) {
      const id = `${prefix}/${modelName}`;
      if (seen.has(id.toLowerCase())) continue;
      seen.add(id.toLowerCase());
      out.push({
        id,
        provider: prefix,
        model: modelName,
        name: `${modelName} (${node.name})`,
        wireFormat: wf,
        kind: "llm",
      });
    }
  }

  return out;
}

export function validateModelTarget(params: {
  target: string;
  availableModels: ModelCatalogDTO[];
  readyKeys: Set<string>;
  aliasToId: Map<string, string>;
  allowCombos?: boolean;
  combos?: ComboDTO[];
}): string | null {
  const clean = params.target.trim();
  if (!clean) return "Masukkan ID model (format provider/model).";

  const lower = clean.toLowerCase();
  if (
    params.availableModels.some(
      (m) => m.id.toLowerCase() === lower || m.model.toLowerCase() === lower,
    )
  ) {
    return null;
  }

  if (params.allowCombos && params.combos?.some((c) => c.name.toLowerCase() === lower)) {
    return null;
  }

  const slash = clean.indexOf("/");
  if (slash > 0) {
    const rawPrefix = clean.slice(0, slash).trim().toLowerCase();
    const modelPart = clean.slice(slash + 1).trim();
    if (!modelPart) {
      return "Format model tidak valid. Gunakan provider/model.";
    }
    const canonical = params.aliasToId.get(rawPrefix) || rawPrefix;
    if (params.readyKeys.has(rawPrefix) || params.readyKeys.has(canonical)) {
      return null;
    }
    return `Provider "${rawPrefix}" belum di-setup / tidak aktif terkoneksi (dan bukan free provider). Konfigurasi di halaman Providers terlebih dahulu.`;
  }

  return `Model "${clean}" tidak ditemukan pada provider aktif, free provider${params.allowCombos ? ", atau combo" : ""}.`;
}
