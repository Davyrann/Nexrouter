<script setup lang="ts">
import { computed, onMounted, ref } from "vue";
import {
  ArrowRightLeft,
  Braces,
  Brain,
  Check,
  Copy,
  Eye,
  Filter,
  Minimize2,
  PlugZap,
  Plus,
  Terminal,
  Wrench,
  X,
  Zap,
} from "@lucide/vue";
import { apiFetch, type ApiKeyDTO, type CustomPluginsMapDTO } from "@/lib/api";
import AppSelect, { type SelectOption } from "@/components/AppSelect.vue";
import ProviderModelPickerModal from "@/components/ProviderModelPickerModal.vue";

type ToolTab = "plugins" | "cli" | "translator";

interface PluginCardDef {
  key: string;
  title: string;
  description: string;
  icon: unknown;
  accentClass: string;
  levelled?: boolean;
}

const PLUGIN_DEFS: PluginCardDef[] = [
  {
    key: "imageVision",
    title: "Image Vision",
    description:
      "Pertahankan blok gambar lintas translator untuk model yang belum ditandai vision agar agen CLI dan multimodal prompt tetap terbaca.",
    icon: Eye,
    accentClass: "text-[#38BDF8] border-[#38BDF8]/30 bg-[#38BDF8]/10",
  },
  {
    key: "thinkDeeper",
    title: "Think Deeper",
    description:
      "Aktifkan parameter reasoning tingkat tinggi (reasoning_effort: high) untuk analisis multi-langkah dan tugas arsitektur kompleks.",
    icon: Brain,
    accentClass: "text-[#A78BFA] border-[#A78BFA]/30 bg-[#A78BFA]/10",
  },
  {
    key: "speedMode",
    title: "Speed Mode",
    description:
      "Lewati reasoning panjang pada model terpilih agar merespons lebih cepat dengan latensi rendah untuk tugas ringan.",
    icon: Zap,
    accentClass: "text-[#FBBF24] border-[#FBBF24]/30 bg-[#FBBF24]/10",
  },
  {
    key: "jsonGuard",
    title: "JSON Guard",
    description:
      "Jaga output tetap parseable sebagai JSON murni tanpa prose pengantar atau trailing comma yang merusak tool parser.",
    icon: Braces,
    accentClass: "text-[#4ADE80] border-[#4ADE80]/30 bg-[#4ADE80]/10",
  },
  {
    key: "contextSqueezer",
    title: "Context Squeezer",
    description:
      "Ringkas otomatis riwayat percakapan panjang pada model terpilih agar turn terbaru tetap muat di dalam context window.",
    icon: Minimize2,
    accentClass: "text-[#FB923C] border-[#FB923C]/30 bg-[#FB923C]/10",
  },
  {
    key: "openaiToolBridge",
    title: "OpenAI Tool Bridge",
    description:
      "Standarkan tool calling OpenAI pada model yang membutuhkan adapter definisi schema tool secara konsisten.",
    icon: PlugZap,
    accentClass: "text-[#60A5FA] border-[#60A5FA]/30 bg-[#60A5FA]/10",
  },
  {
    key: "antiSlop",
    title: "Anti Slop",
    description:
      "Suntikkan aturan anti-slop ke system prompt model pilihan agar hasil UI, copywriting, dan kode bebas pola generik AI.",
    icon: Filter,
    accentClass: "text-[#F97316] border-[#F97316]/30 bg-[#F97316]/10",
    levelled: true,
  },
];

const ANTISLOP_LEVELS = [
  { id: "lite", label: "Lite", desc: "Menyaring pola generik dan filler yang paling jelas." },
  { id: "full", label: "Full", desc: "Menambahkan Hard Gate & standar kualitas UI/kode." },
  { id: "ultra", label: "Ultra", desc: "Validasi ketat terhadap seluruh kriteria craftsmanship." },
];

const FORMAT_OPTIONS: SelectOption<string>[] = [
  { value: "openai", label: "OpenAI Chat" },
  { value: "claude", label: "Claude Messages" },
  { value: "gemini", label: "Gemini GenerateContent" },
  { value: "openai-responses", label: "OpenAI Responses" },
  { value: "ollama", label: "Ollama Chat" },
];

const activeTab = ref<ToolTab>("plugins");
const customPlugins = ref<CustomPluginsMapDTO>({});
const loadingPlugins = ref(true);
const savingPlugins = ref(false);
const pluginError = ref<string | null>(null);
const pickerPluginKey = ref<string | null>(null);

// CLI Setup state
const apiKeys = ref<ApiKeyDTO[]>([]);
const selectedCliTool = ref<"claude" | "codex" | "opencode" | "gemini">("claude");
const copiedSnippet = ref(false);

// Wire Translator state
const sourceFormat = ref("openai");
const targetFormat = ref("claude");
const rawPayloadText = ref(
  JSON.stringify(
    {
      model: "claude-sonnet-4-6",
      messages: [
        { role: "system", content: "You are a concise assistant." },
        { role: "user", content: "Explain HTTP/2 multiplexing in 2 sentences." },
      ],
      max_tokens: 512,
    },
    null,
    2,
  ),
);
const translatedOutput = ref("");
const translatorNotes = ref<string[]>([]);
const translatorError = ref<string | null>(null);
const translating = ref(false);

const gatewayOrigin = computed(() =>
  typeof window !== "undefined" ? window.location.origin : "http://127.0.0.1:20128",
);

const firstActiveKeyHint = computed(() => {
  const k = apiKeys.value.find((item) => item.isActive);
  return k ? `${k.keyMasked || k.keyPrefix} (${k.name})` : "<YOUR_NEXROUTE_API_KEY>";
});

const cliSnippet = computed(() => {
  const origin = gatewayOrigin.value;
  switch (selectedCliTool.value) {
    case "claude":
      return [
        `# ~/.claude/settings.json atau environment shell`,
        `export ANTHROPIC_BASE_URL="${origin}"`,
        `export ANTHROPIC_AUTH_TOKEN="<YOUR_NEXROUTE_API_KEY>"`,
        `export ANTHROPIC_MODEL="cc/claude-sonnet-4-6"`,
      ].join("\n");
    case "codex":
      return [
        `# ~/.codex/config.toml`,
        `model_provider = "nexroute"`,
        `model = "cx/gpt-5.4"`,
        ``,
        `[model_providers.nexroute]`,
        `name = "Nexroute"`,
        `base_url = "${origin}/v1"`,
        `env_key = "NEXROUTE_API_KEY"`,
      ].join("\n");
    case "opencode":
      return [
        `// ~/.config/opencode/opencode.json`,
        `{`,
        `  "provider": {`,
        `    "nexroute": {`,
        `      "npm": "@ai-sdk/openai-compatible",`,
        `      "options": { "baseURL": "${origin}/v1", "apiKey": "{env:NEXROUTE_API_KEY}" }`,
        `    }`,
        `  }`,
        `}`,
      ].join("\n");
    case "gemini":
      return [
        `# Gemini CLI environment`,
        `export GOOGLE_GEMINI_BASE_URL="${origin}/v1beta"`,
        `export GEMINI_API_KEY="<YOUR_NEXROUTE_API_KEY>"`,
      ].join("\n");
  }
});

async function loadData() {
  loadingPlugins.value = true;
  pluginError.value = null;
  try {
    const [plugRes, keysRes] = await Promise.all([
      apiFetch<{ customPlugins?: CustomPluginsMapDTO }>("/api/plugins"),
      apiFetch<{ keys?: ApiKeyDTO[] }>("/api/keys").catch(() => ({ keys: [] })),
    ]);
    customPlugins.value = plugRes.customPlugins ?? {};
    apiKeys.value = keysRes.keys ?? [];
  } catch (err) {
    pluginError.value = err instanceof Error ? err.message : "Gagal memuat konfigurasi tools";
  } finally {
    loadingPlugins.value = false;
  }
}

async function persistPlugins(next: CustomPluginsMapDTO) {
  customPlugins.value = next;
  savingPlugins.value = true;
  pluginError.value = null;
  try {
    const res = await apiFetch<{ customPlugins?: CustomPluginsMapDTO }>("/api/plugins", {
      method: "PUT",
      body: JSON.stringify({ customPlugins: next }),
    });
    if (res.customPlugins) {
      customPlugins.value = res.customPlugins;
    }
  } catch (err) {
    pluginError.value = err instanceof Error ? err.message : "Gagal menyimpan plugin";
  } finally {
    savingPlugins.value = false;
  }
}

function togglePlugin(key: string) {
  const cur = customPlugins.value[key] ?? { enabled: false, models: [], level: key === "antiSlop" ? "full" : undefined };
  void persistPlugins({
    ...customPlugins.value,
    [key]: { ...cur, enabled: !cur.enabled },
  });
}

function setPluginLevel(key: string, level: string) {
  const cur = customPlugins.value[key] ?? { enabled: true, models: [] };
  void persistPlugins({
    ...customPlugins.value,
    [key]: { ...cur, level },
  });
}

function setPluginModels(key: string, models: string[]) {
  const cur = customPlugins.value[key] ?? { enabled: true, models: [] };
  void persistPlugins({
    ...customPlugins.value,
    [key]: { ...cur, enabled: cur.enabled || models.length > 0, models },
  });
}

function removePluginModel(key: string, model: string) {
  const cur = customPlugins.value[key] ?? { enabled: false, models: [] };
  void persistPlugins({
    ...customPlugins.value,
    [key]: { ...cur, models: (cur.models || []).filter((m) => m !== model) },
  });
}

async function copyCliSnippet() {
  try {
    await navigator.clipboard.writeText(cliSnippet.value);
    copiedSnippet.value = true;
    window.setTimeout(() => {
      copiedSnippet.value = false;
    }, 1800);
  } catch {
    // ignore
  }
}

async function runTranslate() {
  translatorError.value = null;
  translating.value = true;
  try {
    const payload = JSON.parse(rawPayloadText.value) as Record<string, unknown>;
    const res = await apiFetch<{ translated: unknown; notes?: string[] }>("/api/translator/translate", {
      method: "POST",
      body: JSON.stringify({
        sourceFormat: sourceFormat.value,
        targetFormat: targetFormat.value,
        payload,
      }),
    });
    translatedOutput.value = JSON.stringify(res.translated, null, 2);
    translatorNotes.value = res.notes ?? [];
  } catch (err) {
    translatorError.value = err instanceof Error ? err.message : "Gagal menerjemahkan payload";
  } finally {
    translating.value = false;
  }
}

const activePickerDef = computed(() =>
  PLUGIN_DEFS.find((d) => d.key === pickerPluginKey.value),
);

onMounted(() => {
  void loadData();
});
</script>

<template>
  <div class="space-y-4">
    <!-- Sub-App Header & Tool Switcher -->
    <div class="flex flex-col gap-3 rounded-[8px] border border-[#27272A] bg-[#111114] p-4 sm:flex-row sm:items-center sm:justify-between">
      <div>
        <h3 class="font-display text-[15px] font-semibold text-[#FAFAFA]">Tools & Extensions</h3>
        <p class="mt-0.5 text-[12px] text-[#71717A]">
          Custom model plugins, preset konfigurasi CLI tools, dan Wire Format Translator gateway.
        </p>
      </div>

      <div class="flex flex-wrap items-center gap-1 rounded-[7px] border border-[#27272A] bg-[#0B0B0E] p-1">
        <button
          type="button"
          :class="[
            'inline-flex h-7 items-center gap-1.5 rounded-[5px] px-2.5 font-mono text-[11px] cursor-pointer transition-colors',
            activeTab === 'plugins' ? 'bg-[#18181B] text-[#FAFAFA] font-medium' : 'text-[#71717A] hover:text-[#E4E4E7]',
          ]"
          @click="activeTab = 'plugins'"
        >
          <Wrench class="h-3.5 w-3.5 text-[#F97316]" />
          <span>Model Plugins</span>
        </button>
        <button
          type="button"
          :class="[
            'inline-flex h-7 items-center gap-1.5 rounded-[5px] px-2.5 font-mono text-[11px] cursor-pointer transition-colors',
            activeTab === 'cli' ? 'bg-[#18181B] text-[#FAFAFA] font-medium' : 'text-[#71717A] hover:text-[#E4E4E7]',
          ]"
          @click="activeTab = 'cli'"
        >
          <Terminal class="h-3.5 w-3.5 text-[#F97316]" />
          <span>CLI Setup</span>
        </button>
        <button
          type="button"
          :class="[
            'inline-flex h-7 items-center gap-1.5 rounded-[5px] px-2.5 font-mono text-[11px] cursor-pointer transition-colors',
            activeTab === 'translator' ? 'bg-[#18181B] text-[#FAFAFA] font-medium' : 'text-[#71717A] hover:text-[#E4E4E7]',
          ]"
          @click="activeTab = 'translator'"
        >
          <ArrowRightLeft class="h-3.5 w-3.5 text-[#F97316]" />
          <span>Wire Translator</span>
        </button>
      </div>
    </div>

    <div
      v-if="pluginError"
      class="rounded-[8px] border border-[#7F1D1D] bg-[#450A0A]/40 px-4 py-2.5 text-[12px] text-[#FCA5A5]"
    >
      {{ pluginError }}
    </div>

    <!-- TAB 1: Model Plugins (xrouter plugins) -->
    <template v-if="activeTab === 'plugins'">
      <div
        v-if="loadingPlugins"
        class="rounded-[8px] border border-[#27272A] bg-[#111114] p-6 font-mono text-[12px] text-[#71717A]"
      >
        Memuat status custom plugins...
      </div>

      <div v-else class="grid grid-cols-1 gap-4 md:grid-cols-2 xl:grid-cols-3">
        <article
          v-for="def in PLUGIN_DEFS"
          :key="def.key"
          class="flex flex-col rounded-[8px] border border-[#27272A] bg-[#111114] p-4"
        >
          <div class="flex items-start justify-between gap-3">
            <div class="flex items-center gap-3">
              <div :class="['flex h-9 w-9 shrink-0 items-center justify-center rounded-[7px] border', def.accentClass]">
                <component :is="def.icon" class="h-4 w-4" />
              </div>
              <h4 class="text-[14px] font-semibold text-[#FAFAFA]">{{ def.title }}</h4>
            </div>

            <button
              type="button"
              role="switch"
              :aria-checked="Boolean(customPlugins[def.key]?.enabled)"
              :disabled="savingPlugins"
              :class="[
                'relative inline-flex h-5 w-9 shrink-0 items-center rounded-full ring-1 ring-inset transition-colors duration-150 cursor-pointer',
                customPlugins[def.key]?.enabled ? 'ring-[#F97316] bg-[#F97316]' : 'ring-[#3F3F46] bg-[#18181B]',
              ]"
              @click="togglePlugin(def.key)"
            >
              <span
                :class="[
                  'inline-block h-3.5 w-3.5 rounded-full transition-transform duration-150',
                  customPlugins[def.key]?.enabled ? 'translate-x-[18px] bg-[#FAFAFA]' : 'translate-x-[3px] bg-[#71717A]',
                ]"
              />
            </button>
          </div>

          <p class="mt-3 text-[12.5px] leading-relaxed text-[#A1A1AA]">
            {{ def.description }}
          </p>

          <!-- Anti Slop Level Selector -->
          <div v-if="def.levelled && customPlugins[def.key]?.enabled" class="mt-3 space-y-1.5">
            <div class="flex flex-wrap items-center gap-1.5">
              <button
                v-for="lvl in ANTISLOP_LEVELS"
                :key="lvl.id"
                type="button"
                :class="[
                  'rounded-[5px] border px-2.5 py-1 font-mono text-[11px] cursor-pointer transition-colors',
                  (customPlugins[def.key]?.level || 'full') === lvl.id
                    ? 'border-[#F97316] bg-[#F97316]/15 text-[#FDBA74] font-semibold'
                    : 'border-[#27272A] bg-[#0B0B0E] text-[#71717A] hover:text-[#FAFAFA]',
                ]"
                @click="setPluginLevel(def.key, lvl.id)"
              >
                {{ lvl.label }}
              </button>
            </div>
            <p class="text-[11px] text-[#71717A]">
              {{ ANTISLOP_LEVELS.find((l) => l.id === (customPlugins[def.key]?.level || 'full'))?.desc }}
            </p>
          </div>

          <!-- Selected Models -->
          <div
            v-if="customPlugins[def.key]?.enabled"
            class="mt-auto pt-4"
          >
            <div class="border-t border-[#1E1E22] pt-3 space-y-2.5">
              <div class="flex items-center justify-between gap-2">
                <span class="font-mono text-[10.5px] uppercase tracking-wider text-[#71717A]">
                  Selected Models
                </span>
                <button
                  type="button"
                  class="cs-btn cs-btn-ghost h-7 px-2.5 text-[11px]"
                  @click="pickerPluginKey = def.key"
                >
                  <Plus class="h-3 w-3" />
                  <span>Add Models</span>
                </button>
              </div>

              <div
                v-if="!customPlugins[def.key]?.models?.length"
                class="rounded-[6px] border border-dashed border-[#27272A] bg-[#0B0B0E]/60 px-3 py-3 text-center font-mono text-[11px] text-[#71717A]"
              >
                Pilih model target agar plugin ini aktif saat routing.
              </div>

              <div v-else class="flex flex-wrap gap-1.5">
                <span
                  v-for="m in customPlugins[def.key]?.models || []"
                  :key="m"
                  class="inline-flex items-center gap-1 rounded-[4px] border border-[#27272A] bg-[#0B0B0E] px-2 py-0.5 font-mono text-[11px] text-[#E4E4E7]"
                >
                  <span class="max-w-[170px] truncate">{{ m }}</span>
                  <button
                    type="button"
                    class="text-[#71717A] hover:text-[#FCA5A5] cursor-pointer"
                    @click="removePluginModel(def.key, m)"
                  >
                    <X class="h-3 w-3" />
                  </button>
                </span>
              </div>
            </div>
          </div>
        </article>
      </div>

      <ProviderModelPickerModal
        :open="pickerPluginKey !== null"
        mode="multi"
        :selected="pickerPluginKey ? customPlugins[pickerPluginKey]?.models || [] : []"
        include-combos
        :title="`Pilih Model - ${activePickerDef?.title || 'Plugin'}`"
        @update:open="(v: boolean) => { if (!v) pickerPluginKey = null; }"
        @update:selected="(vals: string[]) => { if (pickerPluginKey) setPluginModels(pickerPluginKey, vals); }"
      />
    </template>

    <!-- TAB 2: CLI Setup Presets -->
    <template v-else-if="activeTab === 'cli'">
      <section class="rounded-[8px] border border-[#27272A] bg-[#111114] p-4 space-y-4">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <div class="flex flex-wrap gap-1.5">
            <button
              v-for="item in [
                { id: 'claude', label: 'Claude Code' },
                { id: 'codex', label: 'OpenAI Codex CLI' },
                { id: 'opencode', label: 'OpenCode' },
                { id: 'gemini', label: 'Gemini CLI' },
              ]"
              :key="item.id"
              type="button"
              :class="[
                'rounded-[6px] border px-3 py-1.5 font-mono text-[11.5px] cursor-pointer transition-colors',
                selectedCliTool === item.id
                  ? 'border-[#F97316] bg-[#F97316]/15 text-[#FDBA74] font-semibold'
                  : 'border-[#27272A] bg-[#0B0B0E] text-[#A1A1AA] hover:text-[#FAFAFA]',
              ]"
              @click="selectedCliTool = item.id as typeof selectedCliTool"
            >
              {{ item.label }}
            </button>
          </div>

          <button
            type="button"
            class="cs-btn cs-btn-ghost h-8 px-3 text-[11.5px]"
            @click="copyCliSnippet"
          >
            <Check v-if="copiedSnippet" class="h-3.5 w-3.5 text-[#4ADE80]" />
            <Copy v-else class="h-3.5 w-3.5" />
            <span>{{ copiedSnippet ? "Disalin" : "Salin Konfigurasi" }}</span>
          </button>
        </div>

        <pre class="overflow-x-auto rounded-[6px] border border-[#1E1E22] bg-[#09090B] p-4 font-mono text-[12px] leading-relaxed text-[#E4E4E7]">{{ cliSnippet }}</pre>

        <p class="font-mono text-[11px] text-[#71717A]">
          API Key aktif tersedia: <span class="text-[#A1A1AA]">{{ firstActiveKeyHint }}</span> (kelola di halaman Endpoint).
        </p>
      </section>
    </template>

    <!-- TAB 3: Wire Translator -->
    <template v-else>
      <section class="rounded-[8px] border border-[#27272A] bg-[#111114] p-4 space-y-4">
        <div class="flex flex-wrap items-center gap-3">
          <div class="flex items-center gap-2">
            <span class="font-mono text-[11px] text-[#71717A]">Source</span>
            <AppSelect v-model="sourceFormat" :options="FORMAT_OPTIONS" aria-label="Source format" />
          </div>
          <ArrowRightLeft class="h-4 w-4 text-[#71717A]" />
          <div class="flex items-center gap-2">
            <span class="font-mono text-[11px] text-[#71717A]">Target</span>
            <AppSelect v-model="targetFormat" :options="FORMAT_OPTIONS" aria-label="Target format" />
          </div>
          <button
            type="button"
            :disabled="translating"
            class="ml-auto inline-flex h-8 items-center gap-1.5 rounded-[6px] bg-[#F97316] px-4 text-[12px] font-semibold text-[#09090B] hover:bg-[#FB923C] disabled:opacity-50 cursor-pointer"
            @click="runTranslate"
          >
            <span>{{ translating ? "Menerjemahkan..." : "Translate Payload" }}</span>
          </button>
        </div>

        <div
          v-if="translatorError"
          class="rounded-[6px] border border-[#7F1D1D] bg-[#450A0A]/40 px-3 py-2 font-mono text-[12px] text-[#FCA5A5]"
        >
          {{ translatorError }}
        </div>

        <div class="grid grid-cols-1 gap-4 lg:grid-cols-2">
          <div class="space-y-1.5">
            <span class="font-mono text-[11px] text-[#71717A]">Input Request JSON</span>
            <textarea
              v-model="rawPayloadText"
              rows="12"
              class="w-full rounded-[6px] border border-[#27272A] bg-[#09090B] p-3 font-mono text-[12px] text-[#FAFAFA] focus:border-[#F97316] focus:outline-none"
            />
          </div>

          <div class="space-y-1.5">
            <span class="font-mono text-[11px] text-[#71717A]">Translated Output JSON</span>
            <pre class="h-[268px] overflow-auto rounded-[6px] border border-[#27272A] bg-[#09090B] p-3 font-mono text-[12px] text-[#A1A1AA]">{{ translatedOutput || "// Klik Translate Payload untuk melihat hasil konversi." }}</pre>
          </div>
        </div>

        <div v-if="translatorNotes.length > 0" class="rounded-[6px] border border-[#1E1E22] bg-[#0B0B0E] p-3">
          <div class="font-mono text-[11px] text-[#71717A] mb-1">Translation Notes:</div>
          <ul class="list-disc pl-5 font-mono text-[11px] text-[#A1A1AA]">
            <li v-for="(note, idx) in translatorNotes" :key="idx">{{ note }}</li>
          </ul>
        </div>
      </section>
    </template>
  </div>
</template>
