<script setup lang="ts">
import { nextTick, onMounted, onUnmounted, ref, watch, type Component } from "vue";
import { ChevronDown } from "@lucide/vue";

export interface DropdownActionItem {
  id: string;
  label: string;
  description?: string;
  icon?: Component;
  iconColor?: string;
}

const props = withDefaults(
  defineProps<{
    label: string;
    items: DropdownActionItem[];
    icon?: Component;
    align?: "left" | "right";
    variant?: "primary" | "ghost";
  }>(),
  {
    icon: undefined,
    align: "right",
    variant: "primary",
  },
);

const emit = defineEmits<{
  select: [id: string];
}>();

const open = ref(false);
const triggerRef = ref<HTMLButtonElement | null>(null);
const menuRef = ref<HTMLDivElement | null>(null);
const menuStyle = ref<Record<string, string>>({});

function updatePosition() {
  const el = triggerRef.value;
  if (!el) return;
  const rect = el.getBoundingClientRect();
  const minW = Math.max(rect.width, 220);
  const left =
    props.align === "right"
      ? Math.max(12, rect.right - minW)
      : Math.min(rect.left, window.innerWidth - minW - 12);

  menuStyle.value = {
    position: "fixed",
    top: `${rect.bottom + 6}px`,
    left: `${left}px`,
    minWidth: `${minW}px`,
    maxWidth: "calc(100vw - 24px)",
    zIndex: "80",
  };
}

async function toggleMenu() {
  open.value = !open.value;
  if (open.value) {
    await nextTick();
    updatePosition();
  }
}

function chooseItem(id: string) {
  open.value = false;
  emit("select", id);
}

function handleOutsideClick(event: MouseEvent) {
  if (!open.value) return;
  const target = event.target as Node;
  if (triggerRef.value?.contains(target) || menuRef.value?.contains(target)) return;
  open.value = false;
}

function handleKeydown(event: KeyboardEvent) {
  if (event.key === "Escape" && open.value) {
    open.value = false;
    triggerRef.value?.focus();
  }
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

onMounted(() => {
  document.addEventListener("mousedown", handleOutsideClick);
  window.addEventListener("keydown", handleKeydown);
});

onUnmounted(() => {
  document.removeEventListener("mousedown", handleOutsideClick);
  window.removeEventListener("keydown", handleKeydown);
  window.removeEventListener("resize", handleViewportChange);
  window.removeEventListener("scroll", handleViewportChange, true);
});
</script>

<template>
  <button
    ref="triggerRef"
    type="button"
    aria-haspopup="menu"
    :aria-expanded="open"
    :class="[
      'cs-btn h-9 px-3 text-[12px]',
      props.variant === 'primary' ? 'cs-btn-primary' : 'cs-btn-ghost',
    ]"
    @click="toggleMenu"
  >
    <component :is="props.icon" v-if="props.icon" class="h-3.5 w-3.5 shrink-0" />
    <span>{{ props.label }}</span>
    <ChevronDown
      :class="['h-3.5 w-3.5 shrink-0 transition-transform duration-150', open ? 'rotate-180' : '']"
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
        role="menu"
        class="rounded-[8px] border border-[#27272A] bg-[#111114] p-1 shadow-[0_16px_40px_rgba(0,0,0,0.75)]"
      >
        <button
          v-for="item in props.items"
          :key="item.id"
          type="button"
          role="menuitem"
          class="flex min-h-9 w-full items-center gap-2.5 rounded-[5px] px-3 py-1.5 text-left text-[13px] text-[#D4D4D8] hover:bg-[#18181B] hover:text-[#FAFAFA] cursor-pointer transition-colors"
          @click="chooseItem(item.id)"
        >
          <component
            :is="item.icon"
            v-if="item.icon"
            class="h-4 w-4 shrink-0 text-[#A1A1AA]"
          />
          <div class="min-w-0">
            <div class="truncate font-medium">{{ item.label }}</div>
            <div v-if="item.description" class="truncate font-mono text-[11px] text-[#71717A]">
              {{ item.description }}
            </div>
          </div>
        </button>
      </div>
    </Transition>
  </Teleport>
</template>
