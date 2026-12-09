import {
  XROUTER_PROVIDERS,
  type ProviderCategory,
  type XrouterProviderMeta,
} from "@/data/xrouterProviders";

export type MediaEngineId =
  | "embedding"
  | "image"
  | "tts"
  | "stt"
  | "video"
  | "system-one"
  | "captcha"
  | "web";

export interface MediaModelSpec {
  id: string;
  tag?: string;
  note?: string;
  subKind?: "fetch" | "search";
}

export interface MediaProviderCatalogEntry {
  id: string;
  name: string;
  alias: string;
  category: ProviderCategory;
  authType: string;
  wireFormat: string;
  color: string;
  textIcon: string;
  noAuth: boolean;
  website?: string;
  apiKeyUrl?: string;
  baseUrl?: string;
  description?: string;
  inMainCatalog: boolean;
  subKinds?: ("fetch" | "search")[];
  models: MediaModelSpec[];
}

export interface MediaEngineDefinition {
  id: MediaEngineId;
  navId: string;
  label: string;
  path: string;
  description: string;
  endpoints: string[];
  serviceKinds: string[];
  sampleMethod: string;
  samplePath: string;
}

export const MEDIA_ENGINES: MediaEngineDefinition[] = [
  {
    id: "embedding",
    navId: "media-embedding",
    label: "Embedding",
    path: "/media/embedding",
    description:
      "Vector embeddings untuk RAG, semantic search, dan similarity clustering lintas provider.",
    endpoints: ["POST /v1/embeddings"],
    serviceKinds: ["embedding"],
    sampleMethod: "POST",
    samplePath: "/v1/embeddings",
  },
  {
    id: "image",
    navId: "media-image",
    label: "Text to Image",
    path: "/media/image",
    description:
      "Generasi dan editing gambar dari prompt teks lewat Flux, Imagen, GPT Image, SD 3.5, dan Recraft.",
    endpoints: ["POST /v1/images/generations", "POST /v1/images/edits"],
    serviceKinds: ["image"],
    sampleMethod: "POST",
    samplePath: "/v1/images/generations",
  },
  {
    id: "tts",
    navId: "media-tts",
    label: "Text To Speech",
    path: "/media/tts",
    description:
      "Sintesis suara natural dan low-latency streaming lewat ElevenLabs, Cartesia, OpenAI, Edge TTS, dan MiniMax.",
    endpoints: ["POST /v1/audio/speech"],
    serviceKinds: ["tts"],
    sampleMethod: "POST",
    samplePath: "/v1/audio/speech",
  },
  {
    id: "stt",
    navId: "media-stt",
    label: "Speech To Text",
    path: "/media/stt",
    description:
      "Transkripsi audio dan diarization akurasi tinggi lewat Whisper, Deepgram Nova, AssemblyAI, dan Groq.",
    endpoints: ["POST /v1/audio/transcriptions"],
    serviceKinds: ["stt"],
    sampleMethod: "POST",
    samplePath: "/v1/audio/transcriptions",
  },
  {
    id: "video",
    navId: "media-video",
    label: "Video",
    path: "/media/video",
    description:
      "Generasi video sinematik dari teks atau gambar menggunakan Veo 3, Runway Gen-4, Kling, dan Grok Imagine.",
    endpoints: ["POST /v1/video/generations"],
    serviceKinds: ["video"],
    sampleMethod: "POST",
    samplePath: "/v1/video/generations",
  },
  {
    id: "system-one",
    navId: "media-system-one",
    label: "System One",
    path: "/media/system-one",
    description:
      "Routing engine cepat dan decision model untuk orkestrasi respons instan berlatensi rendah.",
    endpoints: ["POST /v1/chat/completions"],
    serviceKinds: ["systemone"],
    sampleMethod: "POST",
    samplePath: "/v1/chat/completions",
  },
  {
    id: "captcha",
    navId: "media-captcha",
    label: "Captcha",
    path: "/media/captcha",
    description:
      "Provider solver otomatis untuk reCAPTCHA v2/v3, Cloudflare Turnstile, hCaptcha, dan image OCR.",
    endpoints: ["POST /v1/captcha/solve"],
    serviceKinds: ["captcha"],
    sampleMethod: "POST",
    samplePath: "/v1/captcha/solve",
  },
  {
    id: "web",
    navId: "media-web",
    label: "Web Fetch & Search",
    path: "/media/web",
    description:
      "Ekstraksi konten web, crawl markdown, dan live web search untuk agentic grounding.",
    endpoints: ["POST /v1/web/fetch", "POST /v1/web/search"],
    serviceKinds: ["webFetch", "webSearch"],
    sampleMethod: "POST",
    samplePath: "/v1/web/search",
  },
];

export const MEDIA_ENGINE_BY_ID: Record<MediaEngineId, MediaEngineDefinition> =
  MEDIA_ENGINES.reduce(
    (acc, item) => {
      acc[item.id] = item;
      return acc;
    },
    {} as Record<MediaEngineId, MediaEngineDefinition>,
  );

/**
 * Curated engine-specific models per provider so every Media Engine displays
 * the exact modality models (not mixed LLM chat defaults) for each provider.
 */
const ENGINE_PROVIDER_MODELS: Record<MediaEngineId, Record<string, MediaModelSpec[]>> = {
  embedding: {
    openai: [
      { id: "text-embedding-3-small", tag: "1536d", note: "Efisien & cepat" },
      { id: "text-embedding-3-large", tag: "3072d", note: "Akurasi tertinggi" },
      { id: "text-embedding-ada-002", tag: "1536d", note: "Legacy kompatibel" },
    ],
    gemini: [
      { id: "gemini-embedding-001", tag: "3072d", note: "Multilingual MTEB" },
      { id: "text-embedding-004", tag: "768d", note: "Cepat & ringan" },
    ],
    "voyage-ai": [
      { id: "voyage-3-large", tag: "1024d", note: "General & RAG" },
      { id: "voyage-3.5", tag: "1024d", note: "Seimbang biaya & kualitas" },
      { id: "voyage-3.5-lite", tag: "1024d", note: "Latensi rendah" },
      { id: "voyage-code-3", tag: "1024d", note: "Code retrieval" },
    ],
    "jina-ai": [
      { id: "jina-embeddings-v3", tag: "1024d", note: "Multilingual 8k ctx" },
      { id: "jina-clip-v2", tag: "1024d", note: "Multimodal text+image" },
      { id: "jina-embeddings-v2-base-code", tag: "768d", note: "Code search" },
    ],
    mistral: [
      { id: "mistral-embed", tag: "1024d", note: "Text retrieval" },
      { id: "codestral-embed", tag: "1536d", note: "Code embeddings" },
    ],
    fireworks: [
      { id: "nomic-ai/nomic-embed-text-v1.5", tag: "768d", note: "Open weights" },
      { id: "WhereIsAI/UAE-Large-V1", tag: "1024d", note: "High recall" },
      { id: "thenlper/gte-large", tag: "1024d", note: "Compact dense" },
    ],
    nebius: [
      { id: "Qwen/Qwen3-Embedding-8B", tag: "4096d", note: "Multilingual SOTA" },
      { id: "BAAI/bge-en-icl", tag: "4096d", note: "In-context retrieval" },
    ],
    nvidia: [
      { id: "nvidia/nv-embedqa-e5-v5", tag: "1024d", note: "QA retrieval" },
      { id: "nvidia/llama-3.2-nv-embedqa-1b-v2", tag: "2048d", note: "Multilingual" },
      { id: "baai/bge-m3", tag: "1024d", note: "Dense + sparse" },
    ],
    openrouter: [
      { id: "openai/text-embedding-3-large", tag: "3072d" },
      { id: "openai/text-embedding-3-small", tag: "1536d" },
      { id: "qwen/qwen3-embedding-8b", tag: "4096d" },
      { id: "perplexity/pplx-embed-v1-4b", tag: "2560d" },
      { id: "google/gemini-embedding-001", tag: "3072d" },
    ],
    together: [
      { id: "BAAI/bge-large-en-v1.5", tag: "1024d" },
      { id: "togethercomputer/m2-bert-80M-32k-retrieval", tag: "768d", note: "32k context" },
      { id: "intfloat/multilingual-e5-large-instruct", tag: "1024d" },
    ],
    github: [
      { id: "text-embedding-3-small", tag: "1536d", note: "Via Copilot OAuth" },
      { id: "text-embedding-3-large", tag: "3072d", note: "Via Copilot OAuth" },
    ],
    tokenrouter: [
      { id: "openai/text-embedding-3-small", tag: "1536d" },
      { id: "openai/text-embedding-3-large", tag: "3072d" },
    ],
    "vercel-ai-gateway": [
      { id: "openai/text-embedding-3-small", tag: "1536d" },
      { id: "openai/text-embedding-3-large", tag: "3072d" },
      { id: "google/text-embedding-004", tag: "768d" },
    ],
    "selfhosted-embedding": [
      { id: "embedding", tag: "Local", note: "Custom OpenAI-compatible server" },
      { id: "bge-m3", tag: "1024d", note: "Local Ollama / TEI" },
      { id: "nomic-embed-text", tag: "768d", note: "Local lightweight" },
    ],
  },

  image: {
    openai: [
      { id: "gpt-image-1", tag: "Native", note: "Editing & teks tajam" },
      { id: "dall-e-3", tag: "HD", note: "1024–1792px" },
      { id: "dall-e-2", tag: "Fast", note: "Variations & inpainting" },
    ],
    "black-forest-labs": [
      { id: "flux-pro-1.1-ultra", tag: "Ultra", note: "4MP fotorealistis" },
      { id: "flux-pro-1.1", tag: "Pro", note: "Cepat & tajam" },
      { id: "flux-kontext-max", tag: "Edit", note: "Image-to-image konsisten" },
      { id: "flux-kontext-pro", tag: "Edit" },
      { id: "flux-pro", tag: "Pro" },
      { id: "flux-dev", tag: "Dev" },
    ],
    gemini: [
      { id: "imagen-3.0-generate-002", tag: "Imagen 3", note: "Kualitas studio" },
      { id: "imagen-3.0-fast-generate-001", tag: "Fast" },
      { id: "gemini-2.5-flash-image-preview", tag: "Native", note: "Conversational edit" },
    ],
    antigravity: [
      { id: "imagen-3.0-generate-002", tag: "OAuth", note: "Via Antigravity" },
      { id: "gemini-2.5-flash-image-preview", tag: "Native" },
    ],
    codex: [{ id: "gpt-image-1", tag: "OAuth", note: "Via OpenAI Codex" }],
    "fal-ai": [
      { id: "fal-ai/flux/schnell", tag: "Fast", note: "4-step sub-second" },
      { id: "fal-ai/flux/dev", tag: "Dev" },
      { id: "fal-ai/flux-pro/v1.1", tag: "Pro" },
      { id: "fal-ai/flux-pro/v1.1-ultra", tag: "Ultra" },
      { id: "fal-ai/recraft-v3", tag: "Vector/Design" },
      { id: "fal-ai/ideogram/v2", tag: "Typography" },
    ],
    "stability-ai": [
      { id: "stable-image-ultra", tag: "Ultra" },
      { id: "stable-image-core", tag: "Core" },
      { id: "sd3.5-large", tag: "SD 3.5" },
      { id: "sd3.5-large-turbo", tag: "Turbo" },
      { id: "sd3.5-medium", tag: "Medium" },
    ],
    huggingface: [
      { id: "black-forest-labs/FLUX.1-schnell", tag: "Fast" },
      { id: "black-forest-labs/FLUX.1-dev", tag: "Dev" },
      { id: "black-forest-labs/FLUX.1-Kontext-dev", tag: "Edit" },
      { id: "black-forest-labs/FLUX.2-dev", tag: "FLUX.2" },
      { id: "stabilityai/stable-diffusion-3.5-large", tag: "SD 3.5" },
    ],
    "cloudflare-ai": [
      { id: "@cf/black-forest-labs/flux-1-schnell", tag: "Edge Fast" },
      { id: "@cf/stabilityai/stable-diffusion-xl-base-1.0", tag: "SDXL" },
      { id: "@cf/bytedance/stable-diffusion-xl-lightning", tag: "Lightning" },
    ],
    xai: [
      { id: "grok-2-image-1212", tag: "Grok" },
      { id: "grok-imagine-image", tag: "Imagine" },
    ],
    minimax: [
      { id: "minimax-image-01", tag: "Image-01" },
      { id: "image-01-live", tag: "Stylized" },
    ],
    recraft: [
      { id: "recraftv3", tag: "SVG + Raster", note: "Design & brand assets" },
      { id: "recraftv2", tag: "V2" },
    ],
    runwayml: [
      { id: "gen4_image", tag: "Gen-4", note: "Consistent characters" },
      { id: "gen4_image_turbo", tag: "Turbo" },
    ],
    nanobanana: [
      { id: "nanobanana-pro", tag: "Pro" },
      { id: "nanobanana-flash", tag: "Flash" },
    ],
    comfyui: [
      { id: "flux-dev", tag: "Local Workflow" },
      { id: "sdxl", tag: "Local Workflow" },
    ],
    sdwebui: [
      { id: "sdxl-base-1.0", tag: "Local A1111" },
      { id: "stable-diffusion-v1-5", tag: "Local A1111" },
    ],
    topaz: [
      { id: "topaz-upscale-standard-v2", tag: "Upscale" },
      { id: "topaz-sharpen-standard", tag: "Enhance" },
      { id: "topaz-denoise-raw", tag: "Denoise" },
    ],
    tokenrouter: [
      { id: "openai/gpt-image-1", tag: "Routed" },
      { id: "black-forest-labs/flux-pro-1.1", tag: "Routed" },
    ],
    "vercel-ai-gateway": [
      { id: "openai/gpt-image-1", tag: "Routed" },
      { id: "bfl/flux-pro-1.1", tag: "Routed" },
    ],
  },

  tts: {
    openai: [
      { id: "gpt-4o-mini-tts", tag: "Steerable", note: "Kontrol gaya & emosi" },
      { id: "tts-1-hd", tag: "HD", note: "Kualitas studio" },
      { id: "tts-1", tag: "Fast", note: "Low-latency" },
    ],
    elevenlabs: [
      { id: "eleven_v3", tag: "Expressive", note: "Generasi terbaru" },
      { id: "eleven_multilingual_v2", tag: "29 Bahasa", note: "Natural & stabil" },
      { id: "eleven_flash_v2_5", tag: "~75ms", note: "Ultra low-latency" },
      { id: "eleven_turbo_v2_5", tag: "Turbo", note: "Seimbang cepat & detail" },
    ],
    cartesia: [
      { id: "sonic-2", tag: "Realtime", note: "Voice cloning & streaming" },
      { id: "sonic-turbo", tag: "~40ms", note: "Voice agent" },
      { id: "sonic-multilingual", tag: "Multilingual" },
    ],
    "edge-tts": [
      { id: "id-ID-GadisNeural", tag: "Free · ID", note: "Bahasa Indonesia (wanita)" },
      { id: "id-ID-ArdiNeural", tag: "Free · ID", note: "Bahasa Indonesia (pria)" },
      { id: "en-US-AriaNeural", tag: "Free · EN" },
      { id: "en-US-GuyNeural", tag: "Free · EN" },
      { id: "ja-JP-NanamiNeural", tag: "Free · JP" },
    ],
    "google-tts": [
      { id: "google-tts-id", tag: "Free · ID" },
      { id: "google-tts-en", tag: "Free · EN" },
      { id: "google-tts-standard", tag: "Free · Auto" },
    ],
    gemini: [
      { id: "gemini-2.5-flash-preview-tts", tag: "Flash TTS", note: "Multi-speaker" },
      { id: "gemini-2.5-pro-preview-tts", tag: "Pro TTS", note: "Kontrol intonasi" },
    ],
    minimax: [
      { id: "speech-2.8-hd", tag: "HD", note: "Ekspresif" },
      { id: "speech-2.8-turbo", tag: "Turbo" },
      { id: "speech-02-hd", tag: "V2 HD" },
    ],
    "minimax-cn": [
      { id: "speech-2.8-hd", tag: "HD" },
      { id: "speech-2.8-turbo", tag: "Turbo" },
    ],
    "aws-polly": [
      { id: "generative", tag: "Generative" },
      { id: "neural", tag: "Neural" },
      { id: "long-form", tag: "Long-form" },
      { id: "standard", tag: "Standard" },
    ],
    "fish-audio": [
      { id: "speech-1.6", tag: "Latest", note: "Zero-shot voice clone" },
      { id: "speech-1.5", tag: "Stable" },
      { id: "agent-0.1", tag: "Streaming" },
    ],
    playht: [
      { id: "Play3.0-mini", tag: "Low-latency" },
      { id: "PlayDialog", tag: "Multi-turn" },
      { id: "PlayHT2.0-turbo", tag: "Turbo" },
    ],
    inworld: [
      { id: "inworld-tts-1", tag: "Free Tier", note: "40 menit/bulan" },
      { id: "inworld-tts-1-max", tag: "Max" },
    ],
    nvidia: [
      { id: "nvidia/magpie-tts-multilingual", tag: "NIM" },
      { id: "nvidia/fastpitch-hifigan-tts", tag: "NIM Fast" },
    ],
    openrouter: [
      { id: "openai/gpt-4o-audio-preview", tag: "Audio Out" },
      { id: "openai/gpt-4o-mini-audio-preview", tag: "Fast Audio" },
    ],
    "xiaomi-mimo": [{ id: "mimo-v2-omni", tag: "Omni Speech" }],
    "selfhosted-tts": [
      { id: "kokoro", tag: "Local 82M", note: "OpenAI-compatible TTS" },
      { id: "piper", tag: "Local Fast" },
    ],
    coqui: [
      { id: "tts_models/multilingual/multi-dataset/xtts_v2", tag: "Local XTTS v2" },
      { id: "tts_models/en/ljspeech/vits", tag: "Local VITS" },
    ],
    tortoise: [
      { id: "tortoise-ultra-fast", tag: "Local" },
      { id: "tortoise-fast", tag: "Local" },
      { id: "tortoise-standard", tag: "Local HQ" },
    ],
    "local-device": [{ id: "system-speech", tag: "OS Native", note: "Zero latency lokal" }],
  },

  stt: {
    openai: [
      { id: "gpt-4o-transcribe", tag: "Best", note: "Akurasi tinggi + konteks" },
      { id: "gpt-4o-mini-transcribe", tag: "Fast", note: "Hemat biaya" },
      { id: "whisper-1", tag: "Whisper", note: "Kompatibel luas" },
    ],
    groq: [
      { id: "whisper-large-v3-turbo", tag: "200x+ RT", note: "Super cepat" },
      { id: "whisper-large-v3", tag: "Multilingual", note: "Akurasi tinggi" },
    ],
    deepgram: [
      { id: "nova-3", tag: "Latest", note: "Streaming & diarization" },
      { id: "nova-2", tag: "Stable" },
      { id: "whisper-large", tag: "Whisper" },
      { id: "nova", tag: "Legacy" },
    ],
    assemblyai: [
      { id: "universal-3-pro", tag: "Pro", note: "Diarization & entity" },
      { id: "universal-2", tag: "General" },
      { id: "best", tag: "Auto Best" },
      { id: "nano", tag: "Fast/Cheap" },
    ],
    gemini: [
      { id: "gemini-2.5-flash", tag: "Audio In", note: "Hingga 9.5 jam audio" },
      { id: "gemini-2.5-pro", tag: "High Acc", note: "Timestamp & ringkasan" },
    ],
    huggingface: [
      { id: "openai/whisper-large-v3-turbo", tag: "Turbo" },
      { id: "openai/whisper-large-v3", tag: "Large v3" },
      { id: "distil-whisper/distil-large-v3", tag: "Distil" },
    ],
    "selfhosted-stt": [
      { id: "whisper-1", tag: "Local", note: "faster-whisper / whisper.cpp" },
      { id: "faster-whisper-large-v3-turbo", tag: "Local Turbo" },
    ],
  },

  video: {
    vertex: [
      { id: "veo-3.1-generate-preview", tag: "Veo 3.1", note: "Video + audio native" },
      { id: "veo-3.0-generate-001", tag: "Veo 3" },
      { id: "veo-2.0-generate-001", tag: "Veo 2" },
    ],
    runwayml: [
      { id: "gen4_turbo", tag: "Gen-4 Turbo", note: "Image-to-video cepat" },
      { id: "gen3a_turbo", tag: "Gen-3 Alpha" },
    ],
    xai: [{ id: "grok-imagine-video", tag: "Imagine", note: "Text/Image to video" }],
    openrouter: [
      { id: "google/veo-3", tag: "Routed" },
      { id: "kwaivgi/kling-v2", tag: "Kling v2" },
      { id: "runway/gen-4-turbo", tag: "Gen-4" },
    ],
  },

  "system-one": {
    v1m: [
      { id: "rev-latest", tag: "Decision", note: "Fast reflex model" },
      { id: "v1m-decision-engine", tag: "Router", note: "Intent classification" },
    ],
    opencode: [
      { id: "muse-spark-1.2-contributor-free", tag: "Free" },
      { id: "muse-spark-1.3-contributor-free", tag: "Free" },
      { id: "union-alpha", tag: "Free" },
      { id: "jev-1.13-free", tag: "Free" },
    ],
    "opencode-go": [
      { id: "gemini-4-argon-contributor", tag: "Fast" },
      { id: "deepseek-flash", tag: "Flash" },
      { id: "glm-5.3-flash", tag: "Flash" },
      { id: "glm-5.3", tag: "General" },
    ],
    "opencode-zen": [
      { id: "claude-fable-5", tag: "Zen" },
      { id: "claude-fable-5-1", tag: "Zen" },
      { id: "claude-opus-5", tag: "High" },
      { id: "claude-opus-4-8", tag: "High" },
    ],
    openrouter: [
      { id: "openrouter/auto", tag: "Auto Route", note: "Dynamic system routing" },
      { id: "google/gemini-2.5-flash-lite", tag: "Ultra Fast" },
      { id: "openai/gpt-4o-mini", tag: "Fast" },
    ],
  },

  captcha: {
    "2captcha": [
      { id: "recaptcha-v2", tag: "reCAPTCHA v2", note: "Checkbox & invisible" },
      { id: "recaptcha-v3", tag: "reCAPTCHA v3", note: "Score-based token" },
      { id: "turnstile", tag: "Cloudflare", note: "Managed & non-interactive" },
      { id: "hcaptcha", tag: "hCaptcha" },
      { id: "funcaptcha", tag: "Arkose" },
      { id: "image-to-text", tag: "OCR", note: "Normal text captcha" },
    ],
    capsolver: [
      { id: "ReCaptchaV2TaskProxyLess", tag: "reCAPTCHA v2", note: "AI solver cepat" },
      { id: "ReCaptchaV3TaskProxyLess", tag: "reCAPTCHA v3" },
      { id: "AntiTurnstileTaskProxyLess", tag: "Turnstile" },
      { id: "HCaptchaTaskProxyLess", tag: "hCaptcha" },
      { id: "AwsWafClassification", tag: "AWS WAF" },
    ],
    anticaptcha: [
      { id: "RecaptchaV2TaskProxyless", tag: "reCAPTCHA v2" },
      { id: "RecaptchaV3TaskProxyless", tag: "reCAPTCHA v3" },
      { id: "TurnstileTaskProxyless", tag: "Turnstile" },
      { id: "ImageToTextTask", tag: "OCR" },
    ],
    capmonster: [
      { id: "NoCaptchaTaskProxyless", tag: "reCAPTCHA v2" },
      { id: "RecaptchaV3TaskProxyless", tag: "reCAPTCHA v3" },
      { id: "TurnstileTaskProxyless", tag: "Turnstile" },
      { id: "ComplexImageTask", tag: "Image Grid" },
    ],
    nopecha: [
      { id: "recaptcha2", tag: "reCAPTCHA v2", note: "Token & recognition" },
      { id: "recaptcha3", tag: "reCAPTCHA v3" },
      { id: "turnstile", tag: "Turnstile" },
      { id: "hcaptcha", tag: "hCaptcha" },
      { id: "awscaptcha", tag: "AWS WAF" },
      { id: "textcaptcha", tag: "OCR" },
    ],
  },

  web: {
    firecrawl: [
      { id: "scrape", tag: "Fetch", note: "URL -> clean Markdown/JSON", subKind: "fetch" },
      { id: "crawl", tag: "Crawl", note: "Multi-page site crawler", subKind: "fetch" },
      { id: "map", tag: "Map", note: "Sitemap & URL discovery", subKind: "fetch" },
      { id: "search", tag: "Search", note: "Web search + scrape", subKind: "search" },
      { id: "extract", tag: "Extract", note: "Structured schema extraction", subKind: "fetch" },
    ],
    tinyfish: [
      { id: "web-agent", tag: "Agent", note: "Browser action & fetch", subKind: "fetch" },
      { id: "scrape", tag: "Fetch", note: "JS-rendered extraction", subKind: "fetch" },
      { id: "search", tag: "Search", note: "Live web search", subKind: "search" },
    ],
    exa: [
      { id: "search-auto", tag: "Neural+KW", note: "Hybrid semantic search", subKind: "search" },
      { id: "search-neural", tag: "Semantic", subKind: "search" },
      { id: "contents", tag: "Fetch", note: "Clean text & highlights", subKind: "fetch" },
      { id: "answer", tag: "RAG", note: "Cited direct answer", subKind: "search" },
    ],
    tavily: [
      { id: "search-basic", tag: "Fast", note: "Agent search", subKind: "search" },
      { id: "search-advanced", tag: "Deep", note: "Higher recall chunks", subKind: "search" },
      { id: "extract", tag: "Fetch", note: "Clean page markdown", subKind: "fetch" },
    ],
    "jina-reader": [
      { id: "r-reader", tag: "Fetch", note: "r.jina.ai URL -> Markdown", subKind: "fetch" },
      { id: "s-search", tag: "Search", note: "s.jina.ai web search", subKind: "search" },
    ],
    "brave-search": [
      { id: "web-search", tag: "Web", subKind: "search" },
      { id: "news-search", tag: "News", subKind: "search" },
      { id: "summarizer", tag: "AI Summary", subKind: "search" },
    ],
    perplexity: [
      { id: "sonar-pro", tag: "Grounded", note: "Multi-step citation search", subKind: "search" },
      { id: "sonar", tag: "Fast", subKind: "search" },
      { id: "sonar-deep-research", tag: "Deep", subKind: "search" },
    ],
    "perplexity-agent": [
      { id: "perplexity/sonar", tag: "Agent Search", subKind: "search" },
      { id: "perplexity/sonar-pro", tag: "Pro", subKind: "search" },
    ],
    serper: [
      { id: "google-search", tag: "SERP", subKind: "search" },
      { id: "google-news", tag: "News", subKind: "search" },
      { id: "google-scholar", tag: "Scholar", subKind: "search" },
    ],
    searxng: [
      { id: "general", tag: "Free · Self-host", subKind: "search" },
      { id: "news", tag: "Free", subKind: "search" },
      { id: "science", tag: "Free", subKind: "search" },
    ],
    "google-pse": [{ id: "web", tag: "Programmable", subKind: "search" }],
    linkup: [
      { id: "standard", tag: "Fast", subKind: "search" },
      { id: "deep", tag: "Deep Research", subKind: "search" },
    ],
    searchapi: [
      { id: "google", tag: "Google SERP", subKind: "search" },
      { id: "google-scholar", tag: "Scholar", subKind: "search" },
      { id: "bing", tag: "Bing", subKind: "search" },
    ],
    "ollama-search": [
      { id: "web-search", tag: "Search", subKind: "search" },
      { id: "web-fetch", tag: "Fetch", subKind: "fetch" },
    ],
    ollama: [
      { id: "web-fetch", tag: "Fetch", note: "Ollama Cloud fetch", subKind: "fetch" },
      { id: "web-search", tag: "Search", subKind: "search" },
    ],
    youcom: [
      { id: "search", tag: "Web", subKind: "search" },
      { id: "rag", tag: "Live RAG", subKind: "search" },
      { id: "news", tag: "News", subKind: "search" },
    ],
    xquik: [{ id: "search", tag: "X / Web", subKind: "search" }],
    gemini: [
      { id: "gemini-2.5-flash:grounding", tag: "Google Search", subKind: "search" },
      { id: "gemini-2.5-pro:grounding", tag: "Grounded Pro", subKind: "search" },
    ],
    openai: [
      { id: "gpt-4o-search-preview", tag: "Web Search", subKind: "search" },
      { id: "gpt-4o-mini-search-preview", tag: "Fast Search", subKind: "search" },
    ],
    xai: [{ id: "grok-4:live-search", tag: "Live X + Web", subKind: "search" }],
    glm: [{ id: "glm-5.3:web-search", tag: "Web Search", subKind: "search" }],
    kimi: [{ id: "kimi-k3:web-search", tag: "Web Search", subKind: "search" }],
    minimax: [{ id: "MiniMax-M3:web-search", tag: "Web Search", subKind: "search" }],
    antigravity: [{ id: "gemini-3.8-flash:grounding", tag: "OAuth Search", subKind: "search" }],
    "vercel-ai-gateway": [{ id: "perplexity/sonar", tag: "Routed Search", subKind: "search" }],
  },
};

/**
 * Extra standalone providers for Captcha Engine (not in LLM xrouterProviders.ts).
 */
const STANDALONE_CAPTCHA_PROVIDERS: MediaProviderCatalogEntry[] = [
  {
    id: "2captcha",
    name: "2Captcha",
    alias: "2captcha",
    category: "apikey",
    wireFormat: "captcha",
    color: "#16A34A",
    textIcon: "2C",
    authType: "apikey",
    noAuth: false,
    website: "https://2captcha.com",
    apiKeyUrl: "https://2captcha.com/enterpage",
    baseUrl: "https://api.2captcha.com",
    description: "Hybrid human + AI solver untuk reCAPTCHA, Turnstile, hCaptcha, dan OCR.",
    inMainCatalog: false,
    models: ENGINE_PROVIDER_MODELS.captcha["2captcha"],
  },
  {
    id: "capsolver",
    name: "CapSolver",
    alias: "capsolver",
    category: "apikey",
    wireFormat: "captcha",
    color: "#3B82F6",
    textIcon: "CS",
    authType: "apikey",
    noAuth: false,
    website: "https://www.capsolver.com",
    apiKeyUrl: "https://dashboard.capsolver.com",
    baseUrl: "https://api.capsolver.com",
    description: "AI captcha solver berkecepatan tinggi dengan dukungan proxyless task.",
    inMainCatalog: false,
    models: ENGINE_PROVIDER_MODELS.captcha.capsolver,
  },
  {
    id: "anticaptcha",
    name: "Anti-Captcha",
    alias: "anticaptcha",
    category: "apikey",
    wireFormat: "captcha",
    color: "#F59E0B",
    textIcon: "AC",
    authType: "apikey",
    noAuth: false,
    website: "https://anti-captcha.com",
    apiKeyUrl: "https://anti-captcha.com/clients/settings/apisetup",
    baseUrl: "https://api.anti-captcha.com",
    description: "Solver stabil untuk reCAPTCHA v2/v3, Cloudflare Turnstile, dan image text.",
    inMainCatalog: false,
    models: ENGINE_PROVIDER_MODELS.captcha.anticaptcha,
  },
  {
    id: "capmonster",
    name: "CapMonster Cloud",
    alias: "capmonster",
    category: "apikey",
    wireFormat: "captcha",
    color: "#8B5CF6",
    textIcon: "CM",
    authType: "apikey",
    noAuth: false,
    website: "https://capmonster.cloud",
    apiKeyUrl: "https://dash.capmonster.cloud",
    baseUrl: "https://api.capmonster.cloud",
    description: "Cloud solver otomatis dengan throughput paralel tinggi.",
    inMainCatalog: false,
    models: ENGINE_PROVIDER_MODELS.captcha.capmonster,
  },
  {
    id: "nopecha",
    name: "NopeCHA",
    alias: "nopecha",
    category: "apikey",
    wireFormat: "captcha",
    color: "#EC4899",
    textIcon: "NC",
    authType: "apikey",
    noAuth: false,
    website: "https://nopecha.com",
    apiKeyUrl: "https://nopecha.com/manage",
    baseUrl: "https://api.nopecha.com",
    description: "API recognition & token solver untuk Turnstile, hCaptcha, dan AWS WAF.",
    inMainCatalog: false,
    models: ENGINE_PROVIDER_MODELS.captcha.nopecha,
  },
];

function providerToMediaEntry(
  engineId: MediaEngineId,
  p: XrouterProviderMeta,
): MediaProviderCatalogEntry {
  const curated = ENGINE_PROVIDER_MODELS[engineId]?.[p.id];
  const fallbackModels: MediaModelSpec[] = (p.sampleModels ?? []).map((id) => ({ id }));
  const models = curated && curated.length > 0 ? curated : fallbackModels;

  const subKinds: ("fetch" | "search")[] = [];
  if (p.serviceKinds.includes("webFetch")) subKinds.push("fetch");
  if (p.serviceKinds.includes("webSearch")) subKinds.push("search");

  return {
    id: p.id,
    name: p.name,
    alias: p.alias || p.id,
    category: p.category,
    wireFormat: p.wireFormat || "openai",
    color: p.color || "#A1A1AA",
    textIcon: p.textIcon || p.name.slice(0, 2).toUpperCase(),
    authType: p.authType || "apikey",
    noAuth: Boolean(p.noAuth),
    website: p.website || undefined,
    apiKeyUrl: p.apiKeyUrl || p.notice?.apiKeyUrl || undefined,
    baseUrl: p.baseUrl || undefined,
    description: p.notice?.text || p.authHint || undefined,
    inMainCatalog: true,
    subKinds: subKinds.length > 0 ? subKinds : undefined,
    models,
  };
}

export function findMediaProviderMeta(providerId: string): MediaProviderCatalogEntry | null {
  const target = providerId.trim().toLowerCase();
  return STANDALONE_CAPTCHA_PROVIDERS.find((p) => p.id.toLowerCase() === target) ?? null;
}

export function getEngineProviderModels(engineId: MediaEngineId, providerId: string): MediaModelSpec[] {
  return ENGINE_PROVIDER_MODELS[engineId]?.[providerId] ?? [];
}

export function getMediaEngineProviders(engineId: MediaEngineId): MediaProviderCatalogEntry[] {
  if (engineId === "captcha") {
    return STANDALONE_CAPTCHA_PROVIDERS;
  }

  const def = MEDIA_ENGINE_BY_ID[engineId];
  const kinds = new Set(def.serviceKinds);
  const seen = new Set<string>();
  const out: MediaProviderCatalogEntry[] = [];

  for (const p of XROUTER_PROVIDERS) {
    if (p.hidden || p.deprecated) continue;
    const matchesKind = (p.serviceKinds ?? []).some((k) => kinds.has(k));
    const hasCuratedEntry = Boolean(ENGINE_PROVIDER_MODELS[engineId]?.[p.id]);
    if (!matchesKind && !hasCuratedEntry) continue;
    if (seen.has(p.id)) continue;
    seen.add(p.id);
    out.push(providerToMediaEntry(engineId, p));
  }

  return out;
}

export function buildMediaCurlSnippet(
  engineId: MediaEngineId,
  providerId: string,
  modelId: string,
): string {
  const fullModel = `${providerId}/${modelId}`;
  const origin = typeof window !== "undefined" ? window.location.origin : "http://127.0.0.1:20128";

  switch (engineId) {
    case "embedding":
      return `curl ${origin}/v1/embeddings \\
  -H "Content-Type: application/json" \\
  -H "Authorization: Bearer YOUR_API_KEY" \\
  -d '${JSON.stringify({ model: fullModel, input: "Nexroute unified AI gateway" })}'`;

    case "image":
      return `curl ${origin}/v1/images/generations \\
  -H "Content-Type: application/json" \\
  -H "Authorization: Bearer YOUR_API_KEY" \\
  -d '${JSON.stringify({ model: fullModel, prompt: "Minimalist obsidian server rack, studio lighting", size: "1024x1024" })}'`;

    case "tts":
      return `curl ${origin}/v1/audio/speech \\
  -H "Content-Type: application/json" \\
  -H "Authorization: Bearer YOUR_API_KEY" \\
  -d '${JSON.stringify({ model: fullModel, input: "Halo dari Nexroute gateway.", voice: "alloy" })}' \\
  --output speech.mp3`;

    case "stt":
      return `curl ${origin}/v1/audio/transcriptions \\
  -H "Authorization: Bearer YOUR_API_KEY" \\
  -F "model=${fullModel}" \\
  -F "file=@audio.mp3"`;

    case "video":
      return `curl ${origin}/v1/video/generations \\
  -H "Content-Type: application/json" \\
  -H "Authorization: Bearer YOUR_API_KEY" \\
  -d '${JSON.stringify({ model: fullModel, prompt: "Cinematic slow camera pan across a modern data center", duration: 5 })}'`;

    case "system-one":
      return `curl ${origin}/v1/chat/completions \\
  -H "Content-Type: application/json" \\
  -H "Authorization: Bearer YOUR_API_KEY" \\
  -d '${JSON.stringify({ model: fullModel, messages: [{ role: "user", content: "Classify intent: check server latency" }] })}'`;

    case "captcha":
      return `curl ${origin}/v1/captcha/solve \\
  -H "Content-Type: application/json" \\
  -H "Authorization: Bearer YOUR_API_KEY" \\
  -d '${JSON.stringify({ model: fullModel, siteKey: "SITE_KEY", pageUrl: "https://example.com" })}'`;

    case "web":
      if (modelId.includes("scrape") || modelId.includes("crawl") || modelId.includes("fetch") || modelId.includes("reader") || modelId.includes("contents") || modelId.includes("extract") || modelId.includes("map")) {
        return `curl ${origin}/v1/web/fetch \\
  -H "Content-Type: application/json" \\
  -H "Authorization: Bearer YOUR_API_KEY" \\
  -d '${JSON.stringify({ model: fullModel, url: "https://example.com", format: "markdown" })}'`;
      }
      return `curl ${origin}/v1/web/search \\
  -H "Content-Type: application/json" \\
  -H "Authorization: Bearer YOUR_API_KEY" \\
  -d '${JSON.stringify({ model: fullModel, query: "Nexroute AI gateway documentation", limit: 5 })}'`;
  }
}
