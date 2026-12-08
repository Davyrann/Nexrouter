import { computed, onMounted, onUnmounted, ref } from "vue";

interface BeforeInstallPromptEvent extends Event {
  prompt: () => Promise<void>;
  userChoice: Promise<{ outcome: "accepted" | "dismissed"; platform: string }>;
}

export function usePwaInstall() {
  const deferredPrompt = ref<BeforeInstallPromptEvent | null>(null);
  const isStandalone = ref(false);
  const isIos = ref(false);
  const showIosGuide = ref(false);

  function checkEnvironment() {
    const standaloneMatch = window.matchMedia("(display-mode: standalone)").matches;
    const iosStandalone = (window.navigator as Navigator & { standalone?: boolean }).standalone === true;
    isStandalone.value = standaloneMatch || iosStandalone;

    const ua = window.navigator.userAgent;
    isIos.value = /iPhone|iPad|iPod/i.test(ua) || (navigator.platform === "MacIntel" && navigator.maxTouchPoints > 1);
  }

  function handleBeforeInstallPrompt(event: Event) {
    event.preventDefault();
    deferredPrompt.value = event as BeforeInstallPromptEvent;
  }

  function handleAppInstalled() {
    deferredPrompt.value = null;
    isStandalone.value = true;
    showIosGuide.value = false;
  }

  const canInstall = computed(() => {
    if (isStandalone.value) return false;
    return deferredPrompt.value !== null || isIos.value;
  });

  async function triggerInstall() {
    if (deferredPrompt.value) {
      await deferredPrompt.value.prompt();
      const choice = await deferredPrompt.value.userChoice;
      if (choice.outcome === "accepted") {
        deferredPrompt.value = null;
      }
      return;
    }

    if (isIos.value) {
      showIosGuide.value = true;
    }
  }

  onMounted(() => {
    checkEnvironment();
    window.addEventListener("beforeinstallprompt", handleBeforeInstallPrompt);
    window.addEventListener("appinstalled", handleAppInstalled);
  });

  onUnmounted(() => {
    window.removeEventListener("beforeinstallprompt", handleBeforeInstallPrompt);
    window.removeEventListener("appinstalled", handleAppInstalled);
  });

  return {
    isStandalone,
    isIos,
    canInstall,
    showIosGuide,
    triggerInstall,
  };
}
