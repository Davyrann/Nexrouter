<script setup lang="ts">
import { computed, ref } from "vue";
import { Check, Code2, Copy } from "@lucide/vue";
import type { ApiKeyDTO } from "@/lib/api";
import AppModal from "@/components/AppModal.vue";

const props = defineProps<{
  apiKey: ApiKeyDTO | null;
  rawSecret?: string;
}>();

const emit = defineEmits<{
  close: [];
}>();

const lang = ref<"curl" | "python" | "node">("curl");
const copied = ref(false);

const displayKey = computed(() => props.rawSecret || props.apiKey?.keyMasked || "sk-your-nexrouter-key");

const origin = computed(() => {
  if (typeof window === "undefined") return "http://127.0.0.1:20128";
  return window.location.origin;
});

const modelExample = computed(() => {
  const first = props.apiKey?.allowedModels?.[0];
  return first && first !== "*" ? first : "gpt-4o-mini";
});

const snippet = computed(() => {
  const url = `${origin.value}/v1/chat/completions`;
  if (lang.value === "curl") {
    return `curl ${url} \\
  -H "Content-Type: application/json" \\
  -H "Authorization: Bearer ${displayKey.value}" \\
  -d '{
    "model": "${modelExample.value}",
    "messages": [{"role": "user", "content": "Hello"}]
  }'`;
  }
  if (lang.value === "python") {
    return `from openai import OpenAI

client = OpenAI(
    base_url="${origin.value}/v1",
    api_key="${displayKey.value}",
)
res = client.chat.completions.create(
    model="${modelExample.value}",
    messages=[{"role": "user", "content": "Hello"}],
)
print(res.choices[0].message.content)`;
  }
  return `const res = await fetch("${url}", {
  method: "POST",
  headers: {
    "Content-Type": "application/json",
    "Authorization": "Bearer ${displayKey.value}",
  },
  body: JSON.stringify({
    model: "${modelExample.value}",
    messages: [{ role: "user", content: "Hello" }],
  }),
});
console.log(await res.json());`;
});

async function copySnippet() {
  try {
    await navigator.clipboard.writeText(snippet.value);
    copied.value = true;
    setTimeout(() => {
      copied.value = false;
    }, 1800);
  } catch {
    // Clipboard unavailable
  }
}
</script>

<template>
  <AppModal
    :open="props.apiKey !== null"
    :title="props.apiKey ? `Client Snippet: ${props.apiKey.name}` : 'Client Snippet'"
    subtitle="Contoh integrasi langsung memakai endpoint gateway dan key ini."
    size="lg"
    @close="emit('close')"
  >
    <template #icon>
      <div class="flex h-9 w-9 shrink-0 items-center justify-center rounded-[6px] border border-[#27272A] bg-[#18181B] text-[#FAFAFA]">
        <Code2 class="h-4 w-4" />
      </div>
    </template>

    <div class="space-y-3">
      <div class="flex items-center justify-between gap-2">
        <div class="flex items-center gap-1 rounded-[6px] border border-[#27272A] bg-[#09090B] p-1">
          <button
            v-for="item in (['curl', 'python', 'node'] as const)"
            :key="item"
            type="button"
            :class="[
              'h-7 rounded-[4px] px-2.5 font-mono text-[11px] font-medium cursor-pointer transition-colors',
              lang === item ? 'bg-[#F4F4F5] text-[#09090B] font-semibold' : 'text-[#A1A1AA] hover:text-[#FAFAFA]',
            ]"
            @click="lang = item"
          >
            {{ item === "curl" ? "cURL" : item === "python" ? "Python" : "Node.js" }}
          </button>
        </div>

        <button type="button" class="cs-btn cs-btn-ghost h-8 px-3 text-[12px]" @click="copySnippet">
          <Check v-if="copied" class="h-3.5 w-3.5 text-[#22C55E]" />
          <Copy v-else class="h-3.5 w-3.5" />
          <span>{{ copied ? "Copied" : "Copy" }}</span>
        </button>
      </div>

      <pre class="overflow-x-auto rounded-[6px] border border-[#27272A] bg-[#09090B] p-4 text-[12px] font-mono leading-[1.6] text-[#E4E4E7]"><code>{{ snippet }}</code></pre>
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
