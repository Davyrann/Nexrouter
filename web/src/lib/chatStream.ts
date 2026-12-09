export interface ChatStreamMessage {
  role: "system" | "user" | "assistant";
  content: string;
}

export interface ChatUsageDTO {
  prompt_tokens?: number;
  completion_tokens?: number;
  total_tokens?: number;
}

export interface StreamChatResult {
  kind: "text" | "thinking" | "empty";
  text: string;
  thinking: string;
  finishReason: string;
  usage: ChatUsageDTO | null;
  ms: number;
  ttftMs: number | null;
}

export interface StreamChatOptions {
  model: string;
  messages: ChatStreamMessage[];
  signal?: AbortSignal;
  maxTokens?: number;
  stream?: boolean;
  endpoint?: string;
  onDelta?: (chunk: string) => void;
  onThinking?: (chunk: string) => void;
}

function collectUsage(seen: ChatUsageDTO | null, candidate: unknown): ChatUsageDTO | null {
  if (!candidate || typeof candidate !== "object") return seen;
  const u = candidate as ChatUsageDTO;
  const has = u.prompt_tokens ?? u.completion_tokens ?? u.total_tokens;
  return has !== undefined ? u : seen;
}

export async function streamDashboardChat(opts: StreamChatOptions): Promise<StreamChatResult> {
  const started = Date.now();
  const stream = opts.stream ?? true;
  const endpoint = opts.endpoint ?? "/api/dashboard/chat/completions";

  const body: Record<string, unknown> = {
    model: opts.model,
    messages: opts.messages,
  };
  if (opts.maxTokens && opts.maxTokens > 0) {
    body.max_tokens = opts.maxTokens;
  }
  if (stream) {
    body.stream = true;
  }

  const res = await fetch(endpoint, {
    method: "POST",
    credentials: "include",
    headers: { "Content-Type": "application/json" },
    signal: opts.signal,
    body: JSON.stringify(body),
  });

  if (!res.ok) {
    const raw = await res.text();
    let msg = `HTTP ${res.status}`;
    if (raw) {
      try {
        const parsed = JSON.parse(raw) as { error?: { message?: string } | string; message?: string };
        const e = typeof parsed.error === "string" ? parsed.error : parsed.error?.message;
        msg = e || parsed.message || msg;
      } catch {
        msg = raw.slice(0, 240);
      }
    }
    throw new Error(msg);
  }

  const contentType = res.headers.get("content-type") || "";
  if (!stream || !res.body || !contentType.includes("event-stream")) {
    const json = (await res.json().catch(() => ({}))) as {
      choices?: Array<{
        finish_reason?: string;
        message?: { content?: string; reasoning_content?: string };
      }>;
      usage?: ChatUsageDTO;
    };
    const msg = json.choices?.[0]?.message;
    const text = typeof msg?.content === "string" ? msg.content : "";
    const thinking = typeof msg?.reasoning_content === "string" ? msg.reasoning_content : "";
    if (text && opts.onDelta) opts.onDelta(text);
    if (thinking && opts.onThinking) opts.onThinking(thinking);
    const ms = Date.now() - started;
    const kind = text.trim() ? "text" : thinking.trim() ? "thinking" : "empty";
    return {
      kind,
      text,
      thinking,
      finishReason: json.choices?.[0]?.finish_reason || "",
      usage: json.usage || null,
      ms,
      ttftMs: kind === "empty" ? null : ms,
    };
  }

  const reader = res.body.getReader();
  const decoder = new TextDecoder();
  let buffer = "";
  let text = "";
  let thinking = "";
  let usage: ChatUsageDTO | null = null;
  let finishReason = "";
  let ttftMs: number | null = null;

  while (true) {
    const { done, value } = await reader.read();
    if (done) break;
    buffer += decoder.decode(value, { stream: true });
    let nl = buffer.indexOf("\n");
    while (nl !== -1) {
      const line = buffer.slice(0, nl).trim();
      buffer = buffer.slice(nl + 1);
      if (line.startsWith("data:")) {
        const payload = line.slice(5).trim();
        if (payload === "[DONE]") {
          nl = -1;
          break;
        }
        try {
          const parsed = JSON.parse(payload) as {
            choices?: Array<{
              finish_reason?: string;
              delta?: { content?: string; reasoning_content?: string };
              message?: { content?: string; reasoning_content?: string };
            }>;
            usage?: ChatUsageDTO;
          };
          const choice = parsed.choices?.[0];
          const delta = choice?.delta ?? choice?.message ?? {};
          const piece = typeof delta.content === "string" ? delta.content : "";
          const think = typeof delta.reasoning_content === "string" ? delta.reasoning_content : "";
          if (piece) {
            if (ttftMs === null) ttftMs = Date.now() - started;
            text += piece;
            opts.onDelta?.(piece);
          }
          if (think) {
            if (ttftMs === null) ttftMs = Date.now() - started;
            thinking += think;
            if (opts.onThinking) opts.onThinking(think);
            else opts.onDelta?.(think);
          }
          if (choice?.finish_reason) {
            finishReason = choice.finish_reason;
          }
          usage = collectUsage(usage, parsed.usage);
        } catch {
          // Ignore keep-alive comments or partial SSE chunks
        }
      }
      nl = buffer.indexOf("\n");
    }
  }

  const kind = text.trim() ? "text" : thinking.trim() ? "thinking" : "empty";
  return {
    kind,
    text,
    thinking,
    finishReason,
    usage,
    ms: Date.now() - started,
    ttftMs,
  };
}
