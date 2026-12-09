import { createRouter, createWebHistory } from "vue-router";
import DashboardLayout from "@/layouts/DashboardLayout.vue";
import EndpointView from "@/views/EndpointView.vue";
import ProviderView from "@/views/ProviderView.vue";
import ProviderDetailView from "@/views/ProviderDetailView.vue";
import CombosView from "@/views/CombosView.vue";
import ModelsView from "@/views/ModelsView.vue";
import UsageView from "@/views/UsageView.vue";
import QuotaView from "@/views/QuotaView.vue";
import TokenSaverView from "@/views/TokenSaverView.vue";
import PluginsView from "@/views/PluginsView.vue";
import ProxyPoolsView from "@/views/ProxyPoolsView.vue";
import ConsoleLogView from "@/views/ConsoleLogView.vue";
import SettingsView from "@/views/SettingsView.vue";
import MediaEngineView from "@/views/MediaEngineView.vue";
import OAuthCallbackView from "@/views/OAuthCallbackView.vue";
import LoginView from "@/views/LoginView.vue";
import DemoPlaceholderView from "@/views/DemoPlaceholderView.vue";
import { NAV_ITEMS } from "@/data/navigation";
import { MEDIA_ENGINES } from "@/data/mediaEngines";
import { fetchAuthStatus } from "@/lib/auth";

const mediaEngineByNavId = new Map(MEDIA_ENGINES.map((e) => [e.navId, e.id]));

const navRoutes = NAV_ITEMS.map((item) => {
  const mediaEngineId = mediaEngineByNavId.get(item.id);
  return {
    path: item.path.replace(/^\//, ""),
    name: item.name,
    component:
      item.id === "endpoint"
        ? EndpointView
        : item.id === "provider"
          ? ProviderView
          : item.id === "combos"
            ? CombosView
            : item.id === "models"
              ? ModelsView
              : item.id === "usage"
                ? UsageView
                : item.id === "quota"
                  ? QuotaView
                  : item.id === "token-saver"
                    ? TokenSaverView
                    : item.id === "plugins"
                      ? PluginsView
                      : item.id === "proxy-pools"
                        ? ProxyPoolsView
                        : item.id === "console-log"
                          ? ConsoleLogView
                        : item.id === "settings"
                          ? SettingsView
                          : mediaEngineId
                            ? MediaEngineView
                            : DemoPlaceholderView,
    meta: mediaEngineId
      ? { title: item.label, engineId: mediaEngineId }
      : { title: item.label },
  };
});

const router = createRouter({
  history: createWebHistory(import.meta.env.BASE_URL),
  routes: [
    {
      path: "/",
      component: DashboardLayout,
      children: [
        {
          path: "",
          redirect: "/endpoint",
        },
        ...navRoutes,
        {
          path: "plugins/:app",
          name: "plugins-app",
          component: PluginsView,
          meta: { title: "Plugins" },
        },
        {
          path: "provider/:id",
          name: "provider-detail",
          component: ProviderDetailView,
          meta: { title: "Provider Detail" },
        },
      ],
    },
    {
      path: "/login",
      name: "login",
      component: LoginView,
      meta: { title: "Masuk", public: true },
    },
    {
      path: "/callback",
      name: "oauth-callback",
      component: OAuthCallbackView,
      meta: { title: "OAuth Callback", public: true },
    },
    {
      path: "/:pathMatch(.*)*",
      redirect: "/endpoint",
    },
  ],
});

router.beforeEach(async (to) => {
  try {
    const status = await fetchAuthStatus();
    if (!to.meta?.public && status.requireLogin && !status.authenticated) {
      return { name: "login", query: { redirect: to.fullPath } };
    }
    if (to.name === "login" && status.requireLogin && status.authenticated) {
      return { path: "/endpoint" };
    }
  } catch {
    // Allow navigation when gateway health/status is temporarily unreachable.
  }
  return true;
});

router.afterEach((to) => {
  const title = typeof to.meta?.title === "string" ? to.meta.title : "Nexrouter";
  document.title = `${title} | Nexrouter`;
});

export default router;
