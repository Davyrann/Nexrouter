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

const cookie = ref("");
const saving = ref(false);
const error = ref("");

watch(
  () => props.open,
  (isOpen) => {
    if (!isOpen) return;
    cookie.value = "";
    saving.value = false;
    error.value = "";
  },
);

async function submitCookie() {
  if (!cookie.value.trim() || saving.value) return;
  saving.value = true;
  error.value = "";
  try {
    await apiFetch("/api/oauth/iflow/cookie", {
      method: "POST",
      body: JSON.stringify({ cookie: cookie.value.trim() }),
    });
    emit("success");
    emit("close");
  } catch (err) {
    error.value = err instanceof Error ? err.message : "iFlow cookie authentication failed";
  } finally {
    saving.value = false;
  }
}
</script>

<template>
  <AppModal :open="open" title="Connect iFlow via Cookie" size="md" @close="emit('close')">
    <div class="space-y-4">
      <p class="text-[12px] text-[#A1A1AA]">
        Paste your <code class="font-mono text-[#FAFAFA]">BXAuth=...</code> cookie from platform.iflow.cn DevTools. Nexroute will fetch and refresh your API key automatically.
      </p>

      <label class="block space-y-1.5">
        <span class="text-[12px] font-medium text-[#D4D4D8]">iFlow Cookie Header *</span>
        <textarea
          v-model="cookie"
          rows="4"
          placeholder="BXAuth=..."
          class="cs-input w-full p-3 text-[12px] font-mono"
        />
      </label>

      <p v-if="error" class="text-[12px] text-[#FCA5A5]">{{ error }}</p>

      <div class="flex justify-end gap-2">
        <button type="button" class="cs-btn cs-btn-ghost min-h-[44px] sm:min-h-0 sm:h-9 px-3 text-[12px]" @click="emit('close')">
          Cancel
        </button>
        <button
          type="button"
          class="cs-btn cs-btn-primary min-h-[44px] sm:min-h-0 sm:h-9 px-4 text-[12px]"
          :disabled="saving || !cookie.trim()"
          @click="submitCookie"
        >
          {{ saving ? "Verifying..." : "Connect Cookie" }}
        </button>
      </div>
    </div>
  </AppModal>
</template>
