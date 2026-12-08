<script setup lang="ts">
import { computed, ref, watch } from "vue";
import AppModal from "@/components/AppModal.vue";
import OAuthRiskNotice from "@/components/provider/OAuthRiskNotice.vue";
import { apiFetch } from "@/lib/api";

const props = defineProps<{
  open: boolean;
  providerId: "codex" | "grok-cli";
}>();

const emit = defineEmits<{
  close: [];
  success: [];
}>();

const rawJson = ref("");
const saving = ref(false);
const error = ref("");
const resultSummary = ref<{ success: number; failed: number } | null>(null);

const title = computed(() => (props.providerId === "codex" ? "Bulk Import Codex Accounts" : "Bulk Import Grok CLI Accounts"));
const endpoint = computed(() =>
  props.providerId === "codex" ? "/api/oauth/codex/bulk-import" : "/api/oauth/grok-cli/bulk-import",
);

watch(
  () => props.open,
  (isOpen) => {
    if (!isOpen) return;
    rawJson.value = "";
    saving.value = false;
    error.value = "";
    resultSummary.value = null;
  },
);

function handleFileSelect(ev: Event) {
  const input = ev.target as HTMLInputElement;
  const file = input.files?.[0];
  if (!file) return;
  const reader = new FileReader();
  reader.onload = () => {
    rawJson.value = String(reader.result || "");
  };
  reader.readAsText(file);
}

async function submitImport() {
  if (!rawJson.value.trim() || saving.value) return;
  saving.value = true;
  error.value = "";
  resultSummary.value = null;

  let parsed: unknown;
  try {
    parsed = JSON.parse(rawJson.value);
  } catch (err) {
    saving.value = false;
    error.value = err instanceof Error ? `Invalid JSON: ${err.message}` : "Invalid JSON";
    return;
  }

  try {
    const res = await apiFetch<{ success: number; failed: number }>(endpoint.value, {
      method: "POST",
      body: JSON.stringify(parsed),
    });
    resultSummary.value = { success: res.success || 0, failed: res.failed || 0 };
    if (res.success > 0) {
      emit("success");
    }
  } catch (err) {
    error.value = err instanceof Error ? err.message : "Bulk import failed";
  } finally {
    saving.value = false;
  }
}
</script>

<template>
  <AppModal :open="open" :title="title" size="md" @close="emit('close')">
    <div class="space-y-4">
      <OAuthRiskNotice />
      <p class="text-[12px] text-[#A1A1AA]">
        Upload or paste a JSON array (<code class="font-mono text-[#D4D4D8]">[{ "accessToken": "...", "refreshToken": "..." }]</code>) or <code class="font-mono text-[#D4D4D8]">{ "accounts": [...] }</code>.
      </p>

      <label class="inline-flex min-h-[44px] sm:min-h-0 sm:h-9 cursor-pointer items-center gap-2 rounded-[6px] border border-[#27272A] bg-[#09090B] px-3 text-[12px] text-[#D4D4D8] hover:border-[#3F3F46] hover:text-[#FAFAFA]">
        <span>Load JSON File</span>
        <input type="file" accept=".json,application/json" class="sr-only" @change="handleFileSelect" />
      </label>

      <textarea
        v-model="rawJson"
        rows="8"
        placeholder='[{"accessToken":"eyJ...","refreshToken":"...","email":"user@example.com"}]'
        class="cs-input w-full p-3 text-[12px] font-mono placeholder:text-[#52525B]"
      />

      <div
        v-if="resultSummary"
        class="rounded-[6px] border border-[#27272A] bg-[#09090B] px-3 py-2 text-[12px] text-[#22C55E]"
      >
        Imported {{ resultSummary.success }} {{ resultSummary.success === 1 ? "account" : "accounts" }}<span v-if="resultSummary.failed > 0">, {{ resultSummary.failed }} failed</span>.
      </div>
      <p v-if="error" class="text-[12px] text-[#FCA5A5]">{{ error }}</p>

      <div class="flex justify-end gap-2">
        <button type="button" class="cs-btn cs-btn-ghost min-h-[44px] sm:min-h-0 sm:h-9 px-3 text-[12px]" @click="emit('close')">
          Close
        </button>
        <button
          type="button"
          class="cs-btn cs-btn-primary min-h-[44px] sm:min-h-0 sm:h-9 px-4 text-[12px]"
          :disabled="saving || !rawJson.trim()"
          @click="submitImport"
        >
          {{ saving ? "Importing..." : "Import Accounts" }}
        </button>
      </div>
    </div>
  </AppModal>
</template>
