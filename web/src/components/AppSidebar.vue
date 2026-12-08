<script setup lang="ts">
import { computed, onMounted, onUnmounted } from "vue";
import { useRoute, useRouter } from "vue-router";
import {
  CheckCircle2,
  ChevronLeft,
  ChevronRight,
  Download,
  LogOut,
  Share,
  Smartphone,
  X,
} from "@lucide/vue";
import AppModal from "@/components/AppModal.vue";
import NexrouterLogo from "@/components/NexrouterLogo.vue";
import { NAV_GROUPS, NAV_ITEMS } from "@/data/navigation";
import { usePwaInstall } from "@/composables/usePwaInstall";
import { authStatus, logoutDashboard } from "@/lib/auth";

const props = defineProps<{
  mobileOpen: boolean;
  collapsed: boolean;
  backendOnline: boolean | null;
}>();

const emit = defineEmits<{
  "update:mobileOpen": [value: boolean];
  "update:collapsed": [value: boolean];
}>();

const route = useRoute();
const router = useRouter();
const { isStandalone, isIos, canInstall, showIosGuide, triggerInstall } = usePwaInstall();

async function handleLogout() {
  await logoutDashboard();
  closeMobile();
  await router.replace("/login");
}

const groupedItems = computed(() =>
  NAV_GROUPS.map((group) => ({
    group,
    items: NAV_ITEMS.filter((item) => item.group === group),
  })),
);

const isItemActive = (path: string) =>
  route.path === path || route.path.startsWith(`${path}/`);

function closeMobile() {
  emit("update:mobileOpen", false);
}

function handleKeydown(event: KeyboardEvent) {
  if (event.key === "Escape" && props.mobileOpen && !showIosGuide.value) {
    closeMobile();
  }
}

onMounted(() => {
  window.addEventListener("keydown", handleKeydown);
});

onUnmounted(() => {
  window.removeEventListener("keydown", handleKeydown);
});
</script>

<template>
  <!-- Mobile backdrop -->
  <Transition
    enter-active-class="transition-opacity duration-200"
    enter-from-class="opacity-0"
    enter-to-class="opacity-100"
    leave-active-class="transition-opacity duration-150"
    leave-from-class="opacity-100"
    leave-to-class="opacity-0"
  >
    <div
      v-if="props.mobileOpen"
      class="fixed inset-0 z-40 bg-black/80 lg:hidden"
      aria-hidden="true"
      @click="closeMobile"
    />
  </Transition>

  <!-- Console Sidebar: fixed icon x-axis across expanded (264px) & collapsed (76px) -->
  <aside
    :class="[
      'fixed inset-y-0 left-0 z-50 flex flex-col border-r border-[#1E1E22] bg-[#0B0B0E] transition-[width,transform] duration-200 ease-[cubic-bezier(0.32,0.72,0,1)] pt-safe pb-safe pl-safe',
      props.mobileOpen ? 'translate-x-0 shadow-[0_12px_40px_rgba(0,0,0,0.65)]' : '-translate-x-full lg:translate-x-0',
      props.collapsed ? 'w-72 lg:w-[76px]' : 'w-72 lg:w-[264px]',
    ]"
    aria-label="Primary Navigation"
  >
    <!-- Brand Header -->
    <div class="relative flex h-[60px] items-center justify-between border-b border-[#1E1E22] pl-[20px] pr-4">
      <RouterLink
        to="/endpoint"
        class="flex min-w-0 items-center gap-3 overflow-hidden rounded-[6px] focus:outline-none focus-visible:ring-2 focus-visible:ring-[#71717A]"
        :title="props.collapsed ? 'Nexrouter' : undefined"
        @click="closeMobile"
      >
        <NexrouterLogo :size="34" />
        <div
          :class="[
            'min-w-0 whitespace-nowrap transition-opacity duration-150',
            props.collapsed ? 'lg:opacity-0 lg:pointer-events-none' : 'opacity-100',
          ]"
        >
          <div class="font-display truncate text-[15px] font-semibold tracking-tight text-[#FAFAFA]">
            nexroute
          </div>
          <div class="truncate font-mono text-[11px] text-[#71717A]">
            gateway console
          </div>
        </div>
      </RouterLink>

      <!-- Mobile close button -->
      <button
        type="button"
        class="inline-flex h-10 w-10 shrink-0 items-center justify-center rounded-[6px] text-[#A1A1AA] hover:bg-[#18181B] hover:text-[#FAFAFA] focus:outline-none focus-visible:ring-2 focus-visible:ring-[#71717A] lg:hidden cursor-pointer transition-colors duration-150"
        aria-label="Tutup menu navigasi"
        @click="closeMobile"
      >
        <X class="h-4 w-4" />
      </button>

      <!-- Desktop collapse/expand edge toggle -->
      <button
        type="button"
        class="hidden lg:inline-flex absolute -right-3 top-1/2 -translate-y-1/2 z-10 h-6 w-6 items-center justify-center rounded-[6px] border border-[#27272A] bg-[#111114] text-[#A1A1AA] hover:border-[#52525B] hover:text-[#FAFAFA] focus:outline-none focus-visible:ring-2 focus-visible:ring-[#71717A] cursor-pointer transition-colors duration-150"
        :aria-label="props.collapsed ? 'Perluas sidebar' : 'Ciutkan sidebar'"
        :title="props.collapsed ? 'Perluas sidebar' : 'Ciutkan sidebar'"
        @click="emit('update:collapsed', !props.collapsed)"
      >
        <ChevronRight v-if="props.collapsed" class="h-3.5 w-3.5" />
        <ChevronLeft v-else class="h-3.5 w-3.5" />
      </button>
    </div>

    <!-- Navigation Groups -->
    <nav class="flex-1 overflow-y-auto overflow-x-hidden px-3 py-4 space-y-5">
      <div v-for="section in groupedItems" :key="section.group" class="space-y-1">
        <div class="relative flex h-6 items-center px-[16px]">
          <span
            :class="[
              'whitespace-nowrap font-mono text-[11px] font-medium text-[#71717A] transition-opacity duration-150',
              props.collapsed ? 'lg:opacity-0' : 'opacity-100',
            ]"
          >
            // {{ section.group.toLowerCase() }}
          </span>
          <span
            aria-hidden="true"
            :class="[
              'hidden lg:block absolute left-1/2 top-1/2 h-px w-5 -translate-x-1/2 -translate-y-1/2 bg-[#27272A] transition-opacity duration-150',
              props.collapsed ? 'opacity-100' : 'opacity-0',
            ]"
          />
        </div>

        <RouterLink
          v-for="item in section.items"
          :key="item.id"
          :to="item.path"
          :title="props.collapsed ? item.label : undefined"
          :class="[
            'group relative flex h-10 items-center gap-3 overflow-hidden rounded-[6px] pl-[16px] pr-3 text-[13px] font-medium transition-colors duration-150 focus:outline-none focus-visible:ring-2 focus-visible:ring-[#71717A]',
            isItemActive(item.path)
              ? 'bg-[#18181B] text-[#FAFAFA] border border-[#27272A]'
              : 'border border-transparent text-[#A1A1AA] hover:bg-[#141418] hover:text-[#F4F4F5]',
          ]"
          @click="closeMobile"
        >
          <span
            v-if="isItemActive(item.path)"
            aria-hidden="true"
            class="absolute left-0 top-1.5 bottom-1.5 w-[2px] rounded-r bg-[#FAFAFA]"
          />
          <component
            :is="item.icon"
            :class="[
              'h-4 w-4 shrink-0 transition-colors duration-150',
              isItemActive(item.path)
                ? 'text-[#FAFAFA]'
                : 'text-[#71717A] group-hover:text-[#D4D4D8]',
            ]"
          />
          <span
            :class="[
              'truncate whitespace-nowrap transition-opacity duration-150',
              props.collapsed ? 'lg:opacity-0' : 'opacity-100',
            ]"
          >
            {{ item.label }}
          </span>
        </RouterLink>
      </div>
    </nav>

    <!-- Footer -->
    <div class="border-t border-[#1E1E22] px-3 py-3.5 space-y-2 overflow-hidden">
      <button
        v-if="canInstall"
        type="button"
        class="cs-btn cs-btn-primary h-10 w-full justify-start overflow-hidden pl-[16px] pr-3 text-[12px]"
        :title="isIos ? 'Install di iOS' : 'Install Nexrouter App'"
        @click="triggerInstall"
      >
        <span class="flex w-4 shrink-0 items-center justify-center">
          <Download class="h-4 w-4" />
        </span>
        <span
          :class="[
            'truncate whitespace-nowrap transition-opacity duration-150',
            props.collapsed ? 'lg:opacity-0' : 'opacity-100',
          ]"
        >
          {{ isIos ? "Install di iOS" : "Install App" }}
        </span>
      </button>

      <div
        v-else-if="isStandalone"
        class="flex h-9 items-center gap-3 overflow-hidden rounded-[6px] border border-[#27272A] bg-[#111114] pl-[16px] pr-3 text-[12px] font-mono text-[#D4D4D8]"
        title="Web App Terpasang"
      >
        <span class="flex w-4 shrink-0 items-center justify-center">
          <CheckCircle2 class="h-3.5 w-3.5 text-[#22C55E]" />
        </span>
        <span
          :class="[
            'truncate whitespace-nowrap transition-opacity duration-150',
            props.collapsed ? 'lg:opacity-0' : 'opacity-100',
          ]"
        >
          pwa:installed
        </span>
      </div>

      <!-- Real Gateway Connection State -->
      <div
        class="flex h-9 items-center gap-3 overflow-hidden rounded-[6px] border border-[#27272A] bg-[#111114] pl-[16px] pr-3 font-mono text-[12px] text-[#D4D4D8]"
        :title="
          props.backendOnline === true
            ? 'Gateway Online'
            : props.backendOnline === false
              ? 'Gateway Offline'
              : 'Memeriksa Gateway'
        "
      >
        <span class="flex w-4 shrink-0 items-center justify-center">
          <span
            :class="[
              'h-2 w-2 rounded-full',
              props.backendOnline === true
                ? 'bg-[#22C55E]'
                : props.backendOnline === false
                  ? 'bg-[#EF4444]'
                  : 'bg-[#71717A]',
            ]"
          />
        </span>
        <span
          :class="[
            'truncate whitespace-nowrap transition-opacity duration-150',
            props.collapsed ? 'lg:opacity-0' : 'opacity-100',
          ]"
        >
          {{
            props.backendOnline === true
              ? "status: online"
              : props.backendOnline === false
                ? "status: offline"
                : "status: checking"
          }}
        </span>
      </div>

      <button
        v-if="authStatus?.requireLogin"
        type="button"
        class="flex min-h-[44px] sm:min-h-0 sm:h-9 w-full items-center gap-3 overflow-hidden rounded-[6px] border border-[#27272A] bg-[#09090B] pl-[16px] pr-3 text-[12px] font-medium text-[#A1A1AA] hover:border-[#3F3F46] hover:bg-[#141418] hover:text-[#FAFAFA] cursor-pointer transition-colors"
        title="Keluar"
        @click="handleLogout"
      >
        <span class="flex w-4 shrink-0 items-center justify-center">
          <LogOut class="h-3.5 w-3.5" />
        </span>
        <span
          :class="[
            'truncate whitespace-nowrap transition-opacity duration-150',
            props.collapsed ? 'lg:opacity-0' : 'opacity-100',
          ]"
        >
          Keluar
        </span>
      </button>
    </div>
  </aside>

  <!-- iOS Safari Install Guide Modal -->
  <AppModal
    :open="showIosGuide"
    title="Install di iOS"
    subtitle="Safari Add to Home Screen"
    size="sm"
    @close="showIosGuide = false"
  >
    <template #icon>
      <NexrouterLogo :size="36" />
    </template>

    <ol class="space-y-3 text-[13px] text-[#D4D4D8]">
      <li class="flex items-center gap-3 rounded-[8px] border border-[#27272A] bg-[#09090B] p-3">
        <Share class="h-4 w-4 shrink-0 text-[#A1A1AA]" />
        <span>1. Ketuk tombol <strong>Share</strong> di bar Safari.</span>
      </li>
      <li class="flex items-center gap-3 rounded-[8px] border border-[#27272A] bg-[#09090B] p-3">
        <Smartphone class="h-4 w-4 shrink-0 text-[#FAFAFA]" />
        <span>2. Pilih <strong>Add to Home Screen</strong> lalu ketuk <strong>Add</strong>.</span>
      </li>
    </ol>

    <template #footer>
      <button
        type="button"
        class="cs-btn cs-btn-primary h-10 w-full text-[13px]"
        @click="showIosGuide = false"
      >
        Mengerti
      </button>
    </template>
  </AppModal>
</template>
