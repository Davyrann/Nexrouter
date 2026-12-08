<script setup lang="ts">
import { ref, watch } from "vue";
import { Check, Loader2 } from "@lucide/vue";
import AppModal from "@/components/AppModal.vue";
import OAuthRiskNotice from "@/components/provider/OAuthRiskNotice.vue";
import { apiFetch } from "@/lib/api";

const props = defineProps<{
  open: boolean;
}>();

const emit = defineEmits<{
  close: [];
  success: [];
}>();

const detecting = ref(false);
const detected = ref(false);
const saving = ref(false);
const error = ref("");

const accessToken = ref("");
const machineId = ref("");
const ghostMode = ref(true);

watch(
  () => props.open,
  (isOpen) => {
    if (!isOpen) return;
    accessToken.value = "";
    machineId.value = "";
    ghostMode.value = true;
    error.value = "";
    detected.value = false;
    void autoDetect();
  },
);

async function autoDetect() {
  detecting.value = true;
  try {
    const res = await apiFetch<{ found: boolean; accessToken?: string; machineId?: string }>(
      "/api/oauth/cursor/auto-import",
    );
    if (res.found && res.accessToken && res.machineId) {
      accessToken.value = res.accessToken;
      machineId.value = res.machineId;
      detected.value = true;
    }
  } catch {
    // Allow manual input
  } finally {
    detecting.value = false;
  }
}

async function submitImport() {
  if (!accessToken.value.trim() || !machineId.value.trim() || saving.value) return;
  saving.value = true;
  error.value = "";
  try {
    await apiFetch("/api/oauth/cursor/import", {
      method: "POST",
      body: JSON.stringify({
        accessToken: accessToken.value.trim(),
        machineId: machineId.value.trim(),
        ghostMode: ghostMode.value,
      }),
    });
    emit("success");
    emit("close");
  } catch (err) {
    error.value = err instanceof Error ? err.message : "Failed to import Cursor credentials";
  } finally {
    saving.value = false;
  }
}
</script>

<template>
  <AppModal :open="open" title="Connect Cursor IDE" size="md" @close="emit('close')">
    <div class="space-y-4">
      <OAuthRiskNotice />
      <div v-if="detecting" class="py-6 text-center space-y-2">
        <Loader2 class="mx-auto h-6 w-6 animate-spin text-[#FAFAFA]" />
        <p class="text-[13px] text-[#71717A]">Reading local Cursor state.vscdb...</p>
      </div>

      <template v-else>
        <div
          v-if="detected"
          class="flex items-center gap-2 rounded-[6px] border border-[#27272A] bg-[#09090B] px-3 py-2 text-[12px] text-[#22C55E]"
        >
          <Check class="h-4 w-4 shrink-0" />
          <span>Cursor access token and machine ID auto-detected from local IDE database.</span>
        </div>

        <label class="block space-y-1.5">
          <span class="text-[12px] font-medium text-[#D4D4D8]">Access Token *</span>
          <textarea
            v-model="accessToken"
            rows="3"
            placeholder="Paste cursorAuth/accessToken..."
            class="cs-input w-full p-3 text-[12px] font-mono"
          />
        </label>

        <label class="block space-y-1.5">
          <span class="text-[12px] font-medium text-[#D4D4D8]">Machine ID *</span>
          <input
            v-model="machineId"
            type="text"
            placeholder="Paste storage.serviceMachineId..."
            class="cs-input min-h-[44px] sm:min-h-0 sm:h-9 w-full px-3 text-[12px] font-mono"
          />
        </label>

        <label class="flex items-center gap-2.5 text-[12px] text-[#D4D4D8] cursor-pointer">
          <input v-model="ghostMode" type="checkbox" class="h-4 w-4 rounded accent-[#F4F4F5]" />
          <span>Enable Cursor Privacy / Ghost Mode header</span>
        </label>

        <p v-if="error" class="text-[12px] text-[#FCA5A5]">{{ error }}</p>

        <div class="flex justify-end gap-2 pt-1">
          <button type="button" class="cs-btn cs-btn-ghost min-h-[44px] sm:min-h-0 sm:h-9 px-3 text-[12px]" @click="emit('close')">
            Cancel
          </button>
          <button
            type="button"
            class="cs-btn cs-btn-primary min-h-[44px] sm:min-h-0 sm:h-9 px-4 text-[12px]"
            :disabled="saving || !accessToken.trim() || !machineId.trim()"
            @click="submitImport"
          >
            {{ saving ? "Importing..." : "Import Token" }}
          </button>
        </div>
      </template>
    </div>
  </AppModal>
</template>
