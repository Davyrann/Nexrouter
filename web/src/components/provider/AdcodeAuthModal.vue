<script setup lang="ts">
import { ref, watch } from "vue";
import AppModal from "@/components/AppModal.vue";
import { apiFetch } from "@/lib/api";

const props = defineProps<{
  open: boolean;
}>();

const emit = defineEmits<{
  close: [];
  success: [];
}>();

type AdcodeMode = "login" | "register" | "import";

const mode = ref<AdcodeMode>("login");
const email = ref("");
const password = ref("");
const refreshToken = ref("");
const saving = ref(false);
const error = ref("");

watch(
  () => props.open,
  (isOpen) => {
    if (!isOpen) return;
    mode.value = "login";
    email.value = "";
    password.value = "";
    refreshToken.value = "";
    saving.value = false;
    error.value = "";
  },
);

const canSubmit = () => {
  if (saving.value) return false;
  if (mode.value === "import") return Boolean(refreshToken.value.trim());
  return Boolean(email.value.trim() && password.value.trim());
};

async function submit() {
  if (!canSubmit()) return;
  saving.value = true;
  error.value = "";
  try {
    const payload =
      mode.value === "import"
        ? { action: "import", refreshToken: refreshToken.value.trim() }
        : {
            action: mode.value,
            email: email.value.trim(),
            password: password.value,
          };
    await apiFetch("/api/oauth/adcode", {
      method: "POST",
      body: JSON.stringify(payload),
    });
    emit("success");
    emit("close");
  } catch (err) {
    error.value = err instanceof Error ? err.message : "ADCode authentication failed";
  } finally {
    saving.value = false;
  }
}
</script>

<template>
  <AppModal :open="open" title="Connect ADCode Account" size="md" @close="emit('close')">
    <div class="space-y-4">
      <div class="grid grid-cols-3 gap-1.5 rounded-lg bg-[#141418] p-1 border border-[#27272A]">
        <button
          type="button"
          class="rounded-md py-1.5 text-[12px] font-medium transition-colors"
          :class="mode === 'login' ? 'bg-[#27272A] text-[#FAFAFA]' : 'text-[#A1A1AA] hover:text-[#FAFAFA]'"
          @click="mode = 'login'; error = ''"
        >
          Login
        </button>
        <button
          type="button"
          class="rounded-md py-1.5 text-[12px] font-medium transition-colors"
          :class="mode === 'register' ? 'bg-[#27272A] text-[#FAFAFA]' : 'text-[#A1A1AA] hover:text-[#FAFAFA]'"
          @click="mode = 'register'; error = ''"
        >
          Register
        </button>
        <button
          type="button"
          class="rounded-md py-1.5 text-[12px] font-medium transition-colors"
          :class="mode === 'import' ? 'bg-[#27272A] text-[#FAFAFA]' : 'text-[#A1A1AA] hover:text-[#FAFAFA]'"
          @click="mode = 'import'; error = ''"
        >
          Import Token
        </button>
      </div>

      <template v-if="mode === 'import'">
        <p class="text-[12px] text-[#A1A1AA]">
          Paste an existing ADCode Firebase refresh token to connect without re-entering credentials.
        </p>
        <label class="block space-y-1.5">
          <span class="text-[12px] font-medium text-[#D4D4D8]">Refresh Token *</span>
          <textarea
            v-model="refreshToken"
            rows="3"
            placeholder="AMf-vBy..."
            class="cs-input w-full p-3 text-[12px] font-mono"
          />
        </label>
      </template>

      <template v-else>
        <p class="text-[12px] text-[#A1A1AA]">
          {{ mode === "login" ? "Sign in with your ADCode email and password." : "Create a new ADCode account." }}
        </p>
        <label class="block space-y-1.5">
          <span class="text-[12px] font-medium text-[#D4D4D8]">Email *</span>
          <input
            v-model="email"
            type="email"
            autocomplete="email"
            placeholder="you@example.com"
            class="cs-input w-full px-3 h-10 text-[13px]"
          />
        </label>
        <label class="block space-y-1.5">
          <span class="text-[12px] font-medium text-[#D4D4D8]">Password *</span>
          <input
            v-model="password"
            type="password"
            autocomplete="current-password"
            placeholder="••••••••"
            class="cs-input w-full px-3 h-10 text-[13px]"
          />
        </label>
      </template>

      <p v-if="error" class="text-[12px] text-[#FCA5A5]">{{ error }}</p>

      <div class="flex justify-end gap-2">
        <button type="button" class="cs-btn cs-btn-ghost min-h-[44px] sm:min-h-0 sm:h-9 px-3 text-[12px]" @click="emit('close')">
          Cancel
        </button>
        <button
          type="button"
          class="cs-btn cs-btn-primary min-h-[44px] sm:min-h-0 sm:h-9 px-4 text-[12px]"
          :disabled="!canSubmit()"
          @click="submit"
        >
          {{ saving ? "Connecting..." : mode === "register" ? "Create & Connect" : "Connect ADCode" }}
        </button>
      </div>
    </div>
  </AppModal>
</template>
