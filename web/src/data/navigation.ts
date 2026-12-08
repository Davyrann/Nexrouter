import type { Component } from "vue";
import {
  BarChart3,
  Cpu,
  Gauge,
  GitBranch,
  Plug,
  Route,
  Server,
  Settings,
  SlidersHorizontal,
  Terminal,
} from "@lucide/vue";

export type NavGroup = "Routing" | "Operations" | "Extension";

export interface NavItem {
  id: string;
  name: string;
  label: string;
  path: string;
  group: NavGroup;
  icon: Component;
  description: string;
  endpoints: string[];
}

export const NAV_GROUPS: NavGroup[] = ["Routing", "Operations", "Extension"];

export const NAV_ITEMS: NavItem[] = [
  {
    id: "endpoint",
    name: "endpoint",
    label: "Endpoint",
    path: "/endpoint",
    group: "Routing",
    icon: Route,
    description: "Konfigurasi wire endpoint gateway untuk format OpenAI, Claude, Gemini, Responses, dan Ollama.",
    endpoints: [
      "POST /v1/chat/completions",
      "POST /v1/messages",
      "POST /v1/responses",
      "POST /v1beta/models/{model}:generateContent",
      "GET /v1/models",
    ],
  },
  {
    id: "provider",
    name: "provider",
    label: "Provider",
    path: "/provider",
    group: "Routing",
    icon: Server,
    description: "Kelola koneksi akun provider upstream, health check, dan pembersihan node yang tidak aktif.",
    endpoints: [
      "GET /api/providers",
      "POST /api/providers/{id}/test",
      "POST /api/providers/prune-dead",
      "GET /api/provider-nodes",
    ],
  },
  {
    id: "combos",
    name: "combos",
    label: "Combos",
    path: "/combos",
    group: "Routing",
    icon: GitBranch,
    description: "Atur strategi multi-model fallback, round-robin, expiry-first, dan fusion routing.",
    endpoints: ["GET /api/combos", "GET /api/models", "GET /api/models/alias"],
  },
  {
    id: "models",
    name: "models",
    label: "Models",
    path: "/models",
    group: "Operations",
    icon: Cpu,
    description: "Kelola katalog model gateway, status aktif/nonaktif, alias model, dan virtual model studio.",
    endpoints: [
      "GET /api/models",
      "PUT /api/models/alias",
      "POST /api/models/disabled",
      "GET /api/model-editor",
      "POST /api/model-editor",
    ],
  },
  {
    id: "usage",
    name: "usage",
    label: "Usage",
    path: "/usage",
    group: "Operations",
    icon: BarChart3,
    description: "Pantau statistik permintaan, pemakaian token, detail request, dan estimasi biaya.",
    endpoints: [
      "GET /api/usage/stats",
      "SSE /api/usage/stream",
      "GET /api/usage/request-details",
      "GET /api/pricing",
    ],
  },
  {
    id: "quota",
    name: "quota",
    label: "Quota",
    path: "/quota",
    group: "Operations",
    icon: Gauge,
    description: "Kelola virtual API key, batas RPM/TPM, ACL tim, dan voucher klaim kuota.",
    endpoints: [
      "GET /api/keys",
      "POST /api/keys/{id}/rotate",
      "GET /api/teams",
      "GET /api/vouchers",
    ],
  },
  {
    id: "plugins",
    name: "plugins",
    label: "Plugins",
    path: "/plugins",
    group: "Operations",
    icon: Plug,
    description: "Integrasi modul tambahan, proxy pool keluar, dan ekstensi pipeline request.",
    endpoints: ["GET /api/proxy-pools", "POST /api/translator/translate"],
  },
  {
    id: "features",
    name: "features",
    label: "Features",
    path: "/features",
    group: "Extension",
    icon: SlidersHorizontal,
    description: "Aktifkan dan konfigurasi Token Saver, semantic cache, prompt injection, dan guardrails.",
    endpoints: [
      "GET /api/token-saver/cache-stats",
      "GET /api/guardrails",
      "GET /api/prompt-injection",
    ],
  },
  {
    id: "settings",
    name: "settings",
    label: "Settings",
    path: "/settings",
    group: "Extension",
    icon: Settings,
    description: "Pengaturan inti gateway, riwayat konfigurasi, rollback, keamanan IP, dan backup SQLite.",
    endpoints: [
      "GET /api/settings",
      "GET /api/settings/history",
      "POST /api/settings/rollback",
      "GET /api/settings/database",
      "GET /api/security/events",
    ],
  },
  {
    id: "console-log",
    name: "console-log",
    label: "Console log",
    path: "/console-log",
    group: "Extension",
    icon: Terminal,
    description: "Lihat buffer log konsol gateway dan aliran log translator secara langsung melalui SSE.",
    endpoints: [
      "GET /api/translator/console-logs",
      "SSE /api/translator/console-logs/stream",
    ],
  },
];
