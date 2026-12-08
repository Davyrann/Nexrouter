<script lang="ts">
const openModalStack: symbol[] = [];
</script>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, watch } from "vue";
import { X } from "@lucide/vue";

const props = withDefaults(
  defineProps<{
    open: boolean;
    title: string;
    subtitle?: string;
    size?: "sm" | "md" | "lg" | "xl";
    tone?: "default" | "primary" | "danger";
    closeOnBackdrop?: boolean;
    zIndex?: number;
  }>(),
  {
    subtitle: "",
    size: "md",
    tone: "default",
    closeOnBackdrop: true,
    zIndex: 50,
  },
);

const emit = defineEmits<{
  close: [];
}>();

const modalToken = Symbol("AppModal");

const widthClass = computed(() => {
  if (props.size === "sm") return "sm:max-w-sm";
  if (props.size === "lg") return "sm:max-w-xl";
  if (props.size === "xl") return "sm:max-w-2xl";
  return "sm:max-w-lg";
});

const headerToneClass = computed(() => {
  if (props.tone === "danger") return "bg-[#450A0A]/25";
  if (props.tone === "primary") return "bg-[#0C0C0F]";
  return "bg-[#0C0C0F]";
});

function handleKeydown(event: KeyboardEvent) {
  if (event.key !== "Escape" || !props.open) return;
  if (openModalStack[openModalStack.length - 1] !== modalToken) return;
  emit("close");
}

function handleBackdropClick() {
  if (props.closeOnBackdrop) {
    emit("close");
  }
}

function syncBodyLock() {
  if (typeof document === "undefined") return;
  document.body.style.overflow = openModalStack.length > 0 ? "hidden" : "";
}

watch(
  () => props.open,
  (isOpen) => {
    const idx = openModalStack.indexOf(modalToken);
    if (isOpen && idx === -1) {
      openModalStack.push(modalToken);
    } else if (!isOpen && idx !== -1) {
      openModalStack.splice(idx, 1);
    }
    syncBodyLock();
  },
  { immediate: true },
);

onMounted(() => window.addEventListener("keydown", handleKeydown));
onUnmounted(() => {
  window.removeEventListener("keydown", handleKeydown);
  const idx = openModalStack.indexOf(modalToken);
  if (idx !== -1) openModalStack.splice(idx, 1);
  syncBodyLock();
});
</script>

<template>
  <Teleport to="body">
    <Transition name="app-modal" :duration="{ enter: 240, leave: 180 }">
      <div
        v-if="props.open"
        :style="{ zIndex: props.zIndex }"
        class="app-modal-backdrop fixed inset-0 flex items-end sm:items-center justify-center bg-black/80 backdrop-blur-[2px] sm:p-4"
        role="dialog"
        aria-modal="true"
        :aria-label="props.title"
        @click.self="handleBackdropClick"
      >
        <div
          :class="[
            'app-modal-panel flex w-full max-h-[92dvh] flex-col overflow-hidden border border-[#27272A] bg-[#111114] shadow-[0_24px_64px_rgba(0,0,0,0.75)] rounded-t-[16px] sm:rounded-[10px]',
            widthClass,
          ]"
        >
          <!-- Mobile Sheet Handle -->
          <div class="flex justify-center pt-2.5 pb-1 sm:hidden" :class="headerToneClass">
            <span class="h-1 w-10 rounded-full bg-[#3F3F46]" aria-hidden="true" />
          </div>

          <!-- Sticky Modal Header -->
          <div
            :class="[
              'flex items-start justify-between gap-3 border-b border-[#1E1E22] px-5 py-4',
              headerToneClass,
            ]"
          >
            <div class="flex items-start gap-3 min-w-0">
              <slot name="icon" />
              <div class="min-w-0">
                <h3 class="font-display text-[16px] font-semibold leading-snug text-[#FAFAFA] truncate">
                  {{ props.title }}
                </h3>
                <p v-if="props.subtitle" class="mt-0.5 text-[12px] text-[#71717A]">
                  {{ props.subtitle }}
                </p>
              </div>
            </div>

            <button
              type="button"
              class="inline-flex h-8 w-8 shrink-0 items-center justify-center rounded-[6px] border border-transparent text-[#71717A] hover:border-[#27272A] hover:bg-[#18181B] hover:text-[#FAFAFA] focus:outline-none focus-visible:ring-2 focus-visible:ring-[#71717A] cursor-pointer transition-colors"
              aria-label="Tutup dialog"
              @click="emit('close')"
            >
              <X class="h-4 w-4" />
            </button>
          </div>

          <!-- Scrollable Modal Body -->
          <div class="flex-1 overflow-y-auto px-5 py-5 space-y-4">
            <slot />
          </div>

          <!-- Optional Sticky Footer -->
          <div
            v-if="$slots.footer"
            class="shrink-0 border-t border-[#1E1E22] bg-[#0C0C0F] px-5 sm:px-6 pt-4 pb-[calc(1rem+env(safe-area-inset-bottom,0px))]"
          >
            <slot name="footer" />
          </div>
        </div>
      </div>
    </Transition>
  </Teleport>
</template>

<style scoped>
/* Backdrop fade */
.app-modal-enter-active,
.app-modal-leave-active {
  transition: opacity 220ms ease-out;
}

.app-modal-leave-active {
  transition-duration: 180ms;
  transition-timing-function: ease-in;
}

.app-modal-enter-from,
.app-modal-leave-to {
  opacity: 0;
}

/* Mobile bottom-sheet slide-up / slide-down */
.app-modal-enter-active .app-modal-panel {
  transition:
    transform 240ms cubic-bezier(0.22, 1, 0.36, 1),
    opacity 200ms ease-out;
  will-change: transform, opacity;
}

.app-modal-leave-active .app-modal-panel {
  transition:
    transform 180ms cubic-bezier(0.4, 0, 1, 1),
    opacity 160ms ease-in;
  will-change: transform, opacity;
}

.app-modal-enter-from .app-modal-panel,
.app-modal-leave-to .app-modal-panel {
  transform: translateY(100%);
  opacity: 0.6;
}

/* Desktop dialog scale + subtle vertical lift */
@media (min-width: 640px) {
  .app-modal-enter-from .app-modal-panel {
    transform: translateY(12px) scale(0.96);
    opacity: 0;
  }

  .app-modal-leave-to .app-modal-panel {
    transform: translateY(8px) scale(0.97);
    opacity: 0;
  }
}

@media (prefers-reduced-motion: reduce) {
  .app-modal-enter-active,
  .app-modal-leave-active,
  .app-modal-enter-active .app-modal-panel,
  .app-modal-leave-active .app-modal-panel {
    transition: opacity 120ms linear;
  }

  .app-modal-enter-from .app-modal-panel,
  .app-modal-leave-to .app-modal-panel {
    transform: none;
  }
}
</style>
