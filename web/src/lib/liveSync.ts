import { onBeforeUnmount, onMounted, ref } from "vue";

export type LiveStatus = "connecting" | "live" | "reconnecting" | "offline";

export const liveStatus = ref<LiveStatus>("connecting");
export const liveHealthPayload = ref<Record<string, unknown> | null>(null);

interface Subscription {
  topics: Set<string>;
  handler: (topic: string) => void;
  timer: number | null;
  pendingTopic: string;
}

const subscribers = new Set<Subscription>();
let source: EventSource | null = null;
let refCount = 0;
let reconnectTimer: number | null = null;
let needsReconnectNotice = false;

function dispatchTopic(topic: string) {
  for (const sub of subscribers) {
    if (!sub.topics.has("*") && !sub.topics.has(topic)) continue;
    sub.pendingTopic = topic;
    if (sub.timer !== null) {
      window.clearTimeout(sub.timer);
    }
    sub.timer = window.setTimeout(() => {
      sub.timer = null;
      const t = sub.pendingTopic;
      sub.pendingTopic = "";
      sub.handler(t);
    }, 100);
  }
}

function connectStream() {
  if (source || typeof EventSource === "undefined") return;
  liveStatus.value = needsReconnectNotice ? "reconnecting" : "connecting";

  const es = new EventSource("/api/events/stream", { withCredentials: true });
  source = es;

  es.addEventListener("health", (ev) => {
    try {
      const data = JSON.parse((ev as MessageEvent).data) as Record<string, unknown>;
      liveHealthPayload.value = data;
    } catch {
      // ignore malformed heartbeat payload
    }
    const wasDown = needsReconnectNotice;
    needsReconnectNotice = false;
    liveStatus.value = "live";
    if (wasDown) {
      dispatchTopic("reconnect");
    }
  });

  es.addEventListener("change", (ev) => {
    liveStatus.value = "live";
    try {
      const data = JSON.parse((ev as MessageEvent).data) as { topic?: string };
      if (data.topic) {
        dispatchTopic(data.topic);
      }
    } catch {
      // ignore malformed change payload
    }
  });

  es.onerror = () => {
    needsReconnectNotice = true;
    liveStatus.value = es.readyState === EventSource.CLOSED ? "offline" : "reconnecting";
    if (es.readyState === EventSource.CLOSED) {
      es.close();
      if (source === es) {
        source = null;
      }
      if (refCount > 0 && reconnectTimer === null) {
        reconnectTimer = window.setTimeout(() => {
          reconnectTimer = null;
          if (refCount > 0) connectStream();
        }, 2500);
      }
    }
  };
}

function retainLiveSync() {
  refCount++;
  connectStream();
}

function releaseLiveSync() {
  refCount = Math.max(0, refCount - 1);
  if (refCount === 0) {
    if (reconnectTimer !== null) {
      window.clearTimeout(reconnectTimer);
      reconnectTimer = null;
    }
    if (source) {
      source.close();
      source = null;
    }
    needsReconnectNotice = false;
  }
}

export function useLiveSyncHost() {
  onMounted(retainLiveSync);
  onBeforeUnmount(releaseLiveSync);
  return {
    status: liveStatus,
    health: liveHealthPayload,
    reconnectNow: () => {
      if (source) {
        source.close();
        source = null;
      }
      connectStream();
    },
  };
}

export function useLiveTopics(topics: string[], handler: (topic: string) => void) {
  const sub: Subscription = {
    topics: new Set(topics),
    handler,
    timer: null,
    pendingTopic: "",
  };

  onMounted(() => {
    subscribers.add(sub);
    retainLiveSync();
  });

  onBeforeUnmount(() => {
    subscribers.delete(sub);
    if (sub.timer !== null) {
      window.clearTimeout(sub.timer);
      sub.timer = null;
    }
    releaseLiveSync();
  });
}
