<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from "vue";
import { Check, ChevronDown } from "@lucide/vue";

export interface SelectOption<T extends string = string> {
  value: T;
  label: string;
  description?: string;
}

const props = withDefaults(
  defineProps<{
    modelValue: string;
    options: SelectOption[];
    placeholder?: string;
    ariaLabel?: string;
    disabled?: boolean;
    fullWidth?: boolean;
    surface?: "base" | "elevated";
  }>(),
  {
    placeholder: "Pilih opsi...",
    ariaLabel: undefined,
    disabled: false,
    fullWidth: false,
    surface: "base",
  },
);

const emit = defineEmits<{
  "update:modelValue": [value: string];
}>();

const open = ref(false);
const highlightedIndex = ref(-1);
const triggerRef = ref<HTMLButtonElement | null>(null);
const menuRef = ref<HTMLDivElement | null>(null);
const menuStyle = ref<Record<string, string>>({});

const selectedOption = computed(
  () => props.options.find((opt) => opt.value === props.modelValue) ?? null,
);

function updatePosition() {
  const el = triggerRef.value;
  if (!el) return;
  const rect = el.getBoundingClientRect();
  const estHeight = Math.min(280, props.options.length * 44 + 16);
  const spaceBelow = window.innerHeight - rect.bottom;
  const openUpward = spaceBelow < estHeight && rect.top > estHeight;

  const minW = Math.max(rect.width, 180);
  const left = Math.min(rect.left, window.innerWidth - minW - 12);

  menuStyle.value = {
    position: "fixed",
    left: `${Math.max(12, left)}px`,
    minWidth: `${minW}px`,
    width: props.fullWidth ? `${rect.width}px` : "max-content",
    maxWidth: "calc(100vw - 24px)",
    zIndex: "80",
    ...(openUpward
      ? { bottom: `${window.innerHeight - rect.top + 6}px` }
      : { top: `${rect.bottom + 6}px` }),
  };
}

async function openMenu() {
  if (props.disabled) return;
  open.value = true;
  const currentIdx = props.options.findIndex((o) => o.value === props.modelValue);
  highlightedIndex.value = currentIdx >= 0 ? currentIdx : 0;
  await nextTick();
  updatePosition();
}

function closeMenu() {
  open.value = false;
}

function toggleMenu() {
  if (open.value) closeMenu();
  else openMenu();
}

function selectOption(opt: SelectOption) {
  emit("update:modelValue", opt.value);
  closeMenu();
  triggerRef.value?.focus();
}

function handleTriggerKeydown(event: KeyboardEvent) {
  if (props.disabled) return;
  if (event.key === "ArrowDown" || event.key === "ArrowUp") {
    event.preventDefault();
    if (!open.value) {
      openMenu();
      return;
    }
    const len = props.options.length;
    if (len === 0) return;
    const delta = event.key === "ArrowDown" ? 1 : -1;
    highlightedIndex.value = (highlightedIndex.value + delta + len) % len;
  } else if (event.key === "Home" && open.value) {
    event.preventDefault();
    highlightedIndex.value = 0;
  } else if (event.key === "End" && open.value) {
    event.preventDefault();
    highlightedIndex.value = Math.max(0, props.options.length - 1);
  } else if ((event.key === "Enter" || event.key === " ") && open.value) {
    event.preventDefault();
    const opt = props.options[highlightedIndex.value];
    if (opt) selectOption(opt);
  } else if (event.key === "Escape" && open.value) {
    event.preventDefault();
    event.stopPropagation();
    closeMenu();
  } else if (event.key === "Tab" && open.value) {
    closeMenu();
  }
}

function handleOutsideClick(event: MouseEvent) {
  if (!open.value) return;
  const target = event.target as Node;
  if (triggerRef.value?.contains(target) || menuRef.value?.contains(target)) return;
  closeMenu();
}

function handleViewportChange() {
  if (open.value) updatePosition();
}

watch(open, (isOpen) => {
  if (isOpen) {
    window.addEventListener("resize", handleViewportChange);
    window.addEventListener("scroll", handleViewportChange, true);
  } else {
    window.removeEventListener("resize", handleViewportChange);
    window.removeEventListener("scroll", handleViewportChange, true);
  }
});

onMounted(() => document.addEventListener("mousedown", handleOutsideClick));
onUnmounted(() => {
  document.removeEventListener("mousedown", handleOutsideClick);
  window.removeEventListener("resize", handleViewportChange);
  window.removeEventListener("scroll", handleViewportChange, true);
});
</script>

<template>
  <button
    ref="triggerRef"
    type="button"
    role="combobox"
    aria-haspopup="listbox"
    :aria-expanded="open"
    :aria-label="props.ariaLabel"
    :disabled="props.disabled"
    :class="[
      'inline-flex h-9 items-center justify-between gap-2.5 rounded-[6px] border px-3 text-left text-[13px] transition-colors duration-150 focus:outline-none focus-visible:ring-2 focus-visible:ring-[#71717A] cursor-pointer disabled:opacity-50 disabled:cursor-not-allowed',
      props.fullWidth ? 'w-full' : 'min-w-[120px] sm:min-w-[155px] max-w-full',
      open
        ? 'border-[#71717A]'
        : 'border-[#27272A] hover:border-[#3F3F46]',
      props.surface === 'elevated' ? 'bg-[#09090B]' : 'bg-[#0C0C0F]',
    ]"
    @click="toggleMenu"
    @keydown="handleTriggerKeydown"
  >
    <span :class="['truncate font-mono text-[12px]', selectedOption ? 'text-[#F4F4F5]' : 'text-[#71717A]']">
      {{ selectedOption ? selectedOption.label : props.placeholder }}
    </span>
    <ChevronDown
      :class="[
        'h-3.5 w-3.5 shrink-0 text-[#71717A] transition-transform duration-150',
        open ? 'rotate-180 text-[#FAFAFA]' : '',
      ]"
    />
  </button>

  <Teleport to="body">
    <Transition
      enter-active-class="transition duration-150 ease-out"
      enter-from-class="opacity-0 -translate-y-1 scale-[0.98]"
      enter-to-class="opacity-100 translate-y-0 scale-100"
      leave-active-class="transition duration-100 ease-in"
      leave-from-class="opacity-100 translate-y-0 scale-100"
      leave-to-class="opacity-0 -translate-y-1 scale-[0.98]"
    >
      <div
        v-if="open"
        ref="menuRef"
        :style="menuStyle"
        role="listbox"
        class="max-h-64 overflow-y-auto rounded-[8px] border border-[#27272A] bg-[#111114] p-1 shadow-[0_16px_40px_rgba(0,0,0,0.75)]"
      >
        <button
          v-for="(opt, idx) in props.options"
          :key="opt.value"
          type="button"
          role="option"
          :aria-selected="opt.value === props.modelValue"
          :class="[
            'flex min-h-9 w-full items-center justify-between gap-3 rounded-[5px] px-3 py-1.5 text-left transition-colors cursor-pointer',
            opt.value === props.modelValue
              ? 'bg-[#18181B] text-[#FAFAFA] font-medium'
              : idx === highlightedIndex
                ? 'bg-[#18181B] text-[#FAFAFA]'
                : 'text-[#A1A1AA] hover:bg-[#18181B] hover:text-[#FAFAFA]',
          ]"
          @mouseenter="highlightedIndex = idx"
          @click="selectOption(opt)"
        >
          <div class="min-w-0">
            <div class="truncate text-[13px]">{{ opt.label }}</div>
            <div v-if="opt.description" class="truncate font-mono text-[11px] text-[#71717A]">
              {{ opt.description }}
            </div>
          </div>
          <Check
            v-if="opt.value === props.modelValue"
            class="h-3.5 w-3.5 shrink-0 text-[#FAFAFA]"
          />
        </button>
      </div>
    </Transition>
  </Teleport>
</template>
