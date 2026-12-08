<script setup lang="ts">
import { ref, watch } from "vue";
import { Check, Copy, Link2, Plus, Share2, Trash2 } from "@lucide/vue";
import { apiFetch, type ApiKeyDTO, type ShareTokenDTO } from "@/lib/api";
import AppModal from "@/components/AppModal.vue";

const props = defineProps<{
  apiKey: ApiKeyDTO | null;
}>();

const emit = defineEmits<{
  close: [];
}>();

const tokens = ref<ShareTokenDTO[]>([]);
const loading = ref(false);
const error = ref<string | null>(null);
const label = ref("");
const expiresInDays = ref("");
const creating = ref(false);
const copiedToken = ref<string | null>(null);

async function loadShares() {
  if (!props.apiKey) return;
  loading.value = true;
  error.value = null;
  try {
    const res = await apiFetch<{ tokens?: ShareTokenDTO[] }>(
      `/api/keys/${encodeURIComponent(props.apiKey.id)}/share`,
    );
    tokens.value = res.tokens ?? [];
  } catch (err) {
    error.value = err instanceof Error ? err.message : "Gagal memuat share links";
  } finally {
    loading.value = false;
  }
}

watch(
  () => props.apiKey,
  (k) => {
    if (k) {
      label.value = "";
      expiresInDays.value = "";
      loadShares();
    }
  },
  { immediate: true },
);

async function createShare() {
  if (!props.apiKey) return;
  creating.value = true;
  error.value = null;
  try {
    await apiFetch(`/api/keys/${encodeURIComponent(props.apiKey.id)}/share`, {
      method: "POST",
      body: JSON.stringify({
        label: label.value.trim(),
        expiresInDays: Number(expiresInDays.value) || 0,
      }),
    });
    label.value = "";
    expiresInDays.value = "";
    await loadShares();
  } catch (err) {
    error.value = err instanceof Error ? err.message : "Gagal membuat share link";
  } finally {
    creating.value = false;
  }
}

async function deleteShare(token: string) {
  if (!props.apiKey) return;
  try {
    await apiFetch(
      `/api/keys/${encodeURIComponent(props.apiKey.id)}/share?token=${encodeURIComponent(token)}`,
      { method: "DELETE" },
    );
    await loadShares();
  } catch (err) {
    error.value = err instanceof Error ? err.message : "Gagal menghapus share link";
  }
}

function shareUrl(token: string): string {
  const origin = typeof window !== "undefined" ? window.location.origin : "";
  return `${origin}/api/share/${token}`;
}

async function copyShareUrl(token: string) {
  try {
    await navigator.clipboard.writeText(shareUrl(token));
    copiedToken.value = token;
    setTimeout(() => {
      if (copiedToken.value === token) copiedToken.value = null;
    }, 1800);
  } catch {
    // Clipboard unavailable
  }
}
</script>

<template>
  <AppModal
    :open="props.apiKey !== null"
    :title="props.apiKey ? `Share Usage: ${props.apiKey.name}` : 'Share Usage'"
    subtitle="Buat tautan baca-saja untuk memantau kuota pemakaian key ini."
    size="md"
    @close="emit('close')"
  >
    <template #icon>
      <div class="flex h-9 w-9 shrink-0 items-center justify-center rounded-[6px] border border-[#27272A] bg-[#18181B] text-[#FAFAFA]">
        <Share2 class="h-4 w-4" />
      </div>
    </template>

    <div class="space-y-4">
      <form class="grid gap-2.5 sm:grid-cols-12" @submit.prevent="createShare">
        <input
          v-model="label"
          type="text"
          placeholder="Label (mis. Client Dashboard)"
          class="sm:col-span-6 cs-input h-9 px-3 text-[13px] placeholder:text-[#52525B]"
        />
        <input
          v-model="expiresInDays"
          type="number"
          min="0"
          placeholder="Hari (0 = permanen)"
          class="sm:col-span-3 cs-input h-9 px-3 font-mono text-[12px] placeholder:text-[#52525B]"
        />
        <button
          type="submit"
          class="sm:col-span-3 cs-btn cs-btn-primary h-9 px-3 text-[12px]"
          :disabled="creating"
        >
          <Plus class="h-3.5 w-3.5" />
          <span>{{ creating ? "..." : "Buat" }}</span>
        </button>
      </form>

      <p v-if="error" class="rounded-[6px] border border-[#7F1D1D] bg-[#450A0A]/40 px-3 py-2 text-[12px] text-[#FCA5A5]">
        {{ error }}
      </p>

      <div v-if="loading" class="font-mono text-[12px] text-[#71717A]">Memuat share links...</div>

      <div
        v-else-if="tokens.length === 0"
        class="rounded-[6px] border border-dashed border-[#27272A] bg-[#09090B] p-4 text-center text-[12px] text-[#71717A]"
      >
        Belum ada tautan berbagi untuk key ini.
      </div>

      <ul v-else class="divide-y divide-[#1E1E22] rounded-[6px] border border-[#27272A] bg-[#09090B]">
        <li
          v-for="t in tokens"
          :key="t.token"
          class="flex items-center justify-between gap-3 px-3.5 py-2.5"
        >
          <div class="min-w-0 space-y-0.5">
            <div class="flex items-center gap-2 text-[13px] font-medium text-[#FAFAFA]">
              <Link2 class="h-3.5 w-3.5 text-[#A1A1AA] shrink-0" />
              <span class="truncate">{{ t.label || "Read-only Share Link" }}</span>
            </div>
            <div class="truncate text-[11px] font-mono text-[#71717A]">
              {{ shareUrl(t.token) }}
            </div>
          </div>
          <div class="flex items-center gap-1.5 shrink-0">
            <button
              type="button"
              class="inline-flex h-8 w-8 items-center justify-center rounded-[5px] border border-[#27272A] text-[#D4D4D8] hover:bg-[#18181B] cursor-pointer"
              aria-label="Salin share URL"
              @click="copyShareUrl(t.token)"
            >
              <Check v-if="copiedToken === t.token" class="h-3.5 w-3.5 text-[#22C55E]" />
              <Copy v-else class="h-3.5 w-3.5" />
            </button>
            <button
              type="button"
              class="inline-flex h-8 w-8 items-center justify-center rounded-[5px] border border-[#27272A] text-[#71717A] hover:border-[#7F1D1D] hover:text-[#FCA5A5] cursor-pointer"
              aria-label="Hapus share link"
              @click="deleteShare(t.token)"
            >
              <Trash2 class="h-3.5 w-3.5" />
            </button>
          </div>
        </li>
      </ul>
    </div>

    <template #footer>
      <div class="flex justify-end">
        <button type="button" class="cs-btn cs-btn-ghost h-9 px-4 text-[12px]" @click="emit('close')">
          Tutup
        </button>
      </div>
    </template>
  </AppModal>
</template>
