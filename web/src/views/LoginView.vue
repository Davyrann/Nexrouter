<script setup lang="ts">
import { onMounted, ref } from "vue";
import { useRoute, useRouter } from "vue-router";
import { AlertCircle, Eye, EyeOff, Terminal } from "@lucide/vue";
import NexrouterLogo from "@/components/NexrouterLogo.vue";
import { fetchAuthStatus, invalidateAuthStatus } from "@/lib/auth";
import { apiFetch } from "@/lib/api";

const route = useRoute();
const router = useRouter();

const password = ref("");
const showPassword = ref(false);
const loading = ref(false);
const errorMsg = ref("");
const defaultPasswordInUse = ref(false);

const FEATURES = [
  "Kompatibel wire format OpenAI & Anthropic",
  "Fallback multi-akun dan rotasi API key",
  "Satu proses gateway dan console lokal",
];

onMounted(async () => {
  try {
    const st = await fetchAuthStatus(true);
    defaultPasswordInUse.value = Boolean(st.defaultPasswordInUse);
    if (st.requireLogin && st.authenticated) {
      const target = typeof route.query.redirect === "string" && route.query.redirect.startsWith("/")
        ? route.query.redirect
        : "/endpoint";
      await router.replace(target);
    }
  } catch {
    // Allow login attempt even if initial status check fails.
  }
});

async function handleSubmit() {
  if (!password.value || loading.value) return;
  loading.value = true;
  errorMsg.value = "";
  try {
    await apiFetch<{ ok: boolean }>("/api/auth/login", {
      method: "POST",
      body: JSON.stringify({ password: password.value }),
    });
    invalidateAuthStatus();
    await fetchAuthStatus(true);
    const target = typeof route.query.redirect === "string" && route.query.redirect.startsWith("/")
      ? route.query.redirect
      : "/endpoint";
    await router.replace(target);
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : "Password salah atau gagal masuk";
  } finally {
    loading.value = false;
  }
}
</script>

<template>
  <main class="min-h-[100dvh] grid grid-cols-1 lg:grid-cols-2 bg-[#09090B] text-[#F4F4F5] overflow-x-clip">
    <!-- Left Console Specification Panel -->
    <section
      class="flex flex-col justify-center bg-[#09090B] px-6 py-12 sm:px-14 lg:px-20 border-b lg:border-b-0 lg:border-r border-[#1E1E22]"
    >
      <div class="mx-auto w-full max-w-md lg:mx-0 space-y-8">
        <div class="flex items-center gap-3">
          <NexrouterLogo :size="36" />
          <div>
            <div class="font-display text-[17px] font-semibold tracking-tight text-[#FAFAFA]">
              nexroute
            </div>
            <div class="font-mono text-[11px] text-[#71717A]">
              self-hosted llm gateway
            </div>
          </div>
        </div>

        <div class="space-y-4">
          <h1 class="font-display text-[28px] sm:text-[34px] font-semibold leading-[1.15] tracking-[-0.03em] text-[#FAFAFA]">
            Satu endpoint untuk semua provider AI.
          </h1>

          <ul class="space-y-2.5">
            <li
              v-for="item in FEATURES"
              :key="item"
              class="flex items-center gap-2.5 text-[14px] text-[#A1A1AA]"
            >
              <span class="font-mono text-[12px] text-[#71717A]" aria-hidden="true">&gt;</span>
              <span>{{ item }}</span>
            </li>
          </ul>
        </div>

        <!-- Machined Console Preview Shell (Double-Bezel) -->
        <div data-ui class="rounded-[10px] border border-[#27272A] bg-[#141418] p-1">
          <div class="rounded-[7px] border border-[#27272A] bg-[#0C0C0F] p-4 font-mono text-[12px] leading-[1.65] shadow-[inset_0_1px_0_rgba(255,255,255,0.04)]">
            <div class="flex items-center justify-between border-b border-[#1E1E22] pb-2.5 mb-3 text-[11px] text-[#71717A]">
              <span class="inline-flex items-center gap-1.5 text-[#D4D4D8]">
                <Terminal class="h-3.5 w-3.5 text-[#A1A1AA]" />
                <span>nexroute --serve</span>
              </span>
              <span class="inline-flex items-center gap-1.5">
                <span class="h-1.5 w-1.5 rounded-full bg-[#22C55E]" />
                <span>ready</span>
              </span>
            </div>
            <div class="space-y-1 text-[#A1A1AA]">
              <div>
                <span class="text-[#71717A]">$</span>
                <span class="text-[#F4F4F5]"> listen 127.0.0.1:20128</span>
              </div>
              <div class="truncate">
                <span class="text-[#71717A]">route</span> /v1/chat/completions
              </div>
              <div class="truncate">
                <span class="text-[#71717A]">route</span> /v1/messages
              </div>
              <div class="truncate">
                <span class="text-[#71717A]">route</span> /v1/responses
              </div>
            </div>
          </div>
        </div>
      </div>
    </section>

    <!-- Right Sign-In Terminal Card -->
    <section
      class="flex flex-col items-center justify-center bg-[#0C0C0F] px-6 py-12 sm:px-10"
    >
      <div class="w-full max-w-[410px]">
        <!-- Double-Bezel Terminal Enclosure -->
        <div class="rounded-[12px] border border-[#27272A] bg-[#141418] p-1.5">
          <div
            class="rounded-[8px] border border-[#27272A] bg-[#09090B] p-6 sm:p-7 shadow-[inset_0_1px_0_rgba(255,255,255,0.04)]"
          >
            <div class="space-y-1 border-b border-[#1E1E22] pb-4">
              <div class="font-mono text-[11px] text-[#71717A]">
                auth://console-session
              </div>
              <h2 class="font-display text-[20px] font-semibold text-[#FAFAFA]">
                Masuk ke console
              </h2>
              <p class="text-[13px] text-[#A1A1AA]">
                Masukkan password gateway untuk melanjutkan.
              </p>
            </div>

            <form class="mt-5 space-y-4" @submit.prevent="handleSubmit">
              <div class="space-y-2">
                <label for="login-password" class="block font-mono text-[12px] font-medium text-[#D4D4D8]">
                  PASSWORD
                </label>
                <div class="relative">
                  <input
                    id="login-password"
                    v-model="password"
                    :type="showPassword ? 'text' : 'password'"
                    autocomplete="current-password"
                    placeholder="Masukkan password"
                    autofocus
                    class="cs-input min-h-[44px] sm:min-h-0 sm:h-10 w-full pl-3.5 pr-11 font-mono text-[13px] placeholder:text-[#52525B]"
                  />
                  <button
                    type="button"
                    :aria-label="showPassword ? 'Sembunyikan password' : 'Tampilkan password'"
                    class="absolute inset-y-0 right-1 my-auto inline-flex min-h-[44px] min-w-[44px] sm:min-h-8 sm:min-w-8 items-center justify-center rounded-[5px] text-[#71717A] hover:text-[#FAFAFA] focus:outline-none focus-visible:ring-2 focus-visible:ring-[#71717A] cursor-pointer"
                    @click="showPassword = !showPassword"
                  >
                    <EyeOff v-if="showPassword" class="h-4 w-4" />
                    <Eye v-else class="h-4 w-4" />
                  </button>
                </div>
              </div>

              <div v-if="defaultPasswordInUse" class="space-y-1 rounded-[6px] border border-[#27272A] bg-[#111114] px-3 py-2.5 text-[12px] text-[#A1A1AA]">
                <div class="flex items-center gap-2">
                  <span>Default password:</span>
                  <code class="rounded-[4px] border border-[#27272A] bg-[#09090B] px-1.5 py-0.5 font-mono text-[11px] font-semibold text-[#FAFAFA]">
                    nexroute123
                  </code>
                </div>
                <p class="text-[11px] text-[#71717A]">
                  Ganti password setelah masuk pertama kali.
                </p>
              </div>

              <div
                v-if="errorMsg"
                role="alert"
                class="flex items-start gap-2 rounded-[6px] border border-[#7F1D1D] bg-[#450A0A]/40 px-3 py-2.5 text-[12px] text-[#FCA5A5]"
              >
                <AlertCircle class="mt-0.5 h-4 w-4 shrink-0" />
                <span>{{ errorMsg }}</span>
              </div>

              <button
                type="submit"
                :disabled="!password.trim() || loading"
                class="cs-btn cs-btn-primary min-h-[44px] sm:min-h-0 sm:h-10 w-full px-4 text-[13px]"
              >
                {{ loading ? "Memeriksa..." : "Masuk Console" }}
              </button>
            </form>
          </div>
        </div>

        <p class="mt-5 text-center font-mono text-[11px] text-[#71717A]">
          nexroute · local gateway process
        </p>
      </div>
    </section>
  </main>
</template>
