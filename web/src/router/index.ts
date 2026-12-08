import { createRouter, createWebHistory } from "vue-router";
import DashboardLayout from "@/layouts/DashboardLayout.vue";
import EndpointView from "@/views/EndpointView.vue";
import ProviderView from "@/views/ProviderView.vue";
import ProviderDetailView from "@/views/ProviderDetailView.vue";
import CombosView from "@/views/CombosView.vue";
import ModelsView from "@/views/ModelsView.vue";
import OAuthCallbackView from "@/views/OAuthCallbackView.vue";
import LoginView from "@/views/LoginView.vue";
import DemoPlaceholderView from "@/views/DemoPlaceholderView.vue";
import { NAV_ITEMS } from "@/data/navigation";
import { fetchAuthStatus } from "@/lib/auth";

const navRoutes = NAV_ITEMS.map((item) => ({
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
            : DemoPlaceholderView,
  meta: { title: item.label },
}));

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
