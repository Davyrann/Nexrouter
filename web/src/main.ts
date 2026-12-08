import { createApp } from "vue";
import App from "./App.vue";
import router from "./router";
import "./style.css";

if ("serviceWorker" in navigator) {
  window.addEventListener("load", () => {
    navigator.serviceWorker.register("/sw.js").catch(() => {
      // Service worker registration is non-blocking.
    });
  });
}

const app = createApp(App);
app.use(router);
app.mount("#app");
