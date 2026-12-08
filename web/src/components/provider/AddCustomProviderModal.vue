<script setup lang="ts">
import { computed, reactive, ref, watch } from "vue";
import { Terminal } from "@lucide/vue";
import { apiFetch, type ProviderNodeDTO } from "@/lib/api";
import AppModal from "@/components/AppModal.vue";
import AppSelect, { type SelectOption } from "@/components/AppSelect.vue";

const API_TYPE_OPTIONS: SelectOption[] = [
  {
    value: "chat",
    label: "Chat Completions",
    description: "/chat/completions (standar OpenAI)",
  },
  {
    value: "responses",
    label: "OpenAI Responses",
    description: "/responses (Responses API)",
  },
];

export type CustomVariant = "openai" | "anthropic" | "moonshot";

const props = defineProps<{
  open: boolean;
  variant: CustomVariant;
}>();

const emit = defineEmits<{
  close: [];
  created: [node: ProviderNodeDTO];
}>();

const saving = ref(false);
const error = ref<string | null>(null);

const form = reactive({
  name: "",
  prefix: "",
  baseUrl: "",
  apiType: "chat",
  models: "",
});

const preset = computed(() => {
  if (props.variant === "anthropic") {
    return {
      title: "Add Anthropic Compatible Provider",
      subtitle: "Hubungkan endpoint Messages API (/v1/messages) kustom.",
      type: "anthropic-compatible",
      namePlaceholder: "My Claude Proxy",
      prefixPlaceholder: "claude-proxy",
      urlPlaceholder: "https://api.example.com/v1",
    };
  }
  if (props.variant === "moonshot") {
    return {
      title: "Add Moonshot Compatible Provider",
      subtitle: "Preset endpoint kompatibel Moonshot / Kimi.",
      type: "openai-compatible",
      namePlaceholder: "Moonshot Kimi",
      prefixPlaceholder: "moonshot-custom",
      urlPlaceholder: "https://api.moonshot.cn/v1",
    };
  }
  return {
    title: "Add OpenAI Compatible Provider",
    subtitle: "Hubungkan vLLM, LiteLLM, LM Studio, atau gateway OpenAI lainnya.",
    type: "openai-compatible",
    namePlaceholder: "Local vLLM",
    prefixPlaceholder: "vllm",
    urlPlaceholder: "http://127.0.0.1:8000/v1",
  };
});

watch(
  () => [props.open, props.variant],
  () => {
    if (!props.open) return;
    error.value = null;
    form.name = props.variant === "moonshot" ? "Moonshot Compatible" : "";
    form.prefix = props.variant === "moonshot" ? "moonshot-custom" : "";
    form.baseUrl = props.variant === "moonshot" ? "https://api.moonshot.cn/v1" : "";
    form.apiType = "chat";
    form.models = "";
  },
);

async function submit() {
  if (!form.name.trim() || !form.prefix.trim() || !form.baseUrl.trim()) {
    error.value = "Name, Prefix, dan Base URL wajib diisi.";
    return;
  }
  saving.value = true;
  error.value = null;
  try {
    const res = await apiFetch<{ node: ProviderNodeDTO }>("/api/provider-nodes", {
      method: "POST",
      body: JSON.stringify({
        type: preset.value.type,
        name: form.name.trim(),
        prefix: form.prefix.trim(),
        baseUrl: form.baseUrl.trim(),
        apiType: form.apiType,
        models: form.models
          .split(",")
          .map((s) => s.trim())
          .filter(Boolean),
      }),
    });
    emit("created", res.node);
    emit("close");
  } catch (err) {
    error.value = err instanceof Error ? err.message : "Gagal membuat custom provider";
  } finally {
    saving.value = false;
  }
}
</script>

<template>
  <AppModal
    :open="props.open"
    :title="preset.title"
    :subtitle="preset.subtitle"
    tone="primary"
    @close="emit('close')"
  >
    <template #icon>
      <div class="flex h-9 w-9 shrink-0 items-center justify-center rounded-[6px] border border-[#27272A] bg-[#18181B] text-[#FAFAFA]">
        <Terminal class="h-4 w-4" />
      </div>
    </template>

    <form id="custom-provider-form" class="space-y-4" @submit.prevent="submit">
      <p v-if="error" class="rounded-[6px] border border-[#7F1D1D] bg-[#450A0A]/40 px-3 py-2 text-[13px] text-[#FCA5A5]">
        {{ error }}
      </p>

      <div class="grid gap-3 sm:grid-cols-2">
        <label class="block space-y-1.5">
          <span class="text-[12px] font-medium text-[#D4D4D8]">Display Name</span>
          <input
            v-model="form.name"
            type="text"
            required
            :placeholder="preset.namePlaceholder"
            class="cs-input h-9 w-full px-3 text-[13px] placeholder:text-[#52525B]"
          />
        </label>

        <label class="block space-y-1.5">
          <span class="text-[12px] font-medium text-[#D4D4D8]">Model Prefix</span>
          <input
            v-model="form.prefix"
            type="text"
            required
            :placeholder="preset.prefixPlaceholder"
            class="cs-input h-9 w-full px-3 text-[12px] font-mono placeholder:text-[#52525B]"
          />
        </label>
      </div>

      <label class="block space-y-1.5">
        <span class="text-[12px] font-medium text-[#D4D4D8]">Base URL</span>
        <input
          v-model="form.baseUrl"
          type="url"
          required
          :placeholder="preset.urlPlaceholder"
          class="cs-input h-9 w-full px-3 text-[12px] font-mono placeholder:text-[#52525B]"
        />
      </label>

      <div v-if="props.variant !== 'anthropic'" class="space-y-1.5">
        <span class="text-[12px] font-medium text-[#D4D4D8]">API Wire Type</span>
        <AppSelect
          v-model="form.apiType"
          :options="API_TYPE_OPTIONS"
          aria-label="API Wire Type"
          full-width
          surface="elevated"
        />
      </div>

      <label class="block space-y-1.5">
        <span class="text-[12px] font-medium text-[#D4D4D8]">Declared Models (comma separated)</span>
        <input
          v-model="form.models"
          type="text"
          placeholder="llama-3.3-70b, qwen-2.5-coder"
          class="cs-input h-9 w-full px-3 text-[12px] font-mono placeholder:text-[#52525B]"
        />
      </label>
    </form>

    <template #footer>
      <div class="flex items-center justify-end gap-2.5">
        <button type="button" class="cs-btn cs-btn-ghost h-9 px-4 text-[12px]" @click="emit('close')">
          Cancel
        </button>
        <button type="submit" form="custom-provider-form" class="cs-btn cs-btn-primary h-9 px-4 text-[12px]" :disabled="saving">
          {{ saving ? "Saving..." : "Save Provider" }}
        </button>
      </div>
    </template>
  </AppModal>
</template>
