<script setup lang="ts">
import { computed, inject, ref, type Ref } from "vue";
import { Check, ChevronDown, ChevronUp, Code2, Copy, Lock, LockOpen, Router } from "@lucide/vue";
import type { GatewaySettings } from "@/lib/api";

interface InjectedHealth {
  loading: Ref<boolean>;
  online: Ref<boolean | null>;
  payload: Ref<Record<string, unknown> | null>;
  error: Ref<string | null>;
  refresh: () => Promise<void>;
}

const props = defineProps<{
  settings: GatewaySettings | null;
}>();

const gatewayHealth = inject<InjectedHealth>("gatewayHealth");

const copiedId = ref<string | null>(null);
const showSnippet = ref(false);
const snippetLang = ref<"curl" | "python" | "node" | "go">("curl");

const origin = computed(() => {
  if (typeof window === "undefined") return "http://127.0.0.1:20128";
  return window.location.origin;
});

const endpointRows = computed(() => [
  { id: "openai", label: "OpenAI", url: `${origin.value}/v1` },
  { id: "claude", label: "Claude", url: origin.value },
]);

const codeSnippet = computed(() => {
  const url = `${origin.value}/v1/chat/completions`;
  const key = props.settings?.requireApiKey ? "sk-your-nexrouter-key" : "sk-optional";
  const model = "gpt-4o-mini";

  if (snippetLang.value === "curl") {
    return `curl ${url} \\
  -H "Content-Type: application/json" \\
  -H "Authorization: Bearer ${key}" \\
  -d '{
    "model": "${model}",
    "messages": [{"role": "user", "content": "Hello"}]
  }'`;
  }
  if (snippetLang.value === "python") {
    return `from openai import OpenAI

client = OpenAI(
    base_url="${origin.value}/v1",
    api_key="${key}",
)
res = client.chat.completions.create(
    model="${model}",
    messages=[{"role": "user", "content": "Hello"}],
)
print(res.choices[0].message.content)`;
  }
  if (snippetLang.value === "node") {
    return `const res = await fetch("${url}", {
  method: "POST",
  headers: {
    "Content-Type": "application/json",
    "Authorization": "Bearer ${key}",
  },
  body: JSON.stringify({
    model: "${model}",
    messages: [{ role: "user", content: "Hello" }],
  }),
});
console.log(await res.json());`;
  }
  return `req, _ := http.NewRequest("POST", "${url}", bytes.NewBufferString(\`{"model":"${model}","messages":[{"role":"user","content":"Hello"}]}\`))
req.Header.Set("Content-Type", "application/json")
req.Header.Set("Authorization", "Bearer ${key}")
resp, _ := http.DefaultClient.Do(req)`;
});

async function copyText(text: string, id: string) {
  try {
    await navigator.clipboard.writeText(text);
    copiedId.value = id;
    setTimeout(() => {
      if (copiedId.value === id) copiedId.value = null;
    }, 1800);
  } catch {
    // Clipboard unavailable
  }
}
</script>

<template>
  <section id="gateway-endpoint" class="rounded-[8px] border border-[#27272A] bg-[#111114] p-4 sm:p-5 space-y-3.5">
    <!-- Top Header Row -->
    <div class="flex flex-wrap items-center justify-between gap-3">
      <div class="flex flex-wrap items-center gap-2.5">
        <Router class="h-4 w-4 text-[#A1A1AA] shrink-0" />
        <h2 class="font-mono text-[12px] font-semibold uppercase tracking-[0.06em] text-[#FAFAFA]">
          gateway.endpoint
        </h2>

        <!-- Real Health Badge -->
        <span
          class="inline-flex h-6 items-center gap-1.5 rounded-[5px] border border-[#27272A] bg-[#18181B] px-2 text-[11px] font-mono font-medium text-[#D4D4D8]"
        >
          <span
            :class="[
              'h-1.5 w-1.5 rounded-full',
              gatewayHealth?.online.value === true
                ? 'bg-[#22C55E]'
                : gatewayHealth?.online.value === false
                  ? 'bg-[#EF4444]'
                  : 'bg-[#71717A]',
            ]"
          />
          <span>
            {{
              gatewayHealth?.online.value === true
                ? "200 OK"
                : gatewayHealth?.online.value === false
                  ? "OFFLINE"
                  : "CHECKING"
            }}
          </span>
        </span>
      </div>

      <!-- Auth Status Badge -->
      <span
        class="inline-flex h-6 items-center gap-1.5 rounded-[5px] border border-[#27272A] bg-[#18181B] px-2.5 font-mono text-[11px] font-medium text-[#D4D4D8]"
      >
        <Lock v-if="settings?.requireApiKey" class="h-3 w-3 text-[#FAFAFA]" />
        <LockOpen v-else class="h-3 w-3 text-[#71717A]" />
        <span>{{ settings?.requireApiKey ? "auth:required" : "auth:optional" }}</span>
      </span>
    </div>

    <!-- Compact Endpoint Rows (OpenAI & Claude) -->
    <div class="space-y-2">
      <div
        v-for="row in endpointRows"
        :key="row.id"
        class="flex items-center justify-between gap-3 rounded-[6px] border border-[#27272A] bg-[#09090B] px-3 py-2 min-w-0"
      >
        <div class="flex items-center gap-3 min-w-0 flex-1">
          <span
            class="inline-flex h-6 w-[64px] shrink-0 items-center justify-center rounded-[4px] border border-[#27272A] bg-[#18181B] text-[11px] font-mono font-medium text-[#E4E4E7]"
          >
            {{ row.label }}
          </span>
          <input
            type="text"
            :value="row.url"
            readonly
            :aria-label="`${row.label} Endpoint URL`"
            class="w-full min-w-0 bg-transparent text-[13px] font-mono text-[#F4F4F5] focus:outline-none truncate"
          />
        </div>

        <button
          type="button"
          class="cs-btn cs-btn-ghost h-8 shrink-0 px-2.5 text-[12px]"
          @click="copyText(row.url, row.id)"
        >
          <Check v-if="copiedId === row.id" class="h-3.5 w-3.5 text-[#22C55E]" />
          <Copy v-else class="h-3.5 w-3.5 text-[#A1A1AA]" />
          <span>{{ copiedId === row.id ? "Copied" : "Copy" }}</span>
        </button>
      </div>
    </div>

    <!-- Expandable Client Code Snippets Trigger -->
    <div class="pt-1 border-t border-[#1E1E22]">
      <button
        type="button"
        class="inline-flex items-center gap-1.5 rounded-[5px] py-1 font-mono text-[12px] font-medium text-[#A1A1AA] hover:text-[#FAFAFA] focus:outline-none focus-visible:ring-2 focus-visible:ring-[#71717A] cursor-pointer transition-colors duration-150"
        @click="showSnippet = !showSnippet"
      >
        <Code2 class="h-3.5 w-3.5 text-[#A1A1AA]" />
        <span>{{ showSnippet ? "hide client snippets" : "show client snippets" }}</span>
        <ChevronUp v-if="showSnippet" class="h-3.5 w-3.5" />
        <ChevronDown v-else class="h-3.5 w-3.5" />
      </button>

      <div v-if="showSnippet" class="mt-3 rounded-[6px] border border-[#27272A] bg-[#09090B] overflow-hidden">
        <div class="flex items-center justify-between gap-2 border-b border-[#1E1E22] px-3 py-2">
          <div class="flex items-center gap-1">
            <button
              v-for="lang in (['curl', 'python', 'node', 'go'] as const)"
              :key="lang"
              type="button"
              :class="[
                'h-7 rounded-[5px] px-2.5 font-mono text-[11px] font-medium transition-colors duration-150 cursor-pointer',
                snippetLang === lang
                  ? 'bg-[#F4F4F5] text-[#09090B] font-semibold'
                  : 'text-[#A1A1AA] hover:bg-[#18181B] hover:text-[#FAFAFA]',
              ]"
              @click="snippetLang = lang"
            >
              {{ lang === "curl" ? "cURL" : lang === "python" ? "Python" : lang === "node" ? "Node.js" : "Go" }}
            </button>
          </div>

          <button
            type="button"
            class="cs-btn cs-btn-ghost h-7 px-2.5 text-[11px]"
            @click="copyText(codeSnippet, 'snippet')"
          >
            <Check v-if="copiedId === 'snippet'" class="h-3.5 w-3.5 text-[#22C55E]" />
            <Copy v-else class="h-3.5 w-3.5" />
            <span>{{ copiedId === "snippet" ? "Copied" : "Copy" }}</span>
          </button>
        </div>
        <pre class="overflow-x-auto p-4 text-[12px] font-mono leading-[1.6] text-[#E4E4E7]"><code>{{ codeSnippet }}</code></pre>
      </div>
    </div>
  </section>
</template>
