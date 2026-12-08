<script setup lang="ts">
import { AlertTriangle } from "@lucide/vue";

defineProps<{
  extraNote?: string;
}>();
</script>

<template>
  <div
    role="note"
    class="flex items-start gap-2.5 rounded-[6px] border border-[#78350F] bg-[#451A03]/25 px-3.5 py-2.5 text-[12px] text-[#FDE68A]"
  >
    <AlertTriangle class="mt-0.5 h-4 w-4 shrink-0 text-[#F59E0B]" aria-hidden="true" />
    <div class="space-y-0.5 leading-relaxed">
      <p class="font-medium text-[#FEF3C7]">
        Peringatan: Semua koneksi OAuth bersifat tidak resmi (unofficial). Risiko pembatasan, suspensi, atau pemblokiran akun sepenuhnya ditanggung masing-masing pengguna.
      </p>
      <p v-if="extraNote" class="text-[#FDE68A]/90">{{ extraNote }}</p>
    </div>
  </div>
</template>
