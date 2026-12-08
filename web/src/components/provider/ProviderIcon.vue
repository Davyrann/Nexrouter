<script setup lang="ts">
import { computed, ref, watch } from "vue";
import { getCachedAmbient, parseHexAmbient, sampleIconAmbient } from "@/lib/providerAmbient";

const ICON_FILE_MAP: Record<string, string> = {
  freepi: "freepi.svg",
  "kilo-free": "kilo-free.svg",
  jetbrains: "jetbrains.svg",
  "minimax-code": "minimax.png",
  "minimax-code-global": "minimax.png",
  gptme: "openai.png",
  "custom-openai": "custom-openai.svg",
  "custom-anthropic": "custom-anthropic.svg",
  "custom-moonshot": "custom-moonshot.svg",
};

const failedIds = new Set<string>();

const props = withDefaults(
  defineProps<{
    providerId: string;
    name: string;
    textIcon: string;
    color: string;
    size?: number;
  }>(),
  {
    size: 24,
  },
);

const emit = defineEmits<{
  ambient: [rgb: string];
}>();

const failed = ref(false);

const iconSrc = computed(() => {
  const id = props.providerId.trim().toLowerCase();
  if (!id || failedIds.has(id)) return null;
  const mapped = ICON_FILE_MAP[id];
  if (mapped) return `/providers/${mapped}`;
  return `/providers/${id}.png`;
});

watch(
  [() => props.providerId, () => props.color],
  ([nextId, nextColor]) => {
    failed.value = failedIds.has(nextId.trim().toLowerCase());
    const cached = getCachedAmbient(iconSrc.value);
    emit("ambient", cached ? cached.rgb : parseHexAmbient(nextColor).rgb);
  },
  { immediate: true },
);

function handleLoad(event: Event) {
  const img = event.target as HTMLImageElement | null;
  if (!img || !iconSrc.value) return;
  const sampled = sampleIconAmbient(img, iconSrc.value, props.color);
  emit("ambient", sampled.rgb);
}

function handleError() {
  failedIds.add(props.providerId.trim().toLowerCase());
  failed.value = true;
  emit("ambient", parseHexAmbient(props.color).rgb);
}
</script>

<template>
  <img
    v-if="iconSrc && !failed"
    :src="iconSrc"
    :alt="props.name"
    :width="props.size"
    :height="props.size"
    loading="lazy"
    decoding="async"
    class="max-h-full max-w-full object-contain"
    @load="handleLoad"
    @error="handleError"
  />
  <span
    v-else
    class="text-[12px] font-mono font-bold tracking-tight"
    :style="{ color: props.color }"
  >
    {{ props.textIcon }}
  </span>
</template>
