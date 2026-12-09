<script setup lang="ts">
import { computed, type Component } from "vue";
import { useRoute, useRouter } from "vue-router";
import {
  FileText,
  Plug,
  Swords,
  Users,
  Wrench,
  Zap,
} from "@lucide/vue";
import PluginsTeamsApp from "@/components/plugins/PluginsTeamsApp.vue";
import PluginsCompareApp from "@/components/plugins/PluginsCompareApp.vue";
import PluginsToolsApp from "@/components/plugins/PluginsToolsApp.vue";
import PluginsModelBypassApp from "@/components/plugins/PluginsModelBypassApp.vue";
import PluginsPrdBuilderApp from "@/components/plugins/PluginsPrdBuilderApp.vue";

export type PluginAppId =
  | "teams"
  | "compare-models"
  | "tools"
  | "model-bypass"
  | "prd-builder";

interface PluginAppMeta {
  id: PluginAppId;
  name: string;
  subtitle: string;
  icon: Component;
  component: Component;
}

const APPS: PluginAppMeta[] = [
  {
    id: "teams",
    name: "Teams",
    subtitle: "Multi-tenant keys & budget",
    icon: Users,
    component: PluginsTeamsApp,
  },
  {
    id: "compare-models",
    name: "Compare Models",
    subtitle: "Uji prompt paralel 4 slot",
    icon: Swords,
    component: PluginsCompareApp,
  },
  {
    id: "tools",
    name: "Tools",
    subtitle: "Plugins, CLI & translator",
    icon: Wrench,
    component: PluginsToolsApp,
  },
  {
    id: "model-bypass",
    name: "Model Bypass",
    subtitle: "Kernel & targeted rules",
    icon: Zap,
    component: PluginsModelBypassApp,
  },
  {
    id: "prd-builder",
    name: "PRD Builder",
    subtitle: "One-shot streaming PRD",
    icon: FileText,
    component: PluginsPrdBuilderApp,
  },
];

const route = useRoute();
const router = useRouter();

const activeAppId = computed<PluginAppId>(() => {
  const param = typeof route.params.app === "string" ? route.params.app : "";
  const match = APPS.find((app) => app.id === param);
  return match ? match.id : "teams";
});

const activeApp = computed<PluginAppMeta>(
  () => APPS.find((app) => app.id === activeAppId.value) ?? APPS[0]!,
);

function selectApp(id: PluginAppId) {
  const targetPath = `/plugins/${id}`;
  if (route.path !== targetPath) {
    void router.push(targetPath);
  }
}
</script>

<template>
  <div class="mx-auto w-full max-w-6xl space-y-5">
    <!-- Apps Hub Launcher Header -->
    <section class="rounded-[8px] border border-[#27272A] bg-[#111114] p-4 space-y-3.5">
      <div class="flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between">
        <div class="flex items-center gap-3 min-w-0">
          <div class="flex h-9 w-9 shrink-0 items-center justify-center rounded-[7px] border border-[#27272A] bg-[#0B0B0E] text-[#F97316]">
            <Plug class="h-4 w-4" />
          </div>
          <div class="min-w-0">
            <div class="flex items-center gap-2">
              <h2 class="font-display text-[17px] font-semibold tracking-tight text-[#FAFAFA]">
                Plugins & Apps
              </h2>
              <span class="rounded-[4px] border border-[#27272A] bg-[#09090B] px-1.5 py-0.5 font-mono text-[10px] text-[#A1A1AA]">
                {{ APPS.length }} Apps
              </span>
            </div>
            <p class="text-[12px] text-[#71717A]">
              Pilih aplikasi bawaan Nexrouter di bawah untuk mengelola Teams, Compare Models, Tools, Model Bypass, atau PRD Builder.
            </p>
          </div>
        </div>
      </div>

      <!-- 5-Tile App Switcher -->
      <div class="grid grid-cols-2 gap-2.5 sm:grid-cols-3 lg:grid-cols-5">
        <button
          v-for="app in APPS"
          :key="app.id"
          type="button"
          :class="[
            'group flex items-start gap-2.5 rounded-[7px] border p-2.5 text-left transition-colors cursor-pointer',
            activeAppId === app.id
              ? 'border-[#F97316]/60 bg-[#F97316]/10'
              : 'border-[#27272A] bg-[#0B0B0E] hover:border-[#3F3F46] hover:bg-[#141418]',
          ]"
          @click="selectApp(app.id)"
        >
          <div
            :class="[
              'flex h-8 w-8 shrink-0 items-center justify-center rounded-[6px] border transition-colors',
              activeAppId === app.id
                ? 'border-[#F97316]/40 bg-[#F97316]/15 text-[#F97316]'
                : 'border-[#27272A] bg-[#111114] text-[#A1A1AA] group-hover:text-[#FAFAFA]',
            ]"
          >
            <component :is="app.icon" class="h-4 w-4" />
          </div>
          <div class="min-w-0">
            <div
              :class="[
                'truncate text-[12.5px] font-semibold',
                activeAppId === app.id ? 'text-[#FAFAFA]' : 'text-[#D4D4D8] group-hover:text-[#FAFAFA]',
              ]"
            >
              {{ app.name }}
            </div>
            <div class="truncate text-[11px] text-[#71717A]">
              {{ app.subtitle }}
            </div>
          </div>
        </button>
      </div>
    </section>

    <!-- Active App Workspace (preserved across switches with KeepAlive) -->
    <KeepAlive>
      <component :is="activeApp.component" :key="activeApp.id" />
    </KeepAlive>
  </div>
</template>
