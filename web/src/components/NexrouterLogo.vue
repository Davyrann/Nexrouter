<script setup lang="ts">
withDefaults(
  defineProps<{
    size?: number;
  }>(),
  {
    size: 36,
  },
);
</script>

<template>
  <svg
    :width="size"
    :height="size"
    viewBox="0 0 512 512"
    fill="none"
    xmlns="http://www.w3.org/2000/svg"
    aria-hidden="true"
    class="shrink-0"
  >
    <rect x="16" y="16" width="480" height="480" rx="96" fill="#111114" stroke="#27272A" stroke-width="14" />
    <circle cx="256" cy="256" r="168" stroke="#FAFAFA" stroke-width="2.5" stroke-dasharray="8 14" opacity="0.14" />
    <path
      d="M148 364V164C148 150.745 158.745 140 172 140H176.2C185.76 140 194.42 145.68 198.24 154.44L313.76 357.56C317.58 366.32 326.24 372 335.8 372H340C353.255 372 364 361.255 364 348V148"
      stroke="#FAFAFA"
      stroke-width="38"
      stroke-linecap="round"
      stroke-linejoin="round"
    />
    <path
      d="M148 256H208M304 256H364"
      stroke="#A1A1AA"
      stroke-width="12"
      stroke-linecap="round"
      opacity="0.35"
    />
    <circle cx="148" cy="364" r="22" fill="#111114" stroke="#FAFAFA" stroke-width="10" />
    <circle cx="148" cy="148" r="22" fill="#FAFAFA" />
    <circle cx="256" cy="256" r="22" fill="#27272A" stroke="#FAFAFA" stroke-width="8" />
    <circle cx="364" cy="364" r="22" fill="#FAFAFA" />
    <circle cx="364" cy="148" r="22" fill="#111114" stroke="#FAFAFA" stroke-width="10" />
  </svg>
</template>
