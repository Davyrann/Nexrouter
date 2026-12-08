<script setup lang="ts">
import { onMounted, ref } from "vue";
import { Check, AlertTriangle } from "@lucide/vue";

const status = ref<"processing" | "success" | "error">("processing");
const message = ref("Completing authorization...");

onMounted(() => {
  const searchParams = new URLSearchParams(window.location.search);
  const hashRaw = window.location.hash.replace(/^#/, "");
  const hashParams = new URLSearchParams(hashRaw);

  const code =
    searchParams.get("code") ||
    hashParams.get("code") ||
    searchParams.get("refreshToken") ||
    searchParams.get("token") ||
    searchParams.get("access_token") ||
    hashParams.get("access_token") ||
    "";
  const state = searchParams.get("state") || hashParams.get("state") || "";
  const err = searchParams.get("error") || hashParams.get("error") || "";
  const errDesc = searchParams.get("error_description") || hashParams.get("error_description") || "";

  const payload = {
    type: "oauth_callback",
    code,
    state,
    error: err ? `${err}${errDesc ? ": " + errDesc : ""}` : "",
    fullUrl: window.location.href,
    ts: Date.now(),
  };

  try {
    if (typeof BroadcastChannel !== "undefined") {
      const bc = new BroadcastChannel("oauth_callback");
      bc.postMessage(payload);
      bc.close();
    }
  } catch {
    // BroadcastChannel unavailable
  }

  try {
    if (window.opener && !window.opener.closed) {
      window.opener.postMessage(payload, window.location.origin);
    }
  } catch {
    // Opener communication blocked
  }

  try {
    localStorage.setItem("nexroute_oauth_callback", JSON.stringify(payload));
  } catch {
    // Storage unavailable
  }

  if (payload.error) {
    status.value = "error";
    message.value = payload.error;
    return;
  }

  if (!code) {
    status.value = "error";
    message.value = "No authorization code or token was returned in the callback URL.";
    return;
  }

  status.value = "success";
  message.value = "Authorization received. You can return to Nexroute and close this tab.";
  window.setTimeout(() => {
    window.close();
  }, 1200);
});
</script>

<template>
  <main class="flex min-h-[100dvh] items-center justify-center bg-[#09090B] px-4 py-8 text-[#F4F4F5]">
    <section class="w-full max-w-md rounded-[10px] border border-[#27272A] bg-[#141418] p-1">
      <div class="rounded-[7px] border border-[#27272A] bg-[#0C0C0F] p-6 text-center space-y-4">
        <div
          v-if="status === 'error'"
          class="mx-auto flex h-11 w-11 items-center justify-center rounded-[8px] border border-[#7F1D1D] bg-[#450A0A]/40 text-[#FCA5A5]"
        >
          <AlertTriangle class="h-5 w-5" />
        </div>
        <div
          v-else
          class="mx-auto flex h-11 w-11 items-center justify-center rounded-[8px] border border-[#27272A] bg-[#18181B] text-[#22C55E]"
        >
          <Check class="h-5 w-5" />
        </div>

        <h1 class="font-display text-[17px] font-semibold text-[#FAFAFA]">
          {{ status === "error" ? "Authorization Failed" : "Authorization Complete" }}
        </h1>
        <p class="text-[13px] text-[#A1A1AA] leading-relaxed">
          {{ message }}
        </p>
      </div>
    </section>
  </main>
</template>
