import { ref } from "vue";

export interface AuthStatusPayload {
  authenticated: boolean;
  role: string;
  requireLogin: boolean;
  requireApiKey: boolean;
  defaultPasswordInUse: boolean;
  permissions: Record<string, boolean>;
}

export const authStatus = ref<AuthStatusPayload | null>(null);
let inflight: Promise<AuthStatusPayload> | null = null;
let lastFetchedAt = 0;

export function invalidateAuthStatus() {
  lastFetchedAt = 0;
  authStatus.value = null;
}

export async function fetchAuthStatus(force = false): Promise<AuthStatusPayload> {
  const now = Date.now();
  if (!force && authStatus.value && now - lastFetchedAt < 10_000) {
    return authStatus.value;
  }
  if (inflight) return inflight;

  inflight = fetch("/api/auth/status", { credentials: "include" })
    .then(async (res) => {
      if (!res.ok) {
        throw new Error(`HTTP ${res.status}`);
      }
      const data = (await res.json()) as AuthStatusPayload;
      authStatus.value = data;
      lastFetchedAt = Date.now();
      return data;
    })
    .finally(() => {
      inflight = null;
    });

  return inflight;
}

export async function logoutDashboard(): Promise<void> {
  try {
    await fetch("/api/auth/logout", {
      method: "POST",
      credentials: "include",
    });
  } finally {
    invalidateAuthStatus();
  }
}
