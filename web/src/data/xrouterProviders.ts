// Auto-extracted from https://github.com/johsua092-ui/xrouter/tree/main/open-sse/providers/registry
export type ProviderCategory = "oauth" | "free" | "freeTier" | "webCookie" | "apikey";

export interface ProviderRegionOption {
  id: string;
  name?: string;
  label?: string;
  baseUrl?: string;
}

export interface ProviderNoticeMeta {
  text?: string;
  apiKeyUrl?: string;
  signupUrl?: string;
}

export interface XrouterProviderMeta {
  id: string;
  name: string;
  alias: string;
  aliases?: string[];
  category: ProviderCategory;
  authType: string;
  authModes?: string[];
  color: string;
  textIcon: string;
  website: string;
  apiKeyUrl: string;
  baseUrl: string;
  wireFormat: string;
  priority: number;
  noAuth: boolean;
  hidden: boolean;
  deprecated: boolean;
  deprecationNotice?: string;
  notice?: ProviderNoticeMeta;
  serviceKinds: string[];
  authHint: string;
  hasProviderSpecificData?: boolean;
  regions?: ProviderRegionOption[];
  defaultRegion?: string;
  modelsCount: number;
  sampleModels: string[];
}

export const XROUTER_PROVIDERS: XrouterProviderMeta[] = [
  {
    "id": "adcode",
    "name": "ADCode",
    "alias": "adc",
    "aliases": [
      "adcode",
      "tagflow"
    ],
    "category": "oauth",
    "authType": "oauth",
    "authModes": [
      "oauth"
    ],
    "color": "#2563EB",
    "textIcon": "AD",
    "website": "https://adcode.bluethenics.com",
    "apiKeyUrl": "https://adcode.bluethenics.com",
    "baseUrl": "https://adcode.bluethenics.com/v1/ai/tagflow/chat/completions",
    "wireFormat": "openai",
    "priority": 35,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "text": "ADCode / Tagflow account (Firebase email/password login, registration, or refresh token).",
      "signupUrl": "https://adcode.bluethenics.com"
    },
    "serviceKinds": [
      "llm"
    ],
    "authHint": "Sign in with ADCode account or paste Firebase refresh token",
    "modelsCount": 3,
    "sampleModels": [
      "heabsy-3-5-sonnet",
      "heabsy-3-7-sonnet",
      "tagflow-code-27b"
    ]
  },
  {
    "id": "agnes",
    "name": "Agnes AI",
    "alias": "agnes",
    "aliases": [
      "agnes-ai"
    ],
    "category": "freeTier",
    "authType": "apikey",
    "color": "#7C3AED",
    "textIcon": "AG",
    "website": "https://agnes-ai.com",
    "apiKeyUrl": "https://platform.agnes-ai.com",
    "baseUrl": "https://apihub.agnes-ai.com/v1/chat/completions",
    "wireFormat": "openai",
    "priority": 120,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "text": "OpenAI-compatible gateway from Agnes AI, offering free API credits on sign-up. Accepts a bearer token or an x-api-key header.",
      "apiKeyUrl": "https://platform.agnes-ai.com"
    },
    "serviceKinds": [
      "llm"
    ],
    "authHint": "",
    "modelsCount": 4,
    "sampleModels": [
      "agnes-2.5-flash",
      "agnes-2.5-pro",
      "agnes-2.5-pro-beta",
      "agnes-3.0-flash"
    ]
  },
  {
    "id": "alicode",
    "name": "Alibaba",
    "alias": "alicode",
    "category": "apikey",
    "authType": "apikey",
    "color": "#FF6A00",
    "textIcon": "ALi",
    "website": "https://bailian.console.aliyun.com",
    "apiKeyUrl": "https://bailian.console.aliyun.com/?apiKey=1",
    "baseUrl": "https://coding.dashscope.aliyuncs.com/v1/chat/completions",
    "wireFormat": "openai",
    "priority": 20,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "apiKeyUrl": "https://bailian.console.aliyun.com/?apiKey=1"
    },
    "serviceKinds": [
      "llm"
    ],
    "authHint": "",
    "modelsCount": 8,
    "sampleModels": [
      "qwen3.5-plus",
      "kimi-k2.5",
      "glm-5",
      "MiniMax-M2.5",
      "qwen3-max-2026-01-23",
      "qwen3-coder-next"
    ]
  },
  {
    "id": "alicode-intl",
    "name": "Alibaba Coding",
    "alias": "alicode-intl",
    "category": "apikey",
    "authType": "apikey",
    "color": "#FF6A00",
    "textIcon": "ALi",
    "website": "https://www.alibabacloud.com/product/coding",
    "apiKeyUrl": "https://www.alibabacloud.com/product/coding",
    "baseUrl": "https://coding-intl.dashscope.aliyuncs.com/v1/chat/completions",
    "wireFormat": "openai",
    "priority": 10,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "apiKeyUrl": "https://www.alibabacloud.com/product/coding"
    },
    "serviceKinds": [
      "llm"
    ],
    "authHint": "",
    "modelsCount": 7,
    "sampleModels": [
      "qwen3.5-plus",
      "kimi-k2.5",
      "glm-5",
      "MiniMax-M2.5",
      "qwen3-coder-next",
      "qwen3-coder-plus"
    ]
  },
  {
    "id": "alims-intl",
    "name": "Alibaba Studio",
    "alias": "alims-intl",
    "category": "apikey",
    "authType": "apikey",
    "color": "#FF6A00",
    "textIcon": "ALi",
    "website": "https://modelstudio.console.alibabacloud.com",
    "apiKeyUrl": "https://modelstudio.console.alibabacloud.com/?apiKey=1",
    "baseUrl": "https://dashscope-intl.aliyuncs.com/compatible-mode/v1/chat/completions",
    "wireFormat": "openai",
    "priority": 11,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "apiKeyUrl": "https://modelstudio.console.alibabacloud.com/?apiKey=1"
    },
    "serviceKinds": [
      "llm"
    ],
    "authHint": "",
    "modelsCount": 7,
    "sampleModels": [
      "qwen3.5-plus",
      "kimi-k2.5",
      "glm-5",
      "MiniMax-M2.5",
      "qwen3-coder-next",
      "qwen3-coder-plus"
    ]
  },
  {
    "id": "alitp-intl",
    "name": "Alibaba Token Plan",
    "alias": "alitp-intl",
    "category": "apikey",
    "authType": "apikey",
    "color": "#FF6A00",
    "textIcon": "ATP",
    "website": "https://www.alibabacloud.com/campaign/ai-landing-page-token",
    "apiKeyUrl": "https://modelstudio.console.alibabacloud.com/?apiKey=1",
    "baseUrl": "https://token-plan.ap-southeast-1.maas.aliyuncs.com/compatible-mode/v1/chat/completions",
    "wireFormat": "openai",
    "priority": 11,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "apiKeyUrl": "https://modelstudio.console.alibabacloud.com/?apiKey=1"
    },
    "serviceKinds": [
      "llm"
    ],
    "authHint": "",
    "modelsCount": 6,
    "sampleModels": [
      "qwen3.8-max-preview",
      "qwen3.7-max",
      "qwen3.7-plus",
      "qwen3.6-flash",
      "glm-5.2",
      "deepseek-v4-pro"
    ]
  },
  {
    "id": "anthropic",
    "name": "Anthropic",
    "alias": "anthropic",
    "category": "apikey",
    "authType": "apikey",
    "color": "#D97757",
    "textIcon": "AN",
    "website": "https://console.anthropic.com",
    "apiKeyUrl": "https://console.anthropic.com/settings/keys",
    "baseUrl": "https://api.anthropic.com/v1/messages",
    "wireFormat": "claude",
    "priority": 30,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "apiKeyUrl": "https://console.anthropic.com/settings/keys"
    },
    "serviceKinds": [
      "llm",
      "imageToText"
    ],
    "authHint": "",
    "modelsCount": 3,
    "sampleModels": [
      "claude-sonnet-4-20250514",
      "claude-opus-4-20250514",
      "claude-3-5-sonnet-20241022"
    ]
  },
  {
    "id": "antigravity",
    "name": "Antigravity",
    "alias": "ag",
    "category": "oauth",
    "authType": "oauth",
    "color": "#F59E0B",
    "textIcon": "AN",
    "website": "https://antigravity.google",
    "apiKeyUrl": "https://antigravity.google",
    "baseUrl": "https://cloudcode-pa.googleapis.com",
    "wireFormat": "antigravity",
    "priority": 20,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "signupUrl": "https://antigravity.google"
    },
    "serviceKinds": [
      "llm",
      "image",
      "webSearch"
    ],
    "authHint": "",
    "modelsCount": 47,
    "sampleModels": [
      "gemini-4-carbon-high",
      "gemini-4-carbon-medium",
      "gemini-4-carbon-low",
      "gemini-4-carbon",
      "gemini-4-argon-high",
      "gemini-4-argon-medium"
    ]
  },
  {
    "id": "api-airforce",
    "name": "API.airforce",
    "alias": "af",
    "aliases": [
      "airforce"
    ],
    "category": "freeTier",
    "authType": "apikey",
    "authModes": [
      "apikey"
    ],
    "color": "#0EA5E9",
    "textIcon": "AF",
    "website": "https://api.airforce",
    "apiKeyUrl": "https://api.airforce",
    "baseUrl": "https://api.airforce/v1/chat/completions",
    "wireFormat": "openai",
    "priority": 999,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "apiKeyUrl": "https://api.airforce"
    },
    "serviceKinds": [
      "llm"
    ],
    "authHint": "",
    "modelsCount": 3,
    "sampleModels": [
      "gpt-oss-120b",
      "gpt-oss-20b",
      "kimi-k2.7-code"
    ]
  },
  {
    "id": "arena-ai",
    "name": "Arena AI",
    "alias": "arena-ai",
    "aliases": [
      "arena",
      "lmsys",
      "arena-web"
    ],
    "category": "webCookie",
    "authType": "cookie",
    "color": "#E56A4A",
    "textIcon": "ARN",
    "website": "https://arena.ai",
    "apiKeyUrl": "https://arena.ai",
    "baseUrl": "https://arena.ai/nextjs-api",
    "wireFormat": "arena-ai",
    "priority": 145,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "apiKeyUrl": "https://arena.ai"
    },
    "serviceKinds": [
      "llm"
    ],
    "authHint": "Paste your user token or session token (evaluation_session) from arena.ai",
    "modelsCount": 14,
    "sampleModels": [
      "gpt-5.5-instant",
      "gemini-3.1-pro-preview",
      "gemini-3.6-flash",
      "gemini-3-flash",
      "grok-4.20-beta-0309-reasoning",
      "glm-5"
    ]
  },
  {
    "id": "assemblyai",
    "name": "AssemblyAI",
    "alias": "assemblyai",
    "aliases": [
      "aai"
    ],
    "category": "apikey",
    "authType": "apikey",
    "color": "#0062FF",
    "textIcon": "AA",
    "website": "https://assemblyai.com",
    "apiKeyUrl": "https://www.assemblyai.com/app/api-keys",
    "baseUrl": "https://api.assemblyai.com/v1/audio/transcriptions",
    "wireFormat": "openai",
    "priority": 30,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "apiKeyUrl": "https://www.assemblyai.com/app/api-keys"
    },
    "serviceKinds": [
      "stt"
    ],
    "authHint": "",
    "modelsCount": 4,
    "sampleModels": [
      "universal-3-pro",
      "universal-2",
      "best",
      "nano"
    ]
  },
  {
    "id": "atria",
    "name": "Atria Dawn",
    "alias": "atria",
    "aliases": [
      "atria-asi"
    ],
    "category": "apikey",
    "authType": "apikey",
    "color": "#C2410C",
    "textIcon": "AD",
    "website": "https://atria-asi.ai",
    "apiKeyUrl": "https://api.atria-asi.ai/dashboard",
    "baseUrl": "https://api.atria-asi.ai/v1/chat/completions",
    "wireFormat": "openai",
    "priority": 120,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "text": "OpenAI-compatible endpoint from Atria Dawn (AtomInnoLab). Currently a research preview offering a single text model, Atria-Dawn-Preview.",
      "apiKeyUrl": "https://api.atria-asi.ai/dashboard"
    },
    "serviceKinds": [
      "llm"
    ],
    "authHint": "",
    "modelsCount": 1,
    "sampleModels": [
      "Atria-Dawn-Preview"
    ]
  },
  {
    "id": "aws-polly",
    "name": "AWS Polly",
    "alias": "polly",
    "category": "apikey",
    "authType": "apikey",
    "color": "#FF9900",
    "textIcon": "PL",
    "website": "https://aws.amazon.com/polly/",
    "apiKeyUrl": "https://console.aws.amazon.com/iam/home#/security_credentials",
    "baseUrl": "https://polly.{region}.amazonaws.com/v1/speech",
    "wireFormat": "openai",
    "priority": 999,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "text": "Use AWS Secret Access Key as API key; set providerSpecificData.accessKeyId and optional region.",
      "apiKeyUrl": "https://console.aws.amazon.com/iam/home#/security_credentials"
    },
    "serviceKinds": [
      "tts"
    ],
    "authHint": "",
    "hasProviderSpecificData": true,
    "modelsCount": 0,
    "sampleModels": []
  },
  {
    "id": "aws-quick",
    "name": "Amazon Quick",
    "alias": "aq",
    "category": "oauth",
    "authType": "oauth",
    "authModes": [
      "oauth"
    ],
    "color": "#FF9900",
    "textIcon": "AW",
    "website": "https://quick.aws.com",
    "apiKeyUrl": "https://quick.aws.com",
    "baseUrl": "",
    "wireFormat": "openai",
    "priority": 10,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "signupUrl": "https://quick.aws.com"
    },
    "serviceKinds": [
      "llm"
    ],
    "authHint": "",
    "modelsCount": 4,
    "sampleModels": [
      "fast",
      "balanced",
      "smart",
      "advanced"
    ]
  },
  {
    "id": "azure",
    "name": "Azure OpenAI",
    "alias": "azure",
    "category": "apikey",
    "authType": "apikey",
    "color": "#0078D4",
    "textIcon": "AZ",
    "website": "https://azure.microsoft.com/en-us/products/ai-services/openai-service",
    "apiKeyUrl": "https://portal.azure.com/#view/Microsoft_Azure_ProjectOxford/CognitiveServicesHub/~/OpenAI",
    "baseUrl": "",
    "wireFormat": "openai",
    "priority": 40,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "apiKeyUrl": "https://portal.azure.com/#view/Microsoft_Azure_ProjectOxford/CognitiveServicesHub/~/OpenAI"
    },
    "serviceKinds": [
      "llm"
    ],
    "authHint": "",
    "hasProviderSpecificData": true,
    "modelsCount": 0,
    "sampleModels": []
  },
  {
    "id": "bai",
    "name": "B.AI",
    "alias": "bai",
    "aliases": [
      "b-ai"
    ],
    "category": "apikey",
    "authType": "apikey",
    "color": "#0369A1",
    "textIcon": "BA",
    "website": "https://b.ai",
    "apiKeyUrl": "https://b.ai",
    "baseUrl": "https://api.b.ai/v1/chat/completions",
    "wireFormat": "openai",
    "priority": 120,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "text": "OpenAI-compatible gateway with one of the larger catalogues here. Accepts a bearer token or an x-api-key header. Model ids are fetched live from the provider.",
      "apiKeyUrl": "https://b.ai"
    },
    "serviceKinds": [
      "llm"
    ],
    "authHint": "",
    "modelsCount": 0,
    "sampleModels": []
  },
  {
    "id": "baidu",
    "name": "Baidu Qianfan",
    "alias": "qianfan",
    "aliases": [
      "qianfan",
      "ernie",
      "baidu-qianfan"
    ],
    "category": "apikey",
    "authType": "apikey",
    "authModes": [
      "apikey"
    ],
    "color": "#2932E1",
    "textIcon": "BD",
    "website": "https://cloud.baidu.com/product/qianfan.html",
    "apiKeyUrl": "https://console.bce.baidu.com/qianfan/ais/console/applicationConsole/application",
    "baseUrl": "https://qianfan.baidubce.com/v2/chat/completions",
    "wireFormat": "openai",
    "priority": 999,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "apiKeyUrl": "https://console.bce.baidu.com/qianfan/ais/console/applicationConsole/application"
    },
    "serviceKinds": [
      "llm"
    ],
    "authHint": "",
    "modelsCount": 7,
    "sampleModels": [
      "deepseek-v4-pro",
      "deepseek-v4-flash",
      "glm-5.2",
      "glm-5.1",
      "kimi-k2.6",
      "qwen3.5-397b-a17b"
    ]
  },
  {
    "id": "bazaarlink",
    "name": "Bazaarlink",
    "alias": "bzl",
    "aliases": [
      "bazaar-link"
    ],
    "category": "freeTier",
    "authType": "apikey",
    "authModes": [
      "apikey"
    ],
    "color": "#DC2626",
    "textIcon": "BZ",
    "website": "https://bazaarlink.ai",
    "apiKeyUrl": "https://bazaarlink.ai",
    "baseUrl": "https://bazaarlink.ai/api/v1/chat/completions",
    "wireFormat": "openai",
    "priority": 999,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "apiKeyUrl": "https://bazaarlink.ai"
    },
    "serviceKinds": [
      "llm"
    ],
    "authHint": "",
    "modelsCount": 24,
    "sampleModels": [
      "auto:free",
      "claude-opus-4.7",
      "claude-sonnet-4.6",
      "claude-haiku-4.5",
      "gpt-5.5",
      "gpt-5.4"
    ]
  },
  {
    "id": "black-forest-labs",
    "name": "Black Forest Labs",
    "alias": "black-forest-labs",
    "aliases": [
      "bfl"
    ],
    "category": "apikey",
    "authType": "apikey",
    "color": "#111827",
    "textIcon": "BF",
    "website": "https://blackforestlabs.ai",
    "apiKeyUrl": "https://api.bfl.ai",
    "baseUrl": "https://api.bfl.ai/v1",
    "wireFormat": "openai",
    "priority": 50,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "apiKeyUrl": "https://api.bfl.ai"
    },
    "serviceKinds": [
      "image"
    ],
    "authHint": "",
    "modelsCount": 6,
    "sampleModels": [
      "flux-pro-1.1",
      "flux-pro-1.1-ultra",
      "flux-pro",
      "flux-dev",
      "flux-kontext-pro",
      "flux-kontext-max"
    ]
  },
  {
    "id": "blackbox",
    "name": "Blackbox AI",
    "alias": "blackbox",
    "aliases": [
      "bb"
    ],
    "category": "apikey",
    "authType": "apikey",
    "color": "#5B5FEF",
    "textIcon": "BB",
    "website": "https://blackbox.ai",
    "apiKeyUrl": "https://www.blackbox.ai/api-management",
    "baseUrl": "https://api.blackbox.ai/v1/chat/completions",
    "wireFormat": "openai",
    "priority": 50,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "apiKeyUrl": "https://www.blackbox.ai/api-management"
    },
    "serviceKinds": [
      "llm"
    ],
    "authHint": "",
    "modelsCount": 10,
    "sampleModels": [
      "claude-fable-5",
      "claude-opus-4.8",
      "claude-sonnet-4.6",
      "gpt-5.5",
      "gpt-5.4-pro",
      "gpt-5.4"
    ]
  },
  {
    "id": "bluesminds",
    "name": "BluesMinds",
    "alias": "bm",
    "aliases": [
      "blue-sminds"
    ],
    "category": "apikey",
    "authType": "apikey",
    "authModes": [
      "apikey"
    ],
    "color": "#2563EB",
    "textIcon": "BM",
    "website": "https://bluesminds.com",
    "apiKeyUrl": "https://bluesminds.com",
    "baseUrl": "https://api.bluesminds.com/v1/chat/completions",
    "wireFormat": "openai",
    "priority": 999,
    "noAuth": false,
    "hidden": true,
    "deprecated": false,
    "notice": {
      "apiKeyUrl": "https://bluesminds.com"
    },
    "serviceKinds": [
      "llm"
    ],
    "authHint": "",
    "modelsCount": 14,
    "sampleModels": [
      "gpt-4.1",
      "gpt-4.1-mini",
      "gpt-4.1-nano",
      "claude-sonnet-4-5",
      "claude-haiku-4-5",
      "gemini-2.0-flash"
    ]
  },
  {
    "id": "brave-search",
    "name": "Brave Search",
    "alias": "brave",
    "category": "apikey",
    "authType": "apikey",
    "color": "#FB542B",
    "textIcon": "BR",
    "website": "https://brave.com/search/api",
    "apiKeyUrl": "https://api-dashboard.search.brave.com/app/keys",
    "baseUrl": "https://api.search.brave.com/res/v1",
    "wireFormat": "openai",
    "priority": 999,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "apiKeyUrl": "https://api-dashboard.search.brave.com/app/keys"
    },
    "serviceKinds": [
      "webSearch"
    ],
    "authHint": "",
    "modelsCount": 0,
    "sampleModels": []
  },
  {
    "id": "byteplus",
    "name": "BytePlus ModelArk",
    "alias": "byteplus",
    "aliases": [
      "bpm"
    ],
    "category": "freeTier",
    "authType": "apikey",
    "color": "#2563EB",
    "textIcon": "BP",
    "website": "https://console.byteplus.com/ark",
    "apiKeyUrl": "https://console.byteplus.com/ark/region:ark+ap-southeast-1/apiKey",
    "baseUrl": "https://ark.ap-southeast.bytepluses.com/api/coding/v3/chat/completions",
    "wireFormat": "openai",
    "priority": 70,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "text": "Free credits for new accounts. Access to Seed 2.0, Kimi K2 Thinking, GLM 4.7, GPT-OSS-120B models.",
      "apiKeyUrl": "https://console.byteplus.com/ark/region:ark+ap-southeast-1/apiKey"
    },
    "serviceKinds": [
      "llm"
    ],
    "authHint": "",
    "modelsCount": 7,
    "sampleModels": [
      "seed-2-0-pro-260328",
      "seed-2-0-code-preview-260328",
      "seed-2-0-mini-260215",
      "seed-2-0-lite-260228",
      "kimi-k2-thinking-251104",
      "glm-4-7-251222"
    ]
  },
  {
    "id": "cartesia",
    "name": "Cartesia",
    "alias": "cartesia",
    "category": "apikey",
    "authType": "apikey",
    "color": "#FF4F8B",
    "textIcon": "CA",
    "website": "https://cartesia.ai",
    "apiKeyUrl": "https://play.cartesia.ai/keys",
    "baseUrl": "https://api.cartesia.ai/tts/bytes",
    "wireFormat": "openai",
    "priority": 999,
    "noAuth": false,
    "hidden": true,
    "deprecated": false,
    "notice": {
      "apiKeyUrl": "https://play.cartesia.ai/keys"
    },
    "serviceKinds": [
      "tts"
    ],
    "authHint": "",
    "modelsCount": 0,
    "sampleModels": []
  },
  {
    "id": "cerebras",
    "name": "Cerebras",
    "alias": "cerebras",
    "category": "apikey",
    "authType": "apikey",
    "color": "#FF4F00",
    "textIcon": "CB",
    "website": "https://www.cerebras.ai",
    "apiKeyUrl": "https://cloud.cerebras.ai/platform",
    "baseUrl": "https://api.cerebras.ai/v1/chat/completions",
    "wireFormat": "openai",
    "priority": 60,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "apiKeyUrl": "https://cloud.cerebras.ai/platform"
    },
    "serviceKinds": [
      "llm"
    ],
    "authHint": "",
    "modelsCount": 6,
    "sampleModels": [
      "gpt-oss-120b",
      "zai-glm-4.7",
      "llama-3.3-70b",
      "llama-4-scout-17b-16e-instruct",
      "qwen-3-235b-a22b-instruct-2507",
      "qwen-3-32b"
    ]
  },
  {
    "id": "chatgpt-web",
    "name": "ChatGPT Web",
    "alias": "chatgpt-web",
    "aliases": [
      "cgw",
      "chatgpt-cookie"
    ],
    "category": "webCookie",
    "authType": "cookie",
    "color": "#10A37F",
    "textIcon": "CGW",
    "website": "https://chatgpt.com",
    "apiKeyUrl": "https://chatgpt.com",
    "baseUrl": "https://chatgpt.com/backend-api",
    "wireFormat": "openai",
    "priority": 143,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "apiKeyUrl": "https://chatgpt.com"
    },
    "serviceKinds": [
      "llm"
    ],
    "authHint": "Paste __Secure-next-auth.session-token dari chatgpt.com (Buka chatgpt.com -> F12 -> Application -> Storage -> Cookies -> chatgpt.com -> cari __Secure-next-auth.session-token, atau jalankan di Console: document.cookie.split('; ').find(r => r.startsWith('__Secure-next-auth.session-token=')))",
    "modelsCount": 9,
    "sampleModels": [
      "gpt-6",
      "gpt-6-thinking",
      "gpt-6-pro",
      "gpt-5-6",
      "gpt-5-6-thinking",
      "gpt-5-5-instant"
    ]
  },
  {
    "id": "chutes",
    "name": "Chutes AI",
    "alias": "chutes",
    "aliases": [
      "ch"
    ],
    "category": "apikey",
    "authType": "apikey",
    "color": "#ffffffff",
    "textIcon": "CH",
    "website": "https://chutes.ai",
    "apiKeyUrl": "https://chutes.ai/app/api",
    "baseUrl": "https://llm.chutes.ai/v1/chat/completions",
    "wireFormat": "openai",
    "priority": 70,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "apiKeyUrl": "https://chutes.ai/app/api"
    },
    "serviceKinds": [
      "llm"
    ],
    "authHint": "",
    "modelsCount": 0,
    "sampleModels": []
  },
  {
    "id": "claude",
    "name": "Claude Code",
    "alias": "cc",
    "category": "oauth",
    "authType": "oauth",
    "color": "#D97757",
    "textIcon": "CL",
    "website": "https://claude.ai",
    "apiKeyUrl": "https://claude.ai",
    "baseUrl": "https://api.anthropic.com/v1/messages",
    "wireFormat": "claude",
    "priority": 10,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "signupUrl": "https://claude.ai"
    },
    "serviceKinds": [
      "llm"
    ],
    "authHint": "",
    "modelsCount": 9,
    "sampleModels": [
      "claude-opus-5-5",
      "claude-opus-5",
      "claude-fable-5-2",
      "claude-fable-5-1",
      "claude-fable-5",
      "claude-sonnet-5-5"
    ]
  },
  {
    "id": "claude-web",
    "name": "Claude Web",
    "alias": "claude-web",
    "aliases": [
      "cw",
      "claude-cookie"
    ],
    "category": "webCookie",
    "authType": "cookie",
    "color": "#D97706",
    "textIcon": "CW",
    "website": "https://claude.ai",
    "apiKeyUrl": "https://claude.ai",
    "baseUrl": "https://claude.ai/api",
    "wireFormat": "openai",
    "priority": 144,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "apiKeyUrl": "https://claude.ai"
    },
    "serviceKinds": [
      "llm"
    ],
    "authHint": "Paste sessionKey dari claude.ai (Buka claude.ai -> F12 -> Application -> Storage -> Cookies -> claude.ai -> cari sessionKey, format: sessionKey=«redacted:sk-…»)",
    "modelsCount": 6,
    "sampleModels": [
      "claude-sonnet-4-6",
      "claude-sonnet-5",
      "claude-opus-5",
      "claude-fable-5-1",
      "claude-3-5-sonnet",
      "claude-3-5-haiku"
    ]
  },
  {
    "id": "cline",
    "name": "Cline",
    "alias": "cl",
    "category": "oauth",
    "authType": "oauth",
    "authModes": [
      "oauth"
    ],
    "color": "#5B9BD5",
    "textIcon": "CL",
    "website": "https://cline.bot",
    "apiKeyUrl": "https://cline.bot",
    "baseUrl": "https://api.cline.bot/api/v1/chat/completions",
    "wireFormat": "openai",
    "priority": 80,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "signupUrl": "https://cline.bot"
    },
    "serviceKinds": [
      "llm"
    ],
    "authHint": "",
    "modelsCount": 8,
    "sampleModels": [
      "anthropic/claude-opus-4.7",
      "anthropic/claude-sonnet-4.6",
      "anthropic/claude-opus-4.6",
      "openai/gpt-5.3-codex",
      "openai/gpt-5.4",
      "google/gemini-3.1-pro-preview"
    ]
  },
  {
    "id": "clinepass",
    "name": "ClinePass",
    "alias": "clinepass",
    "category": "oauth",
    "authType": "oauth",
    "authModes": [
      "apikey",
      "oauth"
    ],
    "color": "#5B9BD5",
    "textIcon": "CP",
    "website": "https://cline.bot",
    "apiKeyUrl": "https://cline.bot",
    "baseUrl": "https://api.cline.bot/api/v1/chat/completions",
    "wireFormat": "openai",
    "priority": 85,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "signupUrl": "https://app.cline.bot"
    },
    "serviceKinds": [
      "llm"
    ],
    "authHint": "",
    "modelsCount": 10,
    "sampleModels": [
      "cline-pass/glm-5.2",
      "cline-pass/kimi-k2.7-code",
      "cline-pass/kimi-k2.6",
      "cline-pass/deepseek-v4-pro",
      "cline-pass/deepseek-v4-flash",
      "cline-pass/mimo-v2.5"
    ]
  },
  {
    "id": "cloudflare-ai",
    "name": "Cloudflare",
    "alias": "cloudflare-ai",
    "aliases": [
      "cf"
    ],
    "category": "freeTier",
    "authType": "apikey",
    "authModes": [
      "apikey"
    ],
    "color": "#F38020",
    "textIcon": "CF",
    "website": "https://developers.cloudflare.com/workers-ai/",
    "apiKeyUrl": "https://dash.cloudflare.com/profile/api-tokens",
    "baseUrl": "https://api.cloudflare.com/client/v4/accounts/{accountId}/ai/v1/chat/completions",
    "wireFormat": "openai",
    "priority": 60,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "text": "Workers AI free tier. Requires a Cloudflare API token and Account ID.",
      "apiKeyUrl": "https://dash.cloudflare.com/profile/api-tokens"
    },
    "serviceKinds": [
      "llm",
      "image"
    ],
    "authHint": "",
    "hasProviderSpecificData": true,
    "modelsCount": 24,
    "sampleModels": [
      "@cf/meta/llama-3.2-1b-instruct",
      "@cf/meta/llama-3.2-3b-instruct",
      "@cf/meta/llama-3.1-8b-instruct-fp8-fast",
      "@cf/meta/llama-3.1-8b-instruct-awq",
      "@cf/mistralai/mistral-small-3.1-24b-instruct",
      "@cf/meta/llama-3.1-70b-instruct-fp8-fast"
    ]
  },
  {
    "id": "codebuddy-cn",
    "name": "CodeBuddy CN / WorkBuddy",
    "alias": "cbcn",
    "aliases": [
      "workbuddy",
      "workbuddy-cn"
    ],
    "category": "oauth",
    "authType": "oauth",
    "authModes": [
      "oauth",
      "apikey"
    ],
    "color": "#006EFF",
    "textIcon": "CO",
    "website": "https://copilot.tencent.com",
    "apiKeyUrl": "https://copilot.tencent.com",
    "baseUrl": "https://copilot.tencent.com/v2/chat/completions",
    "wireFormat": "openai",
    "priority": 90,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "signupUrl": "https://copilot.tencent.com"
    },
    "serviceKinds": [
      "llm"
    ],
    "authHint": "",
    "modelsCount": 14,
    "sampleModels": [
      "glm-5.2",
      "glm-5.1",
      "glm-5v-turbo",
      "minimax-m3",
      "kimi-k2.7",
      "kimi-k2.6"
    ]
  },
  {
    "id": "codebuddy-intl",
    "name": "CodeBuddy / WorkBuddy AI",
    "alias": "cbai",
    "aliases": [
      "workbuddy-ai",
      "workbuddy-intl"
    ],
    "category": "oauth",
    "authType": "oauth",
    "authModes": [
      "oauth",
      "apikey"
    ],
    "color": "#006EFF",
    "textIcon": "CO",
    "website": "https://www.codebuddy.ai",
    "apiKeyUrl": "https://www.codebuddy.ai",
    "baseUrl": "https://www.codebuddy.ai/v2/chat/completions",
    "wireFormat": "openai",
    "priority": 89,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "signupUrl": "https://www.codebuddy.ai"
    },
    "serviceKinds": [
      "llm"
    ],
    "authHint": "",
    "modelsCount": 18,
    "sampleModels": [
      "glm-5.2",
      "glm-5.1",
      "glm-5.0",
      "glm-5.0-turbo",
      "glm-5v-turbo",
      "glm-4.7"
    ]
  },
  {
    "id": "codex",
    "name": "OpenAI Codex",
    "alias": "cx",
    "category": "oauth",
    "authType": "oauth",
    "color": "#3B82F6",
    "textIcon": "CO",
    "website": "https://chatgpt.com/codex",
    "apiKeyUrl": "https://chatgpt.com/codex",
    "baseUrl": "https://chatgpt.com/backend-api/codex/responses",
    "wireFormat": "openai-responses",
    "priority": 30,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "signupUrl": "https://chatgpt.com/codex"
    },
    "serviceKinds": [
      "llm",
      "image"
    ],
    "authHint": "",
    "modelsCount": 34,
    "sampleModels": [
      "gpt-6.2-sol",
      "gpt-6.2-sol[1m]",
      "gpt-6.2-astra",
      "gpt-6.2-astra[1m]",
      "gpt-6.1-sol",
      "gpt-6.1-sol[1m]"
    ]
  },
  {
    "id": "cohere",
    "name": "Cohere",
    "alias": "cohere",
    "category": "apikey",
    "authType": "apikey",
    "color": "#39594D",
    "textIcon": "CO",
    "website": "https://cohere.com",
    "apiKeyUrl": "https://dashboard.cohere.com/api-keys",
    "baseUrl": "https://api.cohere.ai/v1/chat/completions",
    "wireFormat": "openai",
    "priority": 90,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "apiKeyUrl": "https://dashboard.cohere.com/api-keys"
    },
    "serviceKinds": [
      "llm"
    ],
    "authHint": "",
    "modelsCount": 3,
    "sampleModels": [
      "command-r-plus-08-2024",
      "command-r-08-2024",
      "command-a-03-2025"
    ]
  },
  {
    "id": "comfyui",
    "name": "ComfyUI",
    "alias": "comfyui",
    "category": "apikey",
    "authType": "apikey",
    "color": "#4CAF50",
    "textIcon": "CF",
    "website": "https://github.com/comfyanonymous/ComfyUI",
    "apiKeyUrl": "https://github.com/comfyanonymous/ComfyUI",
    "baseUrl": "http://localhost:8188",
    "wireFormat": "openai",
    "priority": 120,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "serviceKinds": [
      "image"
    ],
    "authHint": "",
    "modelsCount": 2,
    "sampleModels": [
      "flux-dev",
      "sdxl"
    ]
  },
  {
    "id": "commandcode",
    "name": "Command Code",
    "alias": "commandcode",
    "aliases": [
      "cmc"
    ],
    "category": "apikey",
    "authType": "apikey",
    "color": "#000000",
    "textIcon": "CC",
    "website": "https://commandcode.ai",
    "apiKeyUrl": "https://commandcode.ai/studio",
    "baseUrl": "https://api.commandcode.ai/alpha/generate",
    "wireFormat": "commandcode",
    "priority": 100,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "text": "Use your CommandCode CLI API key (starts with user_...) from ~/.commandcode/auth.json or commandcode.ai/studio.",
      "apiKeyUrl": "https://commandcode.ai/studio"
    },
    "serviceKinds": [
      "llm"
    ],
    "authHint": "",
    "modelsCount": 24,
    "sampleModels": [
      "deepseek/deepseek-v4-pro",
      "deepseek/deepseek-v4-flash",
      "moonshotai/Kimi-K3.1-Pro",
      "moonshotai/Kimi-K2.7-Code",
      "moonshotai/Kimi-K2.7-Code-Highspeed",
      "moonshotai/Kimi-K2.6"
    ]
  },
  {
    "id": "copilot-web",
    "name": "Copilot Web",
    "alias": "copilot-web",
    "aliases": [
      "cpw",
      "copilot-cookie"
    ],
    "category": "webCookie",
    "authType": "cookie",
    "color": "#0078D4",
    "textIcon": "CPW",
    "website": "https://copilot.microsoft.com",
    "apiKeyUrl": "https://copilot.microsoft.com",
    "baseUrl": "https://copilot.microsoft.com/c/api",
    "wireFormat": "openai",
    "priority": 146,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "apiKeyUrl": "https://copilot.microsoft.com"
    },
    "serviceKinds": [
      "llm"
    ],
    "authHint": "Paste cookie _U dari copilot.microsoft.com (Buka copilot.microsoft.com -> F12 -> Application -> Storage -> Cookies -> cari '_U' -> copy nilainya)",
    "modelsCount": 3,
    "sampleModels": [
      "copilot-pro",
      "gpt-4o",
      "gpt-4-turbo"
    ]
  },
  {
    "id": "coqui",
    "name": "Coqui TTS",
    "alias": "coqui",
    "category": "freeTier",
    "authType": "none",
    "color": "#10B981",
    "textIcon": "CQ",
    "website": "https://github.com/coqui-ai/TTS",
    "apiKeyUrl": "https://github.com/coqui-ai/TTS",
    "baseUrl": "http://localhost:5002/api/tts",
    "wireFormat": "openai",
    "priority": 999,
    "noAuth": true,
    "hidden": true,
    "deprecated": false,
    "serviceKinds": [
      "tts"
    ],
    "authHint": "",
    "modelsCount": 0,
    "sampleModels": []
  },
  {
    "id": "cursor",
    "name": "Cursor IDE",
    "alias": "cu",
    "category": "oauth",
    "authType": "oauth",
    "color": "#00D4AA",
    "textIcon": "CU",
    "website": "https://cursor.com",
    "apiKeyUrl": "https://cursor.com",
    "baseUrl": "https://api2.cursor.sh",
    "wireFormat": "cursor",
    "priority": 50,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "signupUrl": "https://cursor.com"
    },
    "serviceKinds": [
      "llm"
    ],
    "authHint": "",
    "modelsCount": 14,
    "sampleModels": [
      "default",
      "claude-4.5-opus-high-thinking",
      "claude-4.5-opus-high",
      "claude-4.5-sonnet-thinking",
      "claude-4.5-sonnet",
      "claude-4.5-haiku"
    ]
  },
  {
    "id": "dahl",
    "name": "Dahl Inference",
    "alias": "dahl",
    "aliases": [
      "dahl-inference"
    ],
    "category": "apikey",
    "authType": "apikey",
    "color": "#1E40AF",
    "textIcon": "DH",
    "website": "https://dahl.global",
    "apiKeyUrl": "https://dahl.global/dashboard",
    "baseUrl": "https://inference.dahl.global/v1/chat/completions",
    "wireFormat": "openai",
    "priority": 120,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "text": "OpenAI-compatible Gonka inference node. Small, fixed catalogue (GLM-5.3-Flash, DeepSeek-V4-Flash, MiniMax-M2.7) at a flat per-token rate.",
      "apiKeyUrl": "https://dahl.global/dashboard"
    },
    "serviceKinds": [
      "llm"
    ],
    "authHint": "",
    "modelsCount": 3,
    "sampleModels": [
      "zai-org/GLM-5.3-Flash",
      "deepseek-ai/DeepSeek-V4-Flash-0731",
      "MiniMaxAI/MiniMax-M2.7"
    ]
  },
  {
    "id": "deepgram",
    "name": "Deepgram",
    "alias": "deepgram",
    "aliases": [
      "dg"
    ],
    "category": "apikey",
    "authType": "apikey",
    "color": "#13EF93",
    "textIcon": "DG",
    "website": "https://deepgram.com",
    "apiKeyUrl": "https://console.deepgram.com/api-keys",
    "baseUrl": "https://api.deepgram.com/v1/listen",
    "wireFormat": "openai",
    "priority": 20,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "text": "$200 free credit on signup (no card required). Aura-1: $0.015/1k chars, Aura-2: $0.030/1k chars (Pay-As-You-Go).",
      "apiKeyUrl": "https://console.deepgram.com/api-keys"
    },
    "serviceKinds": [
      "stt"
    ],
    "authHint": "",
    "modelsCount": 4,
    "sampleModels": [
      "nova-3",
      "nova-2",
      "whisper-large",
      "nova"
    ]
  },
  {
    "id": "deepseek",
    "name": "DeepSeek",
    "alias": "deepseek",
    "aliases": [
      "ds"
    ],
    "category": "apikey",
    "authType": "apikey",
    "color": "#4D6BFE",
    "textIcon": "DS",
    "website": "https://deepseek.com",
    "apiKeyUrl": "https://platform.deepseek.com/api_keys",
    "baseUrl": "https://api.deepseek.com/chat/completions",
    "wireFormat": "openai",
    "priority": 110,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "apiKeyUrl": "https://platform.deepseek.com/api_keys"
    },
    "serviceKinds": [
      "llm"
    ],
    "authHint": "",
    "modelsCount": 10,
    "sampleModels": [
      "deepseek-v5-pro",
      "deepseek-v5-flash",
      "deepseek-v4-pro",
      "deepseek-v4-pro-max",
      "deepseek-v4-pro-none",
      "deepseek-v4.1-flash"
    ]
  },
  {
    "id": "deepseek-web",
    "name": "DeepSeek Web",
    "alias": "deepseek-web",
    "aliases": [
      "dsw",
      "deepseek-cookie"
    ],
    "category": "webCookie",
    "authType": "cookie",
    "color": "#4D6BFE",
    "textIcon": "DSW",
    "website": "https://chat.deepseek.com",
    "apiKeyUrl": "https://chat.deepseek.com",
    "baseUrl": "https://chat.deepseek.com/api/v0",
    "wireFormat": "openai",
    "priority": 140,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "apiKeyUrl": "https://chat.deepseek.com"
    },
    "serviceKinds": [
      "llm"
    ],
    "authHint": "Paste userToken dari chat.deepseek.com (Buka chat.deepseek.com -> F12 -> Application -> Local Storage -> https://chat.deepseek.com -> cari key 'userToken' -> copy isinya)",
    "modelsCount": 9,
    "sampleModels": [
      "deepseek-v5-chat",
      "deepseek-v5-reasoner",
      "deepseek-chat",
      "deepseek-reasoner",
      "deepseek-v4.1-flash",
      "deepseek-v4.1-pro"
    ]
  },
  {
    "id": "desearch",
    "name": "Desearch",
    "alias": "desearch",
    "category": "apikey",
    "authType": "apikey",
    "color": "#1E4094",
    "textIcon": "DS",
    "website": "https://desearch.ai",
    "apiKeyUrl": "https://console.desearch.ai/",
    "baseUrl": "https://api.desearch.ai/web",
    "wireFormat": "openai",
    "priority": 999,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "apiKeyUrl": "https://console.desearch.ai/"
    },
    "serviceKinds": [
      "webSearch"
    ],
    "authHint": "",
    "modelsCount": 0,
    "sampleModels": []
  },
  {
    "id": "devin-cli",
    "name": "Devin CLI",
    "alias": "dv",
    "aliases": [
      "devin"
    ],
    "category": "free",
    "authType": "none",
    "authModes": [
      "none"
    ],
    "color": "#6366F1",
    "textIcon": "DV",
    "website": "https://devin.ai",
    "apiKeyUrl": "https://devin.ai",
    "baseUrl": "devin://acp/stdio",
    "wireFormat": "openai",
    "priority": 999,
    "noAuth": true,
    "hidden": true,
    "deprecated": false,
    "notice": {
      "signupUrl": "https://cli.devin.ai",
      "text": "Install: `curl -fsSL https://cli.devin.ai/install.sh | bash` (macOS: `brew install --cask devin-cli`, Windows PowerShell: `irm https://static.devin.ai/cli/setup.ps1 | iex`). Then run `devin auth login`. No API key needed."
    },
    "serviceKinds": [
      "llm"
    ],
    "authHint": "",
    "modelsCount": 35,
    "sampleModels": [
      "swe-1.6-fast",
      "swe-1.6",
      "swe-1.5-fast",
      "swe-1.5",
      "claude-opus-4.7-max",
      "claude-opus-4.7-high"
    ]
  },
  {
    "id": "dothoosh",
    "name": "DotHoosh (دات‌هوش)",
    "alias": "dothoosh",
    "aliases": [
      "dh"
    ],
    "category": "apikey",
    "authType": "apikey",
    "color": "#F4600C",
    "textIcon": "DH",
    "website": "https://gateway.dothoosh.com",
    "apiKeyUrl": "https://gateway.dothoosh.com/api-keys",
    "baseUrl": "https://gateway.dothoosh.com/v1/chat/completions",
    "wireFormat": "openai",
    "priority": 120,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "text": "دات‌هوش: درگاه ایرانی مدل‌های هوش مصنوعی، سازگار با OpenAI و Anthropic، با پرداخت تومانی و کیف پول پیش‌پرداخت، بدون اشتراک ماهانه. — DotHoosh: Iranian AI gateway, OpenAI- and Anthropic-compatible, billed in Toman (IRT) from a prepaid wallet. One API key reaches every model; ids are bare (e.g. claude-sonnet-5-5, gpt-6.1-sol, gemini-4-argon, kimi-k3) and are fetched live per key.",
      "apiKeyUrl": "https://gateway.dothoosh.com/api-keys"
    },
    "serviceKinds": [
      "llm"
    ],
    "authHint": "",
    "modelsCount": 19,
    "sampleModels": [
      "claude-haiku-5-5",
      "claude-sonnet-5-5",
      "claude-opus-5-5",
      "claude-fable-5-1",
      "gpt-6-luna",
      "gpt-6.1-sol"
    ]
  },
  {
    "id": "edge-tts",
    "name": "Edge TTS",
    "alias": "edge-tts",
    "category": "freeTier",
    "authType": "none",
    "color": "#0078D4",
    "textIcon": "ET",
    "website": "",
    "apiKeyUrl": "",
    "baseUrl": "edge-tts",
    "wireFormat": "openai",
    "priority": 999,
    "noAuth": true,
    "hidden": false,
    "deprecated": false,
    "serviceKinds": [
      "tts"
    ],
    "authHint": "",
    "modelsCount": 11,
    "sampleModels": [
      "en-US-AriaNeural",
      "en-US-GuyNeural",
      "en-GB-SoniaNeural",
      "vi-VN-HoaiMyNeural",
      "vi-VN-NamMinhNeural",
      "zh-CN-XiaoxiaoNeural"
    ]
  },
  {
    "id": "elevenlabs",
    "name": "ElevenLabs",
    "alias": "el",
    "category": "apikey",
    "authType": "apikey",
    "color": "#6C47FF",
    "textIcon": "EL",
    "website": "https://elevenlabs.io",
    "apiKeyUrl": "https://elevenlabs.io/app/settings/api-keys",
    "baseUrl": "https://api.elevenlabs.io/v1/text-to-speech",
    "wireFormat": "openai",
    "priority": 999,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "apiKeyUrl": "https://elevenlabs.io/app/settings/api-keys"
    },
    "serviceKinds": [
      "tts"
    ],
    "authHint": "",
    "modelsCount": 0,
    "sampleModels": []
  },
  {
    "id": "exa",
    "name": "Exa",
    "alias": "exa",
    "category": "apikey",
    "authType": "apikey",
    "color": "#2563EB",
    "textIcon": "EX",
    "website": "https://exa.ai",
    "apiKeyUrl": "https://dashboard.exa.ai/api-keys",
    "baseUrl": "https://api.exa.ai/search",
    "wireFormat": "openai",
    "priority": 999,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "apiKeyUrl": "https://dashboard.exa.ai/api-keys"
    },
    "serviceKinds": [
      "webSearch",
      "webFetch"
    ],
    "authHint": "",
    "modelsCount": 0,
    "sampleModels": []
  },
  {
    "id": "fal-ai",
    "name": "Fal.ai",
    "alias": "fal-ai",
    "aliases": [
      "fal"
    ],
    "category": "apikey",
    "authType": "apikey",
    "color": "#2563EB",
    "textIcon": "FL",
    "website": "https://fal.ai",
    "apiKeyUrl": "https://fal.ai/dashboard/keys",
    "baseUrl": "https://queue.fal.run",
    "wireFormat": "openai",
    "priority": 90,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "apiKeyUrl": "https://fal.ai/dashboard/keys"
    },
    "serviceKinds": [
      "image"
    ],
    "authHint": "",
    "modelsCount": 7,
    "sampleModels": [
      "fal-ai/flux/schnell",
      "fal-ai/flux/dev",
      "fal-ai/flux-pro/v1.1",
      "fal-ai/flux-pro/v1.1-ultra",
      "fal-ai/recraft-v3",
      "fal-ai/ideogram/v2"
    ]
  },
  {
    "id": "featherless",
    "name": "Featherless",
    "alias": "featherless",
    "aliases": [
      "fl"
    ],
    "category": "apikey",
    "authType": "apikey",
    "color": "#111827",
    "textIcon": "FL",
    "website": "https://featherless.ai",
    "apiKeyUrl": "https://featherless.ai/account/api-keys",
    "baseUrl": "https://api.featherless.ai/v1/chat/completions",
    "wireFormat": "openai",
    "priority": 65,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "apiKeyUrl": "https://featherless.ai/account/api-keys"
    },
    "serviceKinds": [
      "llm"
    ],
    "authHint": "",
    "modelsCount": 7,
    "sampleModels": [
      "deepseek-ai/DeepSeek-V4-Pro",
      "deepseek-ai/DeepSeek-V4-Flash",
      "zai-org/GLM-5.2",
      "zai-org/GLM-5.1",
      "moonshotai/Kimi-K2.7-Code",
      "moonshotai/Kimi-K2.6"
    ]
  },
  {
    "id": "firecrawl",
    "name": "Firecrawl",
    "alias": "firecrawl",
    "category": "apikey",
    "authType": "apikey",
    "color": "#F59E0B",
    "textIcon": "FC",
    "website": "https://firecrawl.dev",
    "apiKeyUrl": "https://www.firecrawl.dev/app/api-keys",
    "baseUrl": "",
    "wireFormat": "openai",
    "priority": 999,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "apiKeyUrl": "https://www.firecrawl.dev/app/api-keys"
    },
    "serviceKinds": [
      "webFetch"
    ],
    "authHint": "",
    "modelsCount": 0,
    "sampleModels": []
  },
  {
    "id": "fireworks",
    "name": "Fireworks AI",
    "alias": "fireworks",
    "category": "apikey",
    "authType": "apikey",
    "color": "#7B2EF2",
    "textIcon": "FW",
    "website": "https://fireworks.ai",
    "apiKeyUrl": "https://fireworks.ai/account/api-keys",
    "baseUrl": "https://api.fireworks.ai/inference/v1/chat/completions",
    "wireFormat": "openai",
    "priority": 50,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "apiKeyUrl": "https://fireworks.ai/account/api-keys"
    },
    "serviceKinds": [
      "llm",
      "embedding"
    ],
    "authHint": "",
    "modelsCount": 4,
    "sampleModels": [
      "accounts/fireworks/models/deepseek-v3p1",
      "accounts/fireworks/models/llama-v3p3-70b-instruct",
      "accounts/fireworks/models/qwen3-235b-a22b",
      "nomic-ai/nomic-embed-text-v1.5"
    ]
  },
  {
    "id": "fish-audio",
    "name": "Fish Audio",
    "alias": "fish",
    "category": "apikey",
    "authType": "apikey",
    "color": "#1E9BF0",
    "textIcon": "FA",
    "website": "https://fish.audio",
    "apiKeyUrl": "https://fish.audio/app/api-keys/",
    "baseUrl": "https://api.fish.audio/v1/tts",
    "wireFormat": "openai",
    "priority": 999,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "apiKeyUrl": "https://fish.audio/app/api-keys/"
    },
    "serviceKinds": [
      "tts"
    ],
    "authHint": "",
    "modelsCount": 0,
    "sampleModels": []
  },
  {
    "id": "freepi",
    "name": "FreePI",
    "alias": "fp",
    "aliases": [
      "freepi",
      "free-pi"
    ],
    "category": "oauth",
    "authType": "oauth",
    "authModes": [
      "oauth",
      "apikey"
    ],
    "color": "#3B82F6",
    "textIcon": "FP",
    "website": "https://freepi.ai",
    "apiKeyUrl": "https://freepi.ai",
    "baseUrl": "https://api.freepi.ai/v1/chat/completions",
    "wireFormat": "openai",
    "priority": 85,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "signupUrl": "https://freepi.ai"
    },
    "serviceKinds": [
      "llm"
    ],
    "authHint": "",
    "modelsCount": 30,
    "sampleModels": [
      "particle",
      "deepseek-v4.1-flash",
      "glm-5.3-flash",
      "deepseek-v4-flash",
      "savant-1.4",
      "deepseek-v4-pro"
    ]
  },
  {
    "id": "gemini",
    "name": "Gemini",
    "alias": "gemini",
    "category": "freeTier",
    "authType": "apikey",
    "authModes": [
      "apikey"
    ],
    "color": "#4285F4",
    "textIcon": "GE",
    "website": "https://ai.google.dev",
    "apiKeyUrl": "https://aistudio.google.com/app/apikey",
    "baseUrl": "https://generativelanguage.googleapis.com/v1beta/models",
    "wireFormat": "gemini",
    "priority": 50,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "apiKeyUrl": "https://aistudio.google.com/app/apikey"
    },
    "serviceKinds": [
      "llm",
      "embedding",
      "image",
      "imageToText",
      "webSearch",
      "tts",
      "stt"
    ],
    "authHint": "",
    "modelsCount": 28,
    "sampleModels": [
      "gemini-4-argon",
      "gemini-3.8-flash",
      "gemini-3.7-flash",
      "gemini-3.6-flash",
      "gemini-3.5-flash-lite",
      "gemini-3.1-pro-preview"
    ]
  },
  {
    "id": "gemini-cli",
    "name": "Gemini CLI",
    "alias": "gc",
    "category": "free",
    "authType": "apikey",
    "color": "#4285F4",
    "textIcon": "GE",
    "website": "https://github.com/google-gemini/gemini-cli",
    "apiKeyUrl": "https://github.com/google-gemini/gemini-cli",
    "baseUrl": "https://cloudcode-pa.googleapis.com/v1internal",
    "wireFormat": "gemini-cli",
    "priority": 20,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "signupUrl": "https://github.com/google-gemini/gemini-cli"
    },
    "serviceKinds": [
      "llm"
    ],
    "authHint": "",
    "modelsCount": 7,
    "sampleModels": [
      "gemini-3.1-pro-preview",
      "gemini-3-pro-preview",
      "gemini-3-flash-preview",
      "gemini-3.1-flash-lite-preview",
      "gemini-2.5-pro",
      "gemini-2.5-flash"
    ]
  },
  {
    "id": "gemini-web",
    "name": "Gemini Web",
    "alias": "gemini-web",
    "aliases": [
      "gweb",
      "gemini-cookie"
    ],
    "category": "webCookie",
    "authType": "cookie",
    "color": "#1C7DFF",
    "textIcon": "GW",
    "website": "https://gemini.google.com",
    "apiKeyUrl": "https://gemini.google.com",
    "baseUrl": "https://gemini.google.com/app",
    "wireFormat": "openai",
    "priority": 141,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "apiKeyUrl": "https://gemini.google.com"
    },
    "serviceKinds": [
      "llm"
    ],
    "authHint": "Wajib salin __Secure-1PSID dan __Secure-1PSIDTS (format: __Secure-1PSID=...; __Secure-1PSIDTS=...). Ambil di gemini.google.com -> F12 -> Application -> Storage -> Cookies. (Tips: Gunakan Firefox agar sesi awet dan tidak terikat hardware/DBSC Chrome).",
    "modelsCount": 9,
    "sampleModels": [
      "gemini-auto",
      "gemini-4-argon",
      "gemini-3.1-pro",
      "gemini-3.1-pro-preview",
      "gemini-3.8-flash",
      "gemini-3.5-flash-lite"
    ]
  },
  {
    "id": "github",
    "name": "GitHub Copilot",
    "alias": "gh",
    "category": "oauth",
    "authType": "oauth",
    "color": "#333333",
    "textIcon": "GI",
    "website": "https://github.com/features/copilot",
    "apiKeyUrl": "https://github.com/features/copilot",
    "baseUrl": "https://api.githubcopilot.com/chat/completions",
    "wireFormat": "openai",
    "priority": 40,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "signupUrl": "https://github.com/features/copilot"
    },
    "serviceKinds": [
      "llm",
      "embedding"
    ],
    "authHint": "",
    "modelsCount": 30,
    "sampleModels": [
      "gpt-5-mini",
      "gpt-5.3-codex",
      "gpt-5.4",
      "gpt-5.4-mini",
      "gpt-5.5",
      "gpt-5.6-luna"
    ]
  },
  {
    "id": "gitlab",
    "name": "GitLab Duo",
    "alias": "gitlab",
    "category": "oauth",
    "authType": "oauth",
    "color": "#FC6D26",
    "textIcon": "GL",
    "website": "https://gitlab.com",
    "apiKeyUrl": "https://gitlab.com",
    "baseUrl": "https://gitlab.com/api/v4/chat/completions",
    "wireFormat": "openai",
    "priority": 100,
    "noAuth": false,
    "hidden": true,
    "deprecated": false,
    "notice": {
      "signupUrl": "https://gitlab.com"
    },
    "serviceKinds": [
      "llm"
    ],
    "authHint": "",
    "modelsCount": 0,
    "sampleModels": []
  },
  {
    "id": "glm",
    "name": "Zai GLM Coding",
    "alias": "glm",
    "category": "oauth",
    "authType": "oauth",
    "authModes": [
      "oauth",
      "apikey"
    ],
    "color": "#2563EB",
    "textIcon": "GL",
    "website": "https://chat.z.ai",
    "apiKeyUrl": "https://chat.z.ai",
    "baseUrl": "https://zcode.z.ai/api/v1/zcode-plan/anthropic/v1/messages",
    "wireFormat": "claude",
    "priority": 140,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "apiKeyUrl": "https://chat.z.ai",
      "signupUrl": "https://chat.z.ai"
    },
    "serviceKinds": [
      "llm",
      "webSearch"
    ],
    "authHint": "",
    "modelsCount": 11,
    "sampleModels": [
      "glm-5.4",
      "glm-5.3",
      "glm-5.3-flash",
      "GLM-5.3",
      "GLM-5.3-Flash",
      "glm-5.2"
    ]
  },
  {
    "id": "glm-cn",
    "name": "GLM (China)",
    "alias": "glm-cn",
    "category": "apikey",
    "authType": "apikey",
    "color": "#DC2626",
    "textIcon": "GC",
    "website": "https://open.bigmodel.cn",
    "apiKeyUrl": "https://open.bigmodel.cn/usercenter/apikeys",
    "baseUrl": "https://open.bigmodel.cn/api/coding/paas/v4/chat/completions",
    "wireFormat": "openai",
    "priority": 130,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "apiKeyUrl": "https://open.bigmodel.cn/usercenter/apikeys"
    },
    "serviceKinds": [
      "llm"
    ],
    "authHint": "",
    "modelsCount": 11,
    "sampleModels": [
      "glm-5.4",
      "glm-5.3",
      "glm-5.3-flash",
      "glm-5.2",
      "glm-5.1",
      "glm-5-turbo"
    ]
  },
  {
    "id": "google-ai-plan",
    "name": "Google AI Ultra",
    "alias": "gaip",
    "category": "oauth",
    "authType": "oauth",
    "color": "#4285F4",
    "textIcon": "GO",
    "website": "https://ai.dev/connect",
    "apiKeyUrl": "https://ai.dev/connect",
    "baseUrl": "https://generativelanguage.googleapis.com/v1beta",
    "wireFormat": "gemini",
    "priority": 20,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "text": "Connects through OpenCode's Google sign-in (Google may show OpenCode on the consent screen). Requires an active Google AI Ultra plan; requests follow the Gemini API Unpaid Services terms (Google may use and review prompts), so avoid confidential code.",
      "signupUrl": "https://ai.dev/ultra"
    },
    "serviceKinds": [
      "llm"
    ],
    "authHint": "",
    "modelsCount": 5,
    "sampleModels": [
      "gemini-4-hydrogen",
      "gemini-4-neon",
      "gemini-4-carbon",
      "gemini-3.5-flash-lite",
      "gemini-flash-lite-latest"
    ]
  },
  {
    "id": "google-pse",
    "name": "Google PSE",
    "alias": "gpse",
    "category": "apikey",
    "authType": "apikey",
    "color": "#4285F4",
    "textIcon": "GP",
    "website": "https://programmablesearchengine.google.com",
    "apiKeyUrl": "https://programmablesearchengine.google.com/controlpanel/create",
    "baseUrl": "https://www.googleapis.com/customsearch/v1",
    "wireFormat": "openai",
    "priority": 999,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "apiKeyUrl": "https://programmablesearchengine.google.com/controlpanel/create"
    },
    "serviceKinds": [
      "webSearch"
    ],
    "authHint": "",
    "modelsCount": 0,
    "sampleModels": []
  },
  {
    "id": "google-tts",
    "name": "Google TTS",
    "alias": "google-tts",
    "category": "freeTier",
    "authType": "none",
    "color": "#4285F4",
    "textIcon": "GT",
    "website": "",
    "apiKeyUrl": "",
    "baseUrl": "google-tts",
    "wireFormat": "openai",
    "priority": 999,
    "noAuth": true,
    "hidden": false,
    "deprecated": false,
    "serviceKinds": [
      "tts"
    ],
    "authHint": "",
    "modelsCount": 60,
    "sampleModels": [
      "af",
      "ar",
      "bg",
      "bn",
      "bs",
      "ca"
    ]
  },
  {
    "id": "gptme",
    "name": "GPT.me (Luna / Terra, keyless)",
    "alias": "gptme",
    "aliases": [
      "gm",
      "gpt-me",
      "gptme-web",
      "gpt6-me"
    ],
    "category": "free",
    "authType": "none",
    "authModes": [
      "none"
    ],
    "color": "#0FA37F",
    "textIcon": "GM",
    "website": "https://gpt.me/chat",
    "apiKeyUrl": "https://gpt.me/chat",
    "baseUrl": "https://gpt.me/api/chat",
    "wireFormat": "openai",
    "priority": 86,
    "noAuth": true,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "apiKeyUrl": "https://gpt.me/chat"
    },
    "serviceKinds": [
      "llm"
    ],
    "authHint": "",
    "modelsCount": 2,
    "sampleModels": [
      "gpt-6-luna",
      "gpt-6-1-terra"
    ]
  },
  {
    "id": "grok-cli",
    "name": "Grok CLI (Grok Build)",
    "alias": "gcli",
    "aliases": [
      "grok-build",
      "gb"
    ],
    "category": "oauth",
    "authType": "oauth",
    "authModes": [
      "oauth"
    ],
    "color": "#1DA1F2",
    "textIcon": "GC",
    "website": "https://x.ai",
    "apiKeyUrl": "https://x.ai",
    "baseUrl": "https://cli-chat-proxy.grok.com/v1/responses",
    "wireFormat": "openai-responses",
    "priority": 275,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "text": "Sign in with your xAI / Grok account via device code. Uses Grok Build subscription credits (cli-chat-proxy.grok.com).",
      "signupUrl": "https://grok.com/supergrok"
    },
    "serviceKinds": [
      "llm"
    ],
    "authHint": "",
    "modelsCount": 6,
    "sampleModels": [
      "grok-build",
      "grok-4.7",
      "grok-4.5",
      "grok-4.5-high",
      "grok-4.5-medium",
      "grok-4.5-low"
    ]
  },
  {
    "id": "grok-web",
    "name": "Grok Web",
    "alias": "grok-web",
    "aliases": [
      "gw",
      "grok-cookie"
    ],
    "category": "webCookie",
    "authType": "cookie",
    "color": "#EDEDED",
    "textIcon": "GW",
    "website": "https://grok.com",
    "apiKeyUrl": "https://grok.com",
    "baseUrl": "https://grok.com/rest/app-chat",
    "wireFormat": "openai",
    "priority": 145,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "apiKeyUrl": "https://grok.com"
    },
    "serviceKinds": [
      "llm"
    ],
    "authHint": "Paste cookie sso / sso-rw dari grok.com (Buka grok.com -> F12 -> Application -> Storage -> Cookies -> cari 'sso' atau 'sso-rw')",
    "modelsCount": 5,
    "sampleModels": [
      "grok-3",
      "grok-3-mini",
      "fast",
      "expert",
      "heavy"
    ]
  },
  {
    "id": "groq",
    "name": "Groq",
    "alias": "groq",
    "category": "apikey",
    "authType": "apikey",
    "color": "#F55036",
    "textIcon": "GQ",
    "website": "https://groq.com",
    "apiKeyUrl": "https://console.groq.com/keys",
    "baseUrl": "https://api.groq.com/openai/v1/chat/completions",
    "wireFormat": "openai",
    "priority": 60,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "apiKeyUrl": "https://console.groq.com/keys"
    },
    "serviceKinds": [
      "llm",
      "imageToText",
      "stt"
    ],
    "authHint": "",
    "modelsCount": 7,
    "sampleModels": [
      "llama-3.3-70b-versatile",
      "meta-llama/llama-4-maverick-17b-128e-instruct",
      "qwen/qwen3-32b",
      "openai/gpt-oss-120b",
      "whisper-large-v3",
      "whisper-large-v3-turbo"
    ]
  },
  {
    "id": "huggingface",
    "name": "HuggingFace",
    "alias": "huggingface",
    "aliases": [
      "hf"
    ],
    "category": "apikey",
    "authType": "apikey",
    "color": "#FFD21E",
    "textIcon": "HF",
    "website": "https://huggingface.co",
    "apiKeyUrl": "https://huggingface.co/settings/tokens",
    "baseUrl": "https://router.huggingface.co/hf-inference/models",
    "wireFormat": "openai",
    "priority": 70,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "apiKeyUrl": "https://huggingface.co/settings/tokens",
      "text": "Runs through the Inference Providers router. Image and speech models are billed by the provider selected per model."
    },
    "serviceKinds": [
      "image",
      "stt"
    ],
    "authHint": "",
    "modelsCount": 25,
    "sampleModels": [
      "black-forest-labs/FLUX.1-schnell",
      "black-forest-labs/FLUX.1-dev",
      "black-forest-labs/FLUX.1-Krea-dev",
      "black-forest-labs/FLUX.1-Kontext-dev",
      "black-forest-labs/FLUX.2-dev",
      "black-forest-labs/FLUX.2-klein-9B"
    ]
  },
  {
    "id": "hyperbolic",
    "name": "Hyperbolic",
    "alias": "hyperbolic",
    "aliases": [
      "hyp"
    ],
    "category": "apikey",
    "authType": "apikey",
    "color": "#00D4FF",
    "textIcon": "HY",
    "website": "https://hyperbolic.xyz",
    "apiKeyUrl": "https://app.hyperbolic.xyz/settings",
    "baseUrl": "https://api.hyperbolic.xyz/v1/chat/completions",
    "wireFormat": "openai",
    "priority": 160,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "apiKeyUrl": "https://app.hyperbolic.xyz/settings"
    },
    "serviceKinds": [
      "llm"
    ],
    "authHint": "",
    "modelsCount": 8,
    "sampleModels": [
      "Qwen/QwQ-32B",
      "deepseek-ai/DeepSeek-R1",
      "deepseek-ai/DeepSeek-V3",
      "meta-llama/Llama-3.3-70B-Instruct",
      "meta-llama/Llama-3.2-3B-Instruct",
      "Qwen/Qwen2.5-72B-Instruct"
    ]
  },
  {
    "id": "iflow",
    "name": "iFlow AI",
    "alias": "if",
    "category": "oauth",
    "authType": "oauth",
    "color": "#6366F1",
    "textIcon": "IF",
    "website": "https://iflow.cn",
    "apiKeyUrl": "https://iflow.cn",
    "baseUrl": "https://apis.iflow.cn/v1/chat/completions",
    "wireFormat": "openai",
    "priority": 110,
    "noAuth": false,
    "hidden": true,
    "deprecated": false,
    "notice": {
      "signupUrl": "https://iflow.cn"
    },
    "serviceKinds": [
      "llm"
    ],
    "authHint": "",
    "modelsCount": 15,
    "sampleModels": [
      "qwen3-coder-plus",
      "qwen3-max",
      "qwen3-vl-plus",
      "qwen3-max-preview",
      "qwen3-235b",
      "qwen3-235b-a22b-instruct"
    ]
  },
  {
    "id": "inworld",
    "name": "Inworld TTS",
    "alias": "inworld",
    "category": "apikey",
    "authType": "apikey",
    "color": "#FF6B6B",
    "textIcon": "IW",
    "website": "https://inworld.ai",
    "apiKeyUrl": "https://platform.inworld.ai/api-keys",
    "baseUrl": "https://api.inworld.ai/tts/v1/voice",
    "wireFormat": "openai",
    "priority": 999,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "text": "Free tier: 40 minutes/month TTS. Paid: TTS-1.5 Mini $0.01/min ($15/1M chars), TTS-1.5 Max $0.025/min ($30/1M chars). 270+ voices, 15 languages.",
      "apiKeyUrl": "https://platform.inworld.ai/api-keys"
    },
    "serviceKinds": [
      "tts"
    ],
    "authHint": "",
    "modelsCount": 0,
    "sampleModels": []
  },
  {
    "id": "jetbrains",
    "name": "JetBrains AI (Grazie)",
    "alias": "jb",
    "aliases": [
      "jetbrains",
      "grazie",
      "junie"
    ],
    "category": "oauth",
    "authType": "oauth",
    "authModes": [
      "oauth"
    ],
    "color": "#7FFA8F",
    "textIcon": "JB",
    "website": "https://www.jetbrains.com/ai/",
    "apiKeyUrl": "https://www.jetbrains.com/ai/",
    "baseUrl": "https://api.jetbrains.ai/user/v5/llm/openai/v1/chat/completions",
    "wireFormat": "openai",
    "priority": 95,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "signupUrl": "https://account.jetbrains.com"
    },
    "serviceKinds": [
      "llm"
    ],
    "authHint": "",
    "modelsCount": 1,
    "sampleModels": [
      "gpt-6-luna"
    ]
  },
  {
    "id": "jina-ai",
    "name": "Jina AI",
    "alias": "jina",
    "category": "apikey",
    "authType": "apikey",
    "color": "#2563EB",
    "textIcon": "JA",
    "website": "https://jina.ai",
    "apiKeyUrl": "https://jina.ai/?sui=apikey",
    "baseUrl": "https://api.jina.ai/v1/embeddings",
    "wireFormat": "openai",
    "priority": 999,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "text": "10M free tokens on signup (non-commercial), no credit card required.",
      "apiKeyUrl": "https://jina.ai/?sui=apikey"
    },
    "serviceKinds": [
      "embedding"
    ],
    "authHint": "",
    "modelsCount": 0,
    "sampleModels": []
  },
  {
    "id": "jina-reader",
    "name": "Jina Reader",
    "alias": "jina-reader",
    "category": "apikey",
    "authType": "apikey",
    "color": "#000000",
    "textIcon": "JR",
    "website": "https://jina.ai/reader",
    "apiKeyUrl": "https://jina.ai/?sui=apikey",
    "baseUrl": "",
    "wireFormat": "openai",
    "priority": 999,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "apiKeyUrl": "https://jina.ai/?sui=apikey"
    },
    "serviceKinds": [
      "webFetch"
    ],
    "authHint": "",
    "modelsCount": 0,
    "sampleModels": []
  },
  {
    "id": "kilo-free",
    "name": "Kilo Free (No Auth)",
    "alias": "kf",
    "aliases": [
      "kilo-gateway",
      "kilocode-free"
    ],
    "category": "free",
    "authType": "none",
    "authModes": [
      "none"
    ],
    "color": "#FF6B35",
    "textIcon": "KF",
    "website": "https://kilo.ai",
    "apiKeyUrl": "https://kilo.ai",
    "baseUrl": "https://api.kilo.ai/api/openrouter/chat/completions",
    "wireFormat": "openai",
    "priority": 157,
    "noAuth": true,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "signupUrl": "https://kilo.ai"
    },
    "serviceKinds": [
      "llm"
    ],
    "authHint": "",
    "modelsCount": 13,
    "sampleModels": [
      "kilo-auto/free",
      "openrouter/free",
      "baidu/ernie-5.5-flash-preview:free",
      "nvidia/nemotron-3-ultra-550b-a55b:free",
      "nvidia/nemotron-3.5-super-vl:free",
      "nvidia/nemotron-3.5-lightning:free"
    ]
  },
  {
    "id": "kilocode",
    "name": "Kilo Code",
    "alias": "kc",
    "category": "oauth",
    "authType": "oauth",
    "color": "#FF6B35",
    "textIcon": "KC",
    "website": "https://kilocode.ai",
    "apiKeyUrl": "https://kilocode.ai",
    "baseUrl": "https://api.kilo.ai/api/openrouter/chat/completions",
    "wireFormat": "openai",
    "priority": 70,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "signupUrl": "https://kilocode.ai"
    },
    "serviceKinds": [
      "llm"
    ],
    "authHint": "",
    "modelsCount": 8,
    "sampleModels": [
      "anthropic/claude-sonnet-4-20250514",
      "anthropic/claude-opus-4-20250514",
      "google/gemini-2.5-pro",
      "google/gemini-2.5-flash",
      "openai/gpt-4.1",
      "openai/o3"
    ]
  },
  {
    "id": "kimchi",
    "name": "Kimchi",
    "alias": "kimchi",
    "category": "freeTier",
    "authType": "apikey",
    "authModes": [
      "oauth",
      "apikey"
    ],
    "color": "#FF521D",
    "textIcon": "KC",
    "website": "https://kimchi.dev",
    "apiKeyUrl": "https://kimchi.dev",
    "baseUrl": "https://llm.kimchi.dev/openai/v1/chat/completions",
    "wireFormat": "openai",
    "priority": 95,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "signupUrl": "https://app.kimchi.dev"
    },
    "serviceKinds": [
      "llm",
      "imageToText"
    ],
    "authHint": "",
    "modelsCount": 8,
    "sampleModels": [
      "minimax-m3",
      "kimi-k2.7",
      "kimi-k2.6",
      "kimi-k2.5",
      "nemotron-3-ultra-fp4",
      "minimax-m2.7"
    ]
  },
  {
    "id": "kimi",
    "name": "Kimi",
    "alias": "kimi",
    "aliases": [
      "kimi-coding",
      "kmc"
    ],
    "category": "oauth",
    "authType": "oauth",
    "authModes": [
      "oauth",
      "apikey"
    ],
    "color": "#1E3A8A",
    "textIcon": "KM",
    "website": "https://kimi.moonshot.cn",
    "apiKeyUrl": "https://platform.moonshot.ai/console/api-keys",
    "baseUrl": "https://api.kimi.com/coding/v1/messages",
    "wireFormat": "claude",
    "priority": 170,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "apiKeyUrl": "https://platform.moonshot.ai/console/api-keys",
      "signupUrl": "https://www.kimi.com/code"
    },
    "serviceKinds": [
      "llm",
      "webSearch"
    ],
    "authHint": "",
    "modelsCount": 10,
    "sampleModels": [
      "kimi-k3",
      "k3",
      "kimi-for-coding",
      "kimi-for-coding-highspeed",
      "kimi-k2.7-code",
      "kimi-k2.7-code-highspeed"
    ]
  },
  {
    "id": "kimi-web",
    "name": "Kimi Web",
    "alias": "kimi-web",
    "aliases": [
      "kweb",
      "kimi-cookie"
    ],
    "category": "webCookie",
    "authType": "cookie",
    "color": "#1AB69D",
    "textIcon": "KW",
    "website": "https://www.kimi.ai",
    "apiKeyUrl": "https://www.kimi.ai",
    "baseUrl": "https://www.kimi.ai",
    "wireFormat": "kimi-web",
    "priority": 142,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "apiKeyUrl": "https://www.kimi.ai"
    },
    "serviceKinds": [
      "llm"
    ],
    "authHint": "Paste access_token dari www.kimi.ai (Buka www.kimi.ai -> F12 -> Application -> Local Storage -> https://www.kimi.ai -> cari key 'access_token' -> copy nilainya)",
    "modelsCount": 2,
    "sampleModels": [
      "k3",
      "k2d6"
    ]
  },
  {
    "id": "kiro",
    "name": "Kiro AI",
    "alias": "kr",
    "category": "free",
    "authType": "apikey",
    "color": "#FF6B35",
    "textIcon": "KI",
    "website": "https://kiro.dev",
    "apiKeyUrl": "https://kiro.dev",
    "baseUrl": "https://runtime.us-east-1.kiro.dev/generateAssistantResponse",
    "wireFormat": "kiro",
    "priority": 10,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "signupUrl": "https://kiro.dev"
    },
    "serviceKinds": [
      "llm"
    ],
    "authHint": "",
    "modelsCount": 48,
    "sampleModels": [
      "claude-opus-5.5",
      "claude-opus-5.5-thinking",
      "claude-opus-5.5-agentic",
      "claude-opus-5.5-thinking-agentic",
      "claude-opus-5",
      "claude-opus-5-thinking"
    ]
  },
  {
    "id": "linkup",
    "name": "Linkup",
    "alias": "linkup",
    "category": "apikey",
    "authType": "apikey",
    "color": "#0EA5E9",
    "textIcon": "LK",
    "website": "https://linkup.so",
    "apiKeyUrl": "https://app.linkup.so/api-keys",
    "baseUrl": "https://api.linkup.so/v1/search",
    "wireFormat": "openai",
    "priority": 999,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "apiKeyUrl": "https://app.linkup.so/api-keys"
    },
    "serviceKinds": [
      "webSearch"
    ],
    "authHint": "",
    "modelsCount": 0,
    "sampleModels": []
  },
  {
    "id": "llm7",
    "name": "LLM7",
    "alias": "llm7",
    "aliases": [
      "llm-7"
    ],
    "category": "apikey",
    "authType": "apikey",
    "authModes": [
      "apikey"
    ],
    "color": "#7C3AED",
    "textIcon": "L7",
    "website": "https://llm7.io",
    "apiKeyUrl": "https://llm7.io",
    "baseUrl": "https://api.llm7.io/v1/chat/completions",
    "wireFormat": "openai",
    "priority": 999,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "apiKeyUrl": "https://llm7.io"
    },
    "serviceKinds": [
      "llm"
    ],
    "authHint": "",
    "modelsCount": 5,
    "sampleModels": [
      "gpt-5.5",
      "claude-opus-5",
      "deepseek-v4-flash",
      "grok-4.5",
      "kimi-k3"
    ]
  },
  {
    "id": "local-device",
    "name": "Local Device",
    "alias": "local-device",
    "category": "freeTier",
    "authType": "none",
    "color": "#64748B",
    "textIcon": "LD",
    "website": "",
    "apiKeyUrl": "",
    "baseUrl": "local-device",
    "wireFormat": "openai",
    "priority": 999,
    "noAuth": true,
    "hidden": false,
    "deprecated": false,
    "serviceKinds": [
      "tts"
    ],
    "authHint": "",
    "modelsCount": 1,
    "sampleModels": [
      "default"
    ]
  },
  {
    "id": "minimax",
    "name": "Minimax Coding",
    "alias": "minimax",
    "category": "apikey",
    "authType": "apikey",
    "color": "#7C3AED",
    "textIcon": "MM",
    "website": "https://www.minimaxi.com",
    "apiKeyUrl": "https://platform.minimaxi.com/user-center/basic-information/interface-key",
    "baseUrl": "https://api.minimax.io/anthropic/v1/messages",
    "wireFormat": "claude",
    "priority": 90,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "apiKeyUrl": "https://platform.minimaxi.com/user-center/basic-information/interface-key"
    },
    "serviceKinds": [
      "llm",
      "image",
      "imageToText",
      "webSearch",
      "tts"
    ],
    "authHint": "",
    "modelsCount": 15,
    "sampleModels": [
      "MiniMax-M3.1-Flash",
      "MiniMax-M3",
      "MiniMax-M4",
      "MiniMax-M2.7",
      "MiniMax-M2.5",
      "MiniMax-M2.1"
    ]
  },
  {
    "id": "minimax-cn",
    "name": "Minimax (China)",
    "alias": "minimax-cn",
    "category": "apikey",
    "authType": "apikey",
    "color": "#DC2626",
    "textIcon": "MC",
    "website": "https://www.minimaxi.com",
    "apiKeyUrl": "https://platform.minimaxi.com/user-center/basic-information/interface-key",
    "baseUrl": "https://api.minimaxi.com/anthropic/v1/messages",
    "wireFormat": "claude",
    "priority": 190,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "apiKeyUrl": "https://platform.minimaxi.com/user-center/basic-information/interface-key"
    },
    "serviceKinds": [
      "llm",
      "tts"
    ],
    "authHint": "",
    "modelsCount": 13,
    "sampleModels": [
      "MiniMax-M3",
      "MiniMax-M4",
      "MiniMax-M2.7",
      "MiniMax-M2.5",
      "MiniMax-M2.1",
      "speech-2.8-hd"
    ]
  },
  {
    "id": "minimax-code",
    "name": "MiniMax Code",
    "alias": "mm",
    "category": "oauth",
    "authType": "oauth",
    "authModes": [
      "oauth"
    ],
    "color": "#FF4D4F",
    "textIcon": "MM",
    "website": "https://agent.minimax.cn",
    "apiKeyUrl": "https://agent.minimax.cn",
    "baseUrl": "https://agent.minimax.cn/mavis/api/v1/llm/v1/messages",
    "wireFormat": "claude",
    "priority": 80,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "serviceKinds": [
      "llm"
    ],
    "authHint": "",
    "modelsCount": 4,
    "sampleModels": [
      "MiniMax-M3.1-Flash-Preview",
      "MiniMax-M3",
      "MiniMax-M2.7",
      "MiniMax-M2.7-highspeed"
    ]
  },
  {
    "id": "minimax-code-global",
    "name": "MiniMax Code (Global)",
    "alias": "mmg",
    "category": "oauth",
    "authType": "oauth",
    "authModes": [
      "oauth"
    ],
    "color": "#FF4D4F",
    "textIcon": "MM",
    "website": "https://agent.minimax.io",
    "apiKeyUrl": "https://agent.minimax.io",
    "baseUrl": "https://agent.minimax.io/mavis/api/v1/llm/v1/messages",
    "wireFormat": "claude",
    "priority": 80,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "serviceKinds": [
      "llm"
    ],
    "authHint": "",
    "modelsCount": 4,
    "sampleModels": [
      "MiniMax-M3.1-Flash-Preview",
      "MiniMax-M3",
      "MiniMax-M2.7",
      "MiniMax-M2.7-highspeed"
    ]
  },
  {
    "id": "mistral",
    "name": "Mistral",
    "alias": "mistral",
    "category": "apikey",
    "authType": "apikey",
    "color": "#FF7000",
    "textIcon": "MI",
    "website": "https://mistral.ai",
    "apiKeyUrl": "https://console.mistral.ai/api-keys",
    "baseUrl": "https://api.mistral.ai/v1/chat/completions",
    "wireFormat": "openai",
    "priority": 80,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "apiKeyUrl": "https://console.mistral.ai/api-keys"
    },
    "serviceKinds": [
      "llm",
      "imageToText",
      "embedding"
    ],
    "authHint": "",
    "modelsCount": 4,
    "sampleModels": [
      "mistral-large-latest",
      "codestral-latest",
      "mistral-medium-latest",
      "mistral-embed"
    ]
  },
  {
    "id": "morph",
    "name": "Morph",
    "alias": "morph",
    "aliases": [
      "morphllm"
    ],
    "category": "apikey",
    "authType": "apikey",
    "authModes": [
      "apikey"
    ],
    "color": "#14B8A6",
    "textIcon": "MP",
    "website": "https://morphllm.com",
    "apiKeyUrl": "https://morphllm.com",
    "baseUrl": "https://api.morphllm.com/v1/chat/completions",
    "wireFormat": "openai",
    "priority": 999,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "apiKeyUrl": "https://morphllm.com"
    },
    "serviceKinds": [
      "llm"
    ],
    "authHint": "",
    "modelsCount": 6,
    "sampleModels": [
      "morph-v3-large",
      "morph-v3-fast",
      "morph-qwen35-397b",
      "morph-minimax27-230b",
      "morph-qwen36-27b",
      "morph-dsv4flash"
    ]
  },
  {
    "id": "muse",
    "name": "Muse (Meta Model API)",
    "alias": "muse",
    "aliases": [
      "muse-ai",
      "meta-model-api",
      "muse-code",
      "muse-subscription"
    ],
    "category": "oauth",
    "authType": "oauth",
    "authModes": [
      "oauth",
      "apikey"
    ],
    "color": "#0866FF",
    "textIcon": "MU",
    "website": "https://muse.ai",
    "apiKeyUrl": "https://dev.meta.ai",
    "baseUrl": "https://api.meta.ai/v1/chat/completions",
    "wireFormat": "openai",
    "priority": 120,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "text": "Sign in with your Meta account (Muse Code subscription) or paste a Model API key from dev.meta.ai. Subscription keys are minted per account; Meta may train on contributor-tier data.",
      "apiKeyUrl": "https://dev.meta.ai",
      "signupUrl": "https://muse.ai"
    },
    "serviceKinds": [
      "llm"
    ],
    "authHint": "",
    "modelsCount": 6,
    "sampleModels": [
      "muse-wonder-1.0",
      "muse-spark-1.3",
      "muse-spark-1.2",
      "muse-spark-1.1",
      "muse-spark-1.3-contributor",
      "muse-spark-1.2-contributor"
    ]
  },
  {
    "id": "nanobanana",
    "name": "NanoBanana API",
    "alias": "nanobanana",
    "aliases": [
      "nb"
    ],
    "category": "apikey",
    "authType": "apikey",
    "color": "#FFD700",
    "textIcon": "🍌",
    "website": "https://nanobananaapi.ai",
    "apiKeyUrl": "https://nanobananaapi.ai/dashboard",
    "baseUrl": "https://api.nanobananaapi.ai/v1/chat/completions",
    "wireFormat": "openai",
    "priority": 80,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "text": "3rd-party proxy for Google Nano Banana (Gemini 2.5/3 Flash Image). For official, use Gemini provider.",
      "apiKeyUrl": "https://nanobananaapi.ai/dashboard"
    },
    "serviceKinds": [
      "image"
    ],
    "authHint": "",
    "modelsCount": 2,
    "sampleModels": [
      "nanobanana-flash",
      "nanobanana-pro"
    ]
  },
  {
    "id": "nebius",
    "name": "Nebius AI",
    "alias": "nebius",
    "category": "apikey",
    "authType": "apikey",
    "color": "#6C5CE7",
    "textIcon": "NB",
    "website": "https://nebius.com",
    "apiKeyUrl": "https://studio.nebius.com/settings/api-keys",
    "baseUrl": "https://api.studio.nebius.ai/v1/chat/completions",
    "wireFormat": "openai",
    "priority": 70,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "apiKeyUrl": "https://studio.nebius.com/settings/api-keys"
    },
    "serviceKinds": [
      "llm",
      "embedding"
    ],
    "authHint": "",
    "modelsCount": 2,
    "sampleModels": [
      "meta-llama/Llama-3.3-70B-Instruct",
      "Qwen/Qwen3-Embedding-8B"
    ]
  },
  {
    "id": "notion-web",
    "name": "Notion AI Web",
    "alias": "notion-web",
    "aliases": [
      "notion-cookie"
    ],
    "category": "webCookie",
    "authType": "cookie",
    "color": "#000000",
    "textIcon": "NW",
    "website": "https://www.notion.so",
    "apiKeyUrl": "https://www.notion.so",
    "baseUrl": "https://www.notion.so/api/v3",
    "wireFormat": "openai",
    "priority": 150,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "apiKeyUrl": "https://www.notion.so"
    },
    "serviceKinds": [
      "llm"
    ],
    "authHint": "Paste cookie token_v2 dari notion.so (Buka notion.so -> F12 -> Application -> Storage -> Cookies -> cari 'token_v2')",
    "modelsCount": 2,
    "sampleModels": [
      "claude-3-5-sonnet",
      "gpt-4o"
    ]
  },
  {
    "id": "nous",
    "name": "Nous Research",
    "alias": "nous",
    "aliases": [
      "nous-portal",
      "nous-research",
      "ns"
    ],
    "category": "freeTier",
    "authType": "oauth",
    "authModes": [
      "oauth",
      "apikey"
    ],
    "color": "#7C3AED",
    "textIcon": "NR",
    "website": "https://nousresearch.com",
    "apiKeyUrl": "https://portal.nousresearch.com/api-keys",
    "baseUrl": "https://inference-api.nousresearch.com/v1/chat/completions",
    "wireFormat": "openai",
    "priority": 65,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "text": "Connect with OAuth Device Code (free account, no payment required) or a Nous Portal API key.",
      "signupUrl": "https://portal.nousresearch.com",
      "apiKeyUrl": "https://portal.nousresearch.com/api-keys"
    },
    "serviceKinds": [
      "llm",
      "imageToText"
    ],
    "authHint": "",
    "modelsCount": 8,
    "sampleModels": [
      "meituan/longcat-2.0:free",
      "meituan/longcat-2.5-preview:free",
      "stepfun/step-5-preview:free",
      "upstage/solar-mini4:free",
      "stepfun/step-3.7-flash:free",
      "poolside/laguna-s-2.1:free"
    ]
  },
  {
    "id": "nvidia",
    "name": "NVIDIA NIM",
    "alias": "nvidia",
    "category": "freeTier",
    "authType": "apikey",
    "authModes": [
      "apikey"
    ],
    "color": "#76B900",
    "textIcon": "NV",
    "website": "https://developer.nvidia.com/nim",
    "apiKeyUrl": "https://build.nvidia.com/settings/api-keys",
    "baseUrl": "https://integrate.api.nvidia.com/v1/chat/completions",
    "wireFormat": "openai",
    "priority": 20,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "text": "Free access for NVIDIA Developer Program members (prototyping & testing).",
      "apiKeyUrl": "https://build.nvidia.com/settings/api-keys"
    },
    "serviceKinds": [
      "llm",
      "tts",
      "embedding"
    ],
    "authHint": "",
    "modelsCount": 12,
    "sampleModels": [
      "minimaxai/minimax-m2.7",
      "minimaxai/minimax-m3",
      "minimaxai/minimax-m3.1-flash",
      "z-ai/glm-5.2",
      "deepseek-ai/deepseek-v4-pro",
      "deepseek-ai/deepseek-v4-flash"
    ]
  },
  {
    "id": "ollama",
    "name": "Ollama Cloud",
    "alias": "ollama",
    "category": "freeTier",
    "authType": "apikey",
    "authModes": [
      "apikey"
    ],
    "color": "#ffffffff",
    "textIcon": "OL",
    "website": "https://ollama.com",
    "apiKeyUrl": "https://ollama.com/settings/keys",
    "baseUrl": "https://ollama.com/api/chat",
    "wireFormat": "ollama",
    "priority": 30,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "text": "Free tier: light usage, 1 cloud model at a time (limits reset every 5h & 7d). Pro $20/mo · Max $100/mo.",
      "apiKeyUrl": "https://ollama.com/settings/keys"
    },
    "serviceKinds": [
      "llm",
      "webFetch"
    ],
    "authHint": "",
    "modelsCount": 8,
    "sampleModels": [
      "gpt-oss:120b",
      "kimi-k2.5",
      "glm-5",
      "minimax-m2.5",
      "glm-4.7-flash",
      "qwen3.5"
    ]
  },
  {
    "id": "ollama-local",
    "name": "Ollama Local",
    "alias": "ollama-local",
    "category": "apikey",
    "authType": "apikey",
    "color": "#ffffffff",
    "textIcon": "OL",
    "website": "https://ollama.com",
    "apiKeyUrl": "https://ollama.com",
    "baseUrl": "http://localhost:11434/api/chat",
    "wireFormat": "ollama",
    "priority": 50,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "serviceKinds": [
      "llm"
    ],
    "authHint": "",
    "modelsCount": 0,
    "sampleModels": []
  },
  {
    "id": "ollama-search",
    "name": "Ollama Search",
    "alias": "ollama-search",
    "category": "apikey",
    "authType": "apikey",
    "authModes": [
      "apikey"
    ],
    "color": "#ffffff",
    "textIcon": "OL",
    "website": "https://ollama.com",
    "apiKeyUrl": "https://ollama.com/settings/keys",
    "baseUrl": "https://ollama.com/api/web_search",
    "wireFormat": "openai",
    "priority": 999,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "text": "Web search via Ollama Cloud subscription. Reuses the API key from the Ollama (chat) provider.",
      "apiKeyUrl": "https://ollama.com/settings/keys"
    },
    "serviceKinds": [
      "webSearch"
    ],
    "authHint": "",
    "modelsCount": 0,
    "sampleModels": []
  },
  {
    "id": "openai",
    "name": "OpenAI",
    "alias": "openai",
    "category": "apikey",
    "authType": "apikey",
    "color": "#10A37F",
    "textIcon": "OA",
    "website": "https://platform.openai.com",
    "apiKeyUrl": "https://platform.openai.com/api-keys",
    "baseUrl": "https://api.openai.com/v1/chat/completions",
    "wireFormat": "openai",
    "priority": 30,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "apiKeyUrl": "https://platform.openai.com/api-keys"
    },
    "serviceKinds": [
      "llm",
      "embedding",
      "tts",
      "stt",
      "image",
      "imageToText",
      "webSearch"
    ],
    "authHint": "",
    "modelsCount": 36,
    "sampleModels": [
      "gpt-5.5",
      "gpt-5.4",
      "gpt-5.4-mini",
      "gpt-5.4-nano",
      "gpt-5.2",
      "gpt-5.1"
    ]
  },
  {
    "id": "opencode",
    "name": "OpenCode Free",
    "alias": "oc",
    "aliases": [
      "opencode"
    ],
    "category": "free",
    "authType": "none",
    "color": "#E87040",
    "textIcon": "OC",
    "website": "",
    "apiKeyUrl": "",
    "baseUrl": "https://opencode.ai",
    "wireFormat": "openai",
    "priority": 40,
    "noAuth": true,
    "hidden": false,
    "deprecated": false,
    "serviceKinds": [
      "llm",
      "systemone"
    ],
    "authHint": "",
    "modelsCount": 4,
    "sampleModels": [
      "muse-spark-1.2-contributor-free",
      "muse-spark-1.3-contributor-free",
      "union-alpha",
      "jev-1.13-free"
    ]
  },
  {
    "id": "opencode-go",
    "name": "OpenCode Go",
    "alias": "opencode-go",
    "aliases": [
      "ocg"
    ],
    "category": "apikey",
    "authType": "apikey",
    "authModes": [
      "oauth",
      "apikey"
    ],
    "color": "#E87040",
    "textIcon": "OC",
    "website": "https://opencode.ai/auth",
    "apiKeyUrl": "https://opencode.ai/auth",
    "baseUrl": "https://opencode.ai/zen/go/v1/chat/completions",
    "wireFormat": "openai",
    "priority": 210,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "text": "OpenCode Go subscription: $5/mo (then 10/mo). Sign in with your OpenCode Console account or paste an API key.",
      "apiKeyUrl": "https://opencode.ai/auth"
    },
    "serviceKinds": [
      "llm",
      "systemone"
    ],
    "authHint": "",
    "modelsCount": 48,
    "sampleModels": [
      "gemini-4-argon-contributor",
      "deepseek-flash",
      "glm-5.3-flash",
      "glm-5.3",
      "glm-5.2",
      "glm-5.1"
    ]
  },
  {
    "id": "opencode-zen",
    "name": "OpenCode Zen",
    "alias": "ocz",
    "category": "apikey",
    "authType": "apikey",
    "authModes": [
      "oauth",
      "apikey"
    ],
    "color": "#E87040",
    "textIcon": "OZ",
    "website": "https://opencode.ai/auth",
    "apiKeyUrl": "https://opencode.ai/auth",
    "baseUrl": "https://opencode.ai/zen/v1/chat/completions",
    "wireFormat": "openai",
    "priority": 205,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "text": "OpenCode Zen PAYG: pay-as-you-go. Sign in with your OpenCode Console account or paste a key from https://opencode.ai/auth.",
      "apiKeyUrl": "https://opencode.ai/auth"
    },
    "serviceKinds": [
      "llm",
      "systemone"
    ],
    "authHint": "",
    "modelsCount": 75,
    "sampleModels": [
      "claude-fable-5",
      "claude-fable-5-1",
      "claude-opus-5",
      "claude-opus-4-8",
      "claude-opus-4-7",
      "claude-opus-4-6"
    ]
  },
  {
    "id": "openrouter",
    "name": "OpenRouter",
    "alias": "openrouter",
    "category": "freeTier",
    "authType": "apikey",
    "authModes": [
      "apikey"
    ],
    "color": "#F97316",
    "textIcon": "OR",
    "website": "https://openrouter.ai",
    "apiKeyUrl": "https://openrouter.ai/settings/keys",
    "baseUrl": "https://openrouter.ai/api/v1/chat/completions",
    "wireFormat": "openai",
    "priority": 10,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "text": "Free tier: 27+ free models, no credit card needed, 200 req/day. After  0 credit: 1,000 req/day.",
      "apiKeyUrl": "https://openrouter.ai/settings/keys"
    },
    "serviceKinds": [
      "llm",
      "embedding",
      "tts",
      "imageToText",
      "video",
      "systemone"
    ],
    "authHint": "",
    "modelsCount": 20,
    "sampleModels": [
      "openai/text-embedding-3-large",
      "openai/text-embedding-3-small",
      "openai/text-embedding-ada-002",
      "qwen/qwen3-embedding-8b",
      "perplexity/pplx-embed-v1-4b",
      "perplexity/pplx-embed-v1-0.6b"
    ]
  },
  {
    "id": "ovh",
    "name": "OVH Cloud (Kepler AI Keyless)",
    "alias": "ovh",
    "aliases": [
      "kepler",
      "ovh-kepler",
      "kepler-ai"
    ],
    "category": "free",
    "authType": "none",
    "authModes": [
      "none"
    ],
    "color": "#0052D4",
    "textIcon": "OVH",
    "website": "https://endpoints.kepler.ai.cloud.ovh.net",
    "apiKeyUrl": "https://endpoints.kepler.ai.cloud.ovh.net",
    "baseUrl": "https://oai.endpoints.kepler.ai.cloud.ovh.net/v1/chat/completions",
    "wireFormat": "openai",
    "priority": 156,
    "noAuth": true,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "apiKeyUrl": "https://endpoints.kepler.ai.cloud.ovh.net"
    },
    "serviceKinds": [
      "llm"
    ],
    "authHint": "",
    "modelsCount": 8,
    "sampleModels": [
      "Qwen3.6-27B",
      "Qwen3.8-27B",
      "Qwen3.5-397B-A17B",
      "gpt-oss-120b",
      "gpt-oss-20b",
      "Mistral-Small-3.2-24B-Instruct-2506"
    ]
  },
  {
    "id": "perplexity",
    "name": "Perplexity",
    "alias": "perplexity",
    "aliases": [
      "pplx"
    ],
    "category": "apikey",
    "authType": "apikey",
    "color": "#20808D",
    "textIcon": "PP",
    "website": "https://www.perplexity.ai",
    "apiKeyUrl": "https://www.perplexity.ai/settings/api",
    "baseUrl": "https://api.perplexity.ai/chat/completions",
    "wireFormat": "openai",
    "priority": 180,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "apiKeyUrl": "https://www.perplexity.ai/settings/api"
    },
    "serviceKinds": [
      "llm",
      "webSearch"
    ],
    "authHint": "",
    "modelsCount": 2,
    "sampleModels": [
      "sonar-pro",
      "sonar"
    ]
  },
  {
    "id": "perplexity-agent",
    "name": "Perplexity Agent",
    "alias": "perplexity-agent",
    "aliases": [
      "pplx-agent",
      "pplx-responses"
    ],
    "category": "apikey",
    "authType": "apikey",
    "color": "#20808D",
    "textIcon": "PA",
    "website": "https://www.perplexity.ai",
    "apiKeyUrl": "https://www.perplexity.ai/settings/api",
    "baseUrl": "https://api.perplexity.ai/v1/responses",
    "wireFormat": "openai-responses",
    "priority": 181,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "text": "Perplexity Agent API exposes GPT, Claude, Gemini, Grok, GLM, Kimi, and Sonar models through one OpenAI-compatible Responses API.",
      "apiKeyUrl": "https://www.perplexity.ai/settings/api"
    },
    "serviceKinds": [
      "llm",
      "webSearch"
    ],
    "authHint": "",
    "modelsCount": 11,
    "sampleModels": [
      "perplexity/sonar",
      "openai/gpt-5.5",
      "openai/gpt-5.4",
      "openai/gpt-5.4-mini",
      "anthropic/claude-sonnet-4-6",
      "anthropic/claude-opus-4-8"
    ]
  },
  {
    "id": "playht",
    "name": "PlayHT",
    "alias": "playht",
    "category": "apikey",
    "authType": "apikey",
    "color": "#00B4D8",
    "textIcon": "PH",
    "website": "https://play.ht",
    "apiKeyUrl": "https://play.ht/studio/api-access",
    "baseUrl": "https://api.play.ht/api/v2/tts/stream",
    "wireFormat": "openai",
    "priority": 999,
    "noAuth": false,
    "hidden": true,
    "deprecated": false,
    "notice": {
      "apiKeyUrl": "https://play.ht/studio/api-access"
    },
    "serviceKinds": [
      "tts"
    ],
    "authHint": "",
    "modelsCount": 0,
    "sampleModels": []
  },
  {
    "id": "poolside",
    "name": "Poolside",
    "alias": "poolside",
    "aliases": [
      "ps"
    ],
    "category": "freeTier",
    "authType": "apikey",
    "authModes": [
      "apikey"
    ],
    "color": "#0EA5E9",
    "textIcon": "PS",
    "website": "https://poolside.ai",
    "apiKeyUrl": "https://platform.poolside.ai/api-keys",
    "baseUrl": "https://inference.poolside.ai/v1/chat/completions",
    "wireFormat": "openai",
    "priority": 60,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "apiKeyUrl": "https://platform.poolside.ai/api-keys"
    },
    "serviceKinds": [
      "llm"
    ],
    "authHint": "",
    "modelsCount": 2,
    "sampleModels": [
      "poolside/laguna-s-2.1",
      "poolside/laguna-xs-2.1"
    ]
  },
  {
    "id": "qoder",
    "name": "Qoder",
    "alias": "qd",
    "category": "oauth",
    "authType": "oauth",
    "authModes": [
      "oauth",
      "apikey"
    ],
    "color": "#EC4899",
    "textIcon": "QO",
    "website": "https://qoder.com",
    "apiKeyUrl": "https://qoder.com",
    "baseUrl": "https://api3.qoder.sh/algo/api/v2/service/pro/sse/agent_chat_generation",
    "wireFormat": "openai",
    "priority": 30,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "signupUrl": "https://qoder.com"
    },
    "serviceKinds": [
      "llm"
    ],
    "authHint": "Personal Access Token (pt-...) từ https://qoder.com/account/integrations",
    "modelsCount": 18,
    "sampleModels": [
      "ultimate",
      "auto",
      "performance",
      "efficient",
      "lite",
      "qmodel_38max"
    ]
  },
  {
    "id": "qoder-cn",
    "name": "Qoder CN",
    "alias": "qdcn",
    "category": "oauth",
    "authType": "oauth",
    "authModes": [
      "oauth",
      "apikey"
    ],
    "color": "#EC4899",
    "textIcon": "QO",
    "website": "https://qoder.com.cn",
    "apiKeyUrl": "https://qoder.com.cn",
    "baseUrl": "https://gateway.qoder.com.cn/algo/api/v2/service/pro/sse/agent_chat_generation",
    "wireFormat": "openai",
    "priority": 30,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "signupUrl": "https://qoder.com.cn"
    },
    "serviceKinds": [
      "llm"
    ],
    "authHint": "Personal Access Token (pt-...) from https://qoder.com.cn/account/integrations",
    "modelsCount": 16,
    "sampleModels": [
      "ultimate",
      "auto",
      "performance",
      "efficient",
      "lite",
      "qmodel_38max"
    ]
  },
  {
    "id": "recraft",
    "name": "Recraft",
    "alias": "recraft",
    "category": "apikey",
    "authType": "apikey",
    "color": "#EC4899",
    "textIcon": "RC",
    "website": "https://recraft.ai",
    "apiKeyUrl": "https://www.recraft.ai/profile/api",
    "baseUrl": "https://external.api.recraft.ai/v1/images/generations",
    "wireFormat": "openai",
    "priority": 70,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "apiKeyUrl": "https://www.recraft.ai/profile/api"
    },
    "serviceKinds": [
      "image"
    ],
    "authHint": "",
    "modelsCount": 2,
    "sampleModels": [
      "recraftv3",
      "recraftv2"
    ]
  },
  {
    "id": "river",
    "name": "River",
    "alias": "river",
    "aliases": [
      "river-ai"
    ],
    "category": "apikey",
    "authType": "apikey",
    "color": "#0284C7",
    "textIcon": "RV",
    "website": "https://river.ai",
    "apiKeyUrl": "https://console.river.ai/keys",
    "baseUrl": "https://api.river.ai/v1/chat/completions",
    "wireFormat": "openai",
    "priority": 60,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "apiKeyUrl": "https://console.river.ai/keys"
    },
    "serviceKinds": [
      "llm"
    ],
    "authHint": "",
    "modelsCount": 15,
    "sampleModels": [
      "deepseek-ai/DeepSeek-V4.1-Flash",
      "zai-org/GLM-5.3-Flash",
      "deepseek-ai/DeepSeek-V4-Flash-0731",
      "nvidia/GLM-5.2-NVFP4",
      "nvidia/GLM-5.2-NVFP4-262K",
      "nvidia/Kimi-K2.6-NVFP4"
    ]
  },
  {
    "id": "runwayml",
    "name": "Runway ML",
    "alias": "runwayml",
    "aliases": [
      "runway"
    ],
    "category": "apikey",
    "authType": "apikey",
    "color": "#000000",
    "textIcon": "RW",
    "website": "https://runwayml.com",
    "apiKeyUrl": "https://dev.runwayml.com",
    "baseUrl": "https://api.dev.runwayml.com/v1",
    "wireFormat": "openai",
    "priority": 80,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "apiKeyUrl": "https://dev.runwayml.com"
    },
    "serviceKinds": [
      "image"
    ],
    "authHint": "",
    "modelsCount": 4,
    "sampleModels": [
      "gen4_image",
      "gen4_image_turbo",
      "gen4_turbo",
      "gen3a_turbo"
    ]
  },
  {
    "id": "sambanova",
    "name": "SambaNova",
    "alias": "samba",
    "aliases": [
      "sambanova-ai"
    ],
    "category": "apikey",
    "authType": "apikey",
    "authModes": [
      "apikey"
    ],
    "color": "#F97316",
    "textIcon": "SN",
    "website": "https://sambanova.ai",
    "apiKeyUrl": "https://cloud.sambanova.ai/apis",
    "baseUrl": "https://api.sambanova.ai/v1/chat/completions",
    "wireFormat": "openai",
    "priority": 999,
    "noAuth": false,
    "hidden": true,
    "deprecated": false,
    "notice": {
      "apiKeyUrl": "https://cloud.sambanova.ai/apis"
    },
    "serviceKinds": [
      "llm"
    ],
    "authHint": "",
    "modelsCount": 1,
    "sampleModels": [
      "MiniMax-M2.7"
    ]
  },
  {
    "id": "sdwebui",
    "name": "SD WebUI",
    "alias": "sdwebui",
    "category": "apikey",
    "authType": "apikey",
    "color": "#FF7043",
    "textIcon": "SD",
    "website": "https://github.com/AUTOMATIC1111/stable-diffusion-webui",
    "apiKeyUrl": "https://github.com/AUTOMATIC1111/stable-diffusion-webui",
    "baseUrl": "http://localhost:7860/sdapi/v1/txt2img",
    "wireFormat": "openai",
    "priority": 110,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "serviceKinds": [
      "image"
    ],
    "authHint": "",
    "modelsCount": 2,
    "sampleModels": [
      "stable-diffusion-v1-5",
      "sdxl-base-1.0"
    ]
  },
  {
    "id": "searchapi",
    "name": "SearchAPI",
    "alias": "searchapi",
    "category": "apikey",
    "authType": "apikey",
    "color": "#0EA5A4",
    "textIcon": "SA",
    "website": "https://www.searchapi.io",
    "apiKeyUrl": "https://www.searchapi.io/dashboard",
    "baseUrl": "https://www.searchapi.io/api/v1/search",
    "wireFormat": "openai",
    "priority": 999,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "apiKeyUrl": "https://www.searchapi.io/dashboard"
    },
    "serviceKinds": [
      "webSearch"
    ],
    "authHint": "",
    "modelsCount": 0,
    "sampleModels": []
  },
  {
    "id": "searxng",
    "name": "SearXNG",
    "alias": "searxng",
    "category": "freeTier",
    "authType": "none",
    "color": "#3B82F6",
    "textIcon": "SX",
    "website": "https://docs.searxng.org",
    "apiKeyUrl": "https://docs.searxng.org",
    "baseUrl": "http://localhost:8888/search",
    "wireFormat": "openai",
    "priority": 999,
    "noAuth": true,
    "hidden": false,
    "deprecated": false,
    "serviceKinds": [
      "webSearch"
    ],
    "authHint": "",
    "modelsCount": 0,
    "sampleModels": []
  },
  {
    "id": "selfhosted-embedding",
    "name": "Self-hosted Embedding",
    "alias": "selfhosted-embedding",
    "category": "apikey",
    "authType": "apikey",
    "color": "#ffffffff",
    "textIcon": "SE",
    "website": "https://github.com/ggml-org/llama.cpp",
    "apiKeyUrl": "https://github.com/ggml-org/llama.cpp",
    "baseUrl": "http://localhost:8080/v1/embeddings",
    "wireFormat": "openai",
    "priority": 50,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "serviceKinds": [
      "embedding"
    ],
    "authHint": "",
    "modelsCount": 1,
    "sampleModels": [
      "embedding"
    ]
  },
  {
    "id": "selfhosted-stt",
    "name": "Self-hosted STT",
    "alias": "selfhosted-stt",
    "category": "apikey",
    "authType": "apikey",
    "color": "#ffffffff",
    "textIcon": "ST",
    "website": "https://github.com/ggml-org/whisper.cpp",
    "apiKeyUrl": "https://github.com/ggml-org/whisper.cpp",
    "baseUrl": "http://localhost:8080/v1/audio/transcriptions",
    "wireFormat": "openai",
    "priority": 50,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "serviceKinds": [
      "stt"
    ],
    "authHint": "",
    "modelsCount": 1,
    "sampleModels": [
      "whisper-1"
    ]
  },
  {
    "id": "selfhosted-tts",
    "name": "Self-hosted TTS",
    "alias": "selfhosted-tts",
    "category": "apikey",
    "authType": "apikey",
    "color": "#ffffffff",
    "textIcon": "TT",
    "website": "https://github.com/remsky/Kokoro-FastAPI",
    "apiKeyUrl": "https://github.com/remsky/Kokoro-FastAPI",
    "baseUrl": "http://localhost:8880",
    "wireFormat": "openai",
    "priority": 50,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "serviceKinds": [
      "tts"
    ],
    "authHint": "",
    "modelsCount": 1,
    "sampleModels": [
      "kokoro"
    ]
  },
  {
    "id": "serper",
    "name": "Serper",
    "alias": "serper",
    "category": "apikey",
    "authType": "apikey",
    "color": "#4F46E5",
    "textIcon": "SP",
    "website": "https://serper.dev",
    "apiKeyUrl": "https://serper.dev/api-key",
    "baseUrl": "https://google.serper.dev",
    "wireFormat": "openai",
    "priority": 999,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "apiKeyUrl": "https://serper.dev/api-key"
    },
    "serviceKinds": [
      "webSearch"
    ],
    "authHint": "",
    "modelsCount": 0,
    "sampleModels": []
  },
  {
    "id": "siliconflow",
    "name": "SiliconFlow",
    "alias": "siliconflow",
    "category": "apikey",
    "authType": "apikey",
    "color": "#5B6EF5",
    "textIcon": "SF",
    "website": "https://cloud.siliconflow.com",
    "apiKeyUrl": "https://cloud.siliconflow.com/account/ak",
    "baseUrl": "https://api.siliconflow.com/v1/chat/completions",
    "wireFormat": "openai",
    "priority": 250,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "apiKeyUrl": "https://cloud.siliconflow.com/account/ak"
    },
    "serviceKinds": [
      "llm"
    ],
    "authHint": "",
    "modelsCount": 16,
    "sampleModels": [
      "deepseek-ai/DeepSeek-V4-Pro",
      "deepseek-ai/DeepSeek-V4-Flash",
      "deepseek-ai/DeepSeek-V3.2",
      "deepseek-ai/DeepSeek-V3.2-Exp",
      "deepseek-ai/DeepSeek-V3.1",
      "deepseek-ai/DeepSeek-V3.1-Terminus"
    ]
  },
  {
    "id": "stability-ai",
    "name": "Stability AI",
    "alias": "stability-ai",
    "aliases": [
      "stability"
    ],
    "category": "apikey",
    "authType": "apikey",
    "color": "#8B5CF6",
    "textIcon": "SA",
    "website": "https://stability.ai",
    "apiKeyUrl": "https://platform.stability.ai/account/keys",
    "baseUrl": "https://api.stability.ai/v2beta/stable-image/generate",
    "wireFormat": "openai",
    "priority": 60,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "apiKeyUrl": "https://platform.stability.ai/account/keys"
    },
    "serviceKinds": [
      "image"
    ],
    "authHint": "",
    "modelsCount": 5,
    "sampleModels": [
      "stable-image-ultra",
      "stable-image-core",
      "sd3.5-large",
      "sd3.5-large-turbo",
      "sd3.5-medium"
    ]
  },
  {
    "id": "tavily",
    "name": "Tavily",
    "alias": "tavily",
    "category": "apikey",
    "authType": "apikey",
    "color": "#5B21B6",
    "textIcon": "TV",
    "website": "https://tavily.com",
    "apiKeyUrl": "https://app.tavily.com/home",
    "baseUrl": "https://api.tavily.com/search",
    "wireFormat": "openai",
    "priority": 999,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "apiKeyUrl": "https://app.tavily.com/home"
    },
    "serviceKinds": [
      "webSearch",
      "webFetch"
    ],
    "authHint": "",
    "modelsCount": 0,
    "sampleModels": []
  },
  {
    "id": "tencent",
    "name": "Tencent Hunyuan",
    "alias": "hunyuan",
    "aliases": [
      "hunyuan",
      "tencent-hunyuan"
    ],
    "category": "apikey",
    "authType": "apikey",
    "authModes": [
      "apikey"
    ],
    "color": "#0052D9",
    "textIcon": "HY",
    "website": "https://cloud.tencent.com/product/hunyuan",
    "apiKeyUrl": "https://console.cloud.tencent.com/hunyuan/api-key",
    "baseUrl": "https://api.hunyuan.cloud.tencent.com/v1/chat/completions",
    "wireFormat": "openai",
    "priority": 999,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "apiKeyUrl": "https://console.cloud.tencent.com/hunyuan/api-key"
    },
    "serviceKinds": [
      "llm"
    ],
    "authHint": "",
    "modelsCount": 2,
    "sampleModels": [
      "hunyuan-turbos-latest",
      "hunyuan-t1-latest"
    ]
  },
  {
    "id": "tinyfish",
    "name": "TinyFish",
    "alias": "tinyfish",
    "category": "apikey",
    "authType": "apikey",
    "color": "#FF6700",
    "textIcon": "TF",
    "website": "https://www.tinyfish.ai/",
    "apiKeyUrl": "https://agent.tinyfish.ai/api-keys",
    "baseUrl": "https://api.search.tinyfish.ai",
    "wireFormat": "openai",
    "priority": 999,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "apiKeyUrl": "https://agent.tinyfish.ai/api-keys"
    },
    "serviceKinds": [
      "webSearch",
      "webFetch"
    ],
    "authHint": "",
    "modelsCount": 0,
    "sampleModels": []
  },
  {
    "id": "together",
    "name": "Together AI",
    "alias": "together",
    "category": "apikey",
    "authType": "apikey",
    "color": "#0F6FFF",
    "textIcon": "TG",
    "website": "https://www.together.ai",
    "apiKeyUrl": "https://api.together.xyz/settings/api-keys",
    "baseUrl": "https://api.together.xyz/v1/chat/completions",
    "wireFormat": "openai",
    "priority": 60,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "apiKeyUrl": "https://api.together.xyz/settings/api-keys"
    },
    "serviceKinds": [
      "llm",
      "embedding"
    ],
    "authHint": "",
    "modelsCount": 6,
    "sampleModels": [
      "meta-llama/Llama-3.3-70B-Instruct-Turbo",
      "deepseek-ai/DeepSeek-R1",
      "Qwen/Qwen3-235B-A22B",
      "meta-llama/Llama-4-Maverick-17B-128E-Instruct-FP8",
      "BAAI/bge-large-en-v1.5",
      "togethercomputer/m2-bert-80M-8k-retrieval"
    ]
  },
  {
    "id": "tokenharbor",
    "name": "Token Harbor",
    "alias": "tokenharbor",
    "aliases": [
      "th",
      "thh"
    ],
    "category": "apikey",
    "authType": "apikey",
    "color": "#0F766E",
    "textIcon": "TH",
    "website": "https://tokenharbor.ai",
    "apiKeyUrl": "https://tokenharbor.ai/dashboard",
    "baseUrl": "https://tokenharbor.ai/v1/chat/completions",
    "wireFormat": "openai",
    "priority": 120,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "text": "OpenAI-compatible aggregator. One API key reaches every model, billed per-token from a prepaid wallet. Model ids are bare (e.g. claude-opus-5.5, gpt-6-astra, deepseek-v4.1-flash:free) and are fetched live from the provider.",
      "apiKeyUrl": "https://tokenharbor.ai/dashboard"
    },
    "serviceKinds": [
      "llm"
    ],
    "authHint": "",
    "modelsCount": 6,
    "sampleModels": [
      "claude-opus-5.5",
      "claude-sonnet-5",
      "gpt-6-astra",
      "gpt-6-sol",
      "deepseek-v4.1-flash:free",
      "grok-4.7"
    ]
  },
  {
    "id": "tokenrouter",
    "name": "TokenRouter",
    "alias": "tokenrouter",
    "aliases": [
      "tr"
    ],
    "category": "apikey",
    "authType": "apikey",
    "color": "#0EA5E9",
    "textIcon": "TR",
    "website": "https://www.tokenrouter.com",
    "apiKeyUrl": "https://www.tokenrouter.com",
    "baseUrl": "https://api.tokenrouter.com/v1/chat/completions",
    "wireFormat": "openai",
    "priority": 999,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "text": "OpenAI-compatible gateway. 300+ models (OpenAI, Claude, Gemini, Qwen, DeepSeek, Kimi, GLM, dsb).",
      "apiKeyUrl": "https://www.tokenrouter.com"
    },
    "serviceKinds": [
      "llm",
      "embedding",
      "image"
    ],
    "authHint": "",
    "modelsCount": 22,
    "sampleModels": [
      "anthropic/claude-haiku-4.5",
      "anthropic/claude-sonnet-4.6",
      "anthropic/claude-opus-4.8",
      "anthropic/claude-opus-4.8-fast",
      "openai/gpt-5.4",
      "openai/gpt-5.4-mini"
    ]
  },
  {
    "id": "topaz",
    "name": "Topaz",
    "alias": "topaz",
    "category": "apikey",
    "authType": "apikey",
    "color": "#059669",
    "textIcon": "TP",
    "website": "https://topazlabs.com",
    "apiKeyUrl": "https://topazlabs.com/account",
    "baseUrl": "",
    "wireFormat": "openai",
    "priority": 999,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "apiKeyUrl": "https://topazlabs.com/account"
    },
    "serviceKinds": [
      "image"
    ],
    "authHint": "",
    "modelsCount": 0,
    "sampleModels": []
  },
  {
    "id": "tortoise",
    "name": "Tortoise TTS",
    "alias": "tortoise",
    "category": "freeTier",
    "authType": "none",
    "color": "#7C3AED",
    "textIcon": "TT",
    "website": "https://github.com/neonbjb/tortoise-tts",
    "apiKeyUrl": "https://github.com/neonbjb/tortoise-tts",
    "baseUrl": "http://localhost:5000/api/tts",
    "wireFormat": "openai",
    "priority": 999,
    "noAuth": true,
    "hidden": true,
    "deprecated": false,
    "serviceKinds": [
      "tts"
    ],
    "authHint": "",
    "modelsCount": 0,
    "sampleModels": []
  },
  {
    "id": "trae",
    "name": "Trae",
    "alias": "tr",
    "aliases": [
      "marscode"
    ],
    "category": "oauth",
    "authType": "oauth",
    "authModes": [
      "oauth"
    ],
    "color": "#32F08C",
    "textIcon": "TR",
    "website": "https://www.trae.ai",
    "apiKeyUrl": "https://www.trae.ai",
    "baseUrl": "https://core-normal.trae.ai/api/remote/v1",
    "wireFormat": "openai",
    "priority": 999,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "signupUrl": "https://www.trae.ai"
    },
    "serviceKinds": [
      "llm"
    ],
    "authHint": "",
    "modelsCount": 9,
    "sampleModels": [
      "auto",
      "work",
      "gemini-3.1-pro",
      "gemini-3-flash-solo",
      "minimax-m3",
      "minimax-m2.7"
    ]
  },
  {
    "id": "v1m",
    "name": "v1m (System One)",
    "alias": "v1m",
    "aliases": [
      "systemone",
      "jev"
    ],
    "category": "apikey",
    "authType": "apikey",
    "color": "#6366F1",
    "textIcon": "V1",
    "website": "https://v1m.ir",
    "apiKeyUrl": "https://v1m.ir",
    "baseUrl": "",
    "wireFormat": "openai",
    "priority": 45,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "text": "v1m System One calibrated decision engine. Fast probabilistic evaluations over state and questions.",
      "apiKeyUrl": "https://v1m.ir"
    },
    "serviceKinds": [
      "systemone"
    ],
    "authHint": "",
    "hasProviderSpecificData": true,
    "modelsCount": 2,
    "sampleModels": [
      "rev-latest",
      "v1m-decision-engine"
    ]
  },
  {
    "id": "venice",
    "name": "Venice AI (Keyless Webchat)",
    "alias": "venice",
    "aliases": [
      "venice-ai",
      "veniceai"
    ],
    "category": "free",
    "authType": "none",
    "authModes": [
      "none"
    ],
    "color": "#FF5500",
    "textIcon": "VNC",
    "website": "https://venice.ai",
    "apiKeyUrl": "https://venice.ai",
    "baseUrl": "https://outerface.venice.ai/api/inference/chat",
    "wireFormat": "venice",
    "priority": 157,
    "noAuth": true,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "apiKeyUrl": "https://venice.ai"
    },
    "serviceKinds": [
      "llm"
    ],
    "authHint": "",
    "modelsCount": 6,
    "sampleModels": [
      "deepseek-v4-1-flash-uncensored",
      "olafangensan-glm-4.7-flash-heretic",
      "venice-uncensored-1-2",
      "qwen3-coder-480b-a35b-instruct-turbo",
      "nvidia-nemotron-3-nano-30b-a3b",
      "nvidia-nemotron-3-ultra-550b-a55b"
    ]
  },
  {
    "id": "vercel-ai-gateway",
    "name": "Vercel AI Gateway",
    "alias": "vercel-ai-gateway",
    "aliases": [
      "vercel"
    ],
    "category": "apikey",
    "authType": "apikey",
    "color": "#111827",
    "textIcon": "VG",
    "website": "https://vercel.com/ai-gateway",
    "apiKeyUrl": "https://vercel.com/dashboard/~/ai-gateway",
    "baseUrl": "https://ai-gateway.vercel.sh/v1/chat/completions",
    "wireFormat": "openai",
    "priority": 160,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "text": "Unified OpenAI-compatible endpoint from Vercel. Use your AI Gateway API key, then pick models with provider/model IDs like anthropic/claude-sonnet-4.6 or openai/gpt-5.4.",
      "apiKeyUrl": "https://vercel.com/dashboard/~/ai-gateway"
    },
    "serviceKinds": [
      "llm",
      "embedding",
      "image",
      "imageToText",
      "webSearch"
    ],
    "authHint": "",
    "modelsCount": 0,
    "sampleModels": []
  },
  {
    "id": "vertex",
    "name": "Vertex AI",
    "alias": "vertex",
    "aliases": [
      "vx"
    ],
    "category": "freeTier",
    "authType": "apikey",
    "color": "#4285F4",
    "textIcon": "VX",
    "website": "https://cloud.google.com/vertex-ai",
    "apiKeyUrl": "https://console.cloud.google.com/iam-admin/serviceaccounts",
    "baseUrl": "https://aiplatform.googleapis.com",
    "wireFormat": "vertex",
    "priority": 40,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "text": "New Google Cloud accounts get $300 free credits. Requires GCP project + Service Account with Vertex AI API enabled.",
      "apiKeyUrl": "https://console.cloud.google.com/iam-admin/serviceaccounts"
    },
    "serviceKinds": [
      "llm",
      "imageToText",
      "video"
    ],
    "authHint": "",
    "modelsCount": 9,
    "sampleModels": [
      "gemini-4-argon",
      "gemini-3.1-pro-preview",
      "gemini-3.1-flash-lite-preview",
      "gemini-3-flash-preview",
      "gemini-2.5-flash",
      "veo-3.1-generate-preview"
    ]
  },
  {
    "id": "vertex-partner",
    "name": "Vertex Partner",
    "alias": "vertex-partner",
    "aliases": [
      "vxp"
    ],
    "category": "apikey",
    "authType": "apikey",
    "color": "#34A853",
    "textIcon": "VP",
    "website": "https://cloud.google.com/vertex-ai/generative-ai/docs/partner-models/use-partner-models",
    "apiKeyUrl": "https://console.cloud.google.com/iam-admin/serviceaccounts",
    "baseUrl": "https://aiplatform.googleapis.com",
    "wireFormat": "openai",
    "priority": 260,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "apiKeyUrl": "https://console.cloud.google.com/iam-admin/serviceaccounts"
    },
    "serviceKinds": [
      "llm"
    ],
    "authHint": "",
    "modelsCount": 4,
    "sampleModels": [
      "deepseek-ai/deepseek-v3.2-maas",
      "qwen/qwen3-next-80b-a3b-thinking-maas",
      "qwen/qwen3-next-80b-a3b-instruct-maas",
      "zai-org/glm-5-maas"
    ]
  },
  {
    "id": "volcengine-ark",
    "name": "Volcengine Ark",
    "alias": "volcengine-ark",
    "aliases": [
      "ark"
    ],
    "category": "apikey",
    "authType": "apikey",
    "color": "#1677FF",
    "textIcon": "ARK",
    "website": "https://ark.cn-beijing.volces.com",
    "apiKeyUrl": "https://console.volcengine.com/ark/region:ark+cn-beijing/apiKey",
    "baseUrl": "https://ark.cn-beijing.volces.com/api/coding/v3/chat/completions",
    "wireFormat": "openai",
    "priority": 270,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "apiKeyUrl": "https://console.volcengine.com/ark/region:ark+cn-beijing/apiKey"
    },
    "serviceKinds": [
      "llm"
    ],
    "authHint": "",
    "modelsCount": 9,
    "sampleModels": [
      "Doubao-Seed-2.0-Code",
      "Doubao-Seed-2.0-pro",
      "Doubao-Seed-2.0-lite",
      "Doubao-Seed-Code",
      "DeepSeek-V4-Flash",
      "DeepSeek-V4-Pro"
    ]
  },
  {
    "id": "voyage-ai",
    "name": "Voyage AI",
    "alias": "voyage-ai",
    "category": "apikey",
    "authType": "apikey",
    "color": "#0EA5E9",
    "textIcon": "VG",
    "website": "https://www.voyageai.com",
    "apiKeyUrl": "https://dash.voyageai.com/api-keys",
    "baseUrl": "https://api.voyageai.com/v1/embeddings",
    "wireFormat": "openai",
    "priority": 40,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "apiKeyUrl": "https://dash.voyageai.com/api-keys"
    },
    "serviceKinds": [
      "embedding"
    ],
    "authHint": "",
    "modelsCount": 7,
    "sampleModels": [
      "voyage-3-large",
      "voyage-3.5",
      "voyage-3.5-lite",
      "voyage-code-3",
      "voyage-finance-2",
      "voyage-law-2"
    ]
  },
  {
    "id": "windsurf",
    "name": "Windsurf",
    "alias": "ws",
    "category": "oauth",
    "authType": "oauth",
    "authModes": [
      "oauth",
      "apikey"
    ],
    "color": "#14B8A6",
    "textIcon": "WI",
    "website": "https://windsurf.com",
    "apiKeyUrl": "https://windsurf.com",
    "baseUrl": "https://server.codeium.com/exa.language_server_pb.LanguageServerService/GetChatMessage",
    "wireFormat": "openai",
    "priority": 999,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "signupUrl": "https://windsurf.com"
    },
    "serviceKinds": [
      "llm"
    ],
    "authHint": "",
    "modelsCount": 75,
    "sampleModels": [
      "swe-1.6-fast",
      "swe-1.6",
      "swe-1.5-fast",
      "swe-1.5",
      "claude-opus-4.7-max",
      "claude-opus-4.7-xhigh"
    ]
  },
  {
    "id": "xai",
    "name": "xAI (Grok)",
    "alias": "xai",
    "category": "oauth",
    "authType": "oauth",
    "authModes": [
      "oauth",
      "apikey"
    ],
    "color": "#1DA1F2",
    "textIcon": "XA",
    "website": "https://x.ai",
    "apiKeyUrl": "https://console.x.ai",
    "baseUrl": "https://api.x.ai/v1/chat/completions",
    "wireFormat": "openai",
    "priority": 280,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "apiKeyUrl": "https://console.x.ai"
    },
    "serviceKinds": [
      "llm",
      "imageToText",
      "webSearch",
      "image",
      "video",
      "stt",
      "tts"
    ],
    "authHint": "",
    "modelsCount": 11,
    "sampleModels": [
      "grok-4.7",
      "grok-4.6",
      "grok-4.5",
      "grok-4",
      "grok-4-fast-reasoning",
      "grok-code-fast-1"
    ]
  },
  {
    "id": "xiaomi-mimo",
    "name": "Xiaomi MiMo",
    "alias": "xiaomi-mimo",
    "aliases": [
      "mimo",
      "mimo-desktop",
      "xmd"
    ],
    "category": "oauth",
    "authType": "oauth",
    "authModes": [
      "oauth",
      "apikey"
    ],
    "color": "#FF6900",
    "textIcon": "XM",
    "website": "https://xiaomimimo.com",
    "apiKeyUrl": "https://platform.xiaomimimo.com/console/api-keys",
    "baseUrl": "https://api.xiaomimimo.com/v1/chat/completions",
    "wireFormat": "openai",
    "priority": 290,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "apiKeyUrl": "https://platform.xiaomimimo.com/console/api-keys",
      "signupUrl": "https://mimo.xiaomimimo.com/desktop/invite/"
    },
    "serviceKinds": [
      "llm",
      "tts"
    ],
    "authHint": "",
    "regions": [
      {
        "id": "cn",
        "label": "China (中国大陆)"
      },
      {
        "id": "sgp",
        "label": "Singapore (新加坡)"
      },
      {
        "id": "ams",
        "label": "Europe · Amsterdam (欧洲)"
      },
      {
        "id": "ru",
        "label": "Russia (俄罗斯)"
      },
      {
        "id": "in",
        "label": "India (印度)"
      }
    ],
    "defaultRegion": "sgp",
    "modelsCount": 8,
    "sampleModels": [
      "mimo-v2.6-pro",
      "mimo-v2.6-flash",
      "mimo-v2.6-pro-ultraspeed",
      "mimo-v2.5-pro",
      "mimo-v2.5",
      "mimo-v2-omni"
    ]
  },
  {
    "id": "xiaomi-tokenplan",
    "name": "Xiaomi MiMo (Token Plan)",
    "alias": "xiaomi-tokenplan",
    "aliases": [
      "xmtp"
    ],
    "category": "apikey",
    "authType": "apikey",
    "color": "#FF6700",
    "textIcon": "XT",
    "website": "https://mimo.xiaomi.com",
    "apiKeyUrl": "https://mimo.xiaomi.com",
    "baseUrl": "https://token-plan-sgp.xiaomimimo.com/v1/chat/completions",
    "wireFormat": "openai",
    "priority": 300,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "text": "Xiaomi MiMo Token Plan subscription (API key starts with tp-). Token Plan keys are cluster-specific — select the region matching your subscription.",
      "apiKeyUrl": "https://mimo.xiaomi.com"
    },
    "serviceKinds": [
      "llm"
    ],
    "authHint": "",
    "hasProviderSpecificData": true,
    "regions": [
      {
        "id": "sgp",
        "label": "Singapore (新加坡)"
      },
      {
        "id": "cn",
        "label": "China (中国大陆)"
      },
      {
        "id": "ams",
        "label": "Amsterdam (阿姆斯特丹)"
      }
    ],
    "defaultRegion": "sgp",
    "modelsCount": 9,
    "sampleModels": [
      "mimo-v2.5-pro",
      "mimo-v2.5-pro-claude",
      "mimo-v2.5",
      "mimo-v2-pro",
      "mimo-v2-omni",
      "mimo-v2-tts"
    ]
  },
  {
    "id": "xquik",
    "name": "Xquik",
    "alias": "xquik",
    "category": "apikey",
    "authType": "apikey",
    "color": "#5C3327",
    "textIcon": "XQ",
    "website": "https://docs.xquik.com/api-reference/x/search-tweets",
    "apiKeyUrl": "https://xquik.com",
    "baseUrl": "https://xquik.com/api/v1/x/tweets/search",
    "wireFormat": "openai",
    "priority": 999,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "apiKeyUrl": "https://xquik.com",
      "text": "Searches public X posts. Billing uses 1 Xquik credit per returned post."
    },
    "serviceKinds": [
      "webSearch"
    ],
    "authHint": "",
    "modelsCount": 0,
    "sampleModels": []
  },
  {
    "id": "youcom",
    "name": "You.com Search",
    "alias": "youcom",
    "category": "apikey",
    "authType": "apikey",
    "color": "#7C3AED",
    "textIcon": "YC",
    "website": "https://you.com",
    "apiKeyUrl": "https://api.you.com",
    "baseUrl": "https://ydc-index.io/v1/search",
    "wireFormat": "openai",
    "priority": 999,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "apiKeyUrl": "https://api.you.com"
    },
    "serviceKinds": [
      "webSearch"
    ],
    "authHint": "",
    "modelsCount": 0,
    "sampleModels": []
  },
  {
    "id": "yuanbao-web",
    "name": "Tencent Yuanbao Web",
    "alias": "yuanbao-web",
    "aliases": [
      "ybw",
      "tencent-yuanbao"
    ],
    "category": "webCookie",
    "authType": "cookie",
    "color": "#0052D9",
    "textIcon": "YBW",
    "website": "https://yuanbao.tencent.com",
    "apiKeyUrl": "https://yuanbao.tencent.com",
    "baseUrl": "https://yuanbao.tencent.com/api",
    "wireFormat": "openai",
    "priority": 148,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "apiKeyUrl": "https://yuanbao.tencent.com"
    },
    "serviceKinds": [
      "llm"
    ],
    "authHint": "Paste your session cookie header from yuanbao.tencent.com",
    "modelsCount": 4,
    "sampleModels": [
      "deepseek-v3",
      "deepseek-r1",
      "hunyuan",
      "hunyuan-t1"
    ]
  },
  {
    "id": "zai-web",
    "name": "Zhipu Z.ai Web",
    "alias": "zai-web",
    "aliases": [
      "zw",
      "zhipu-cookie"
    ],
    "category": "webCookie",
    "authType": "cookie",
    "color": "#3B82F6",
    "textIcon": "ZW",
    "website": "https://chat.z.ai",
    "apiKeyUrl": "https://chat.z.ai",
    "baseUrl": "https://chat.z.ai/openai/chat/completions",
    "wireFormat": "openai",
    "priority": 147,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "apiKeyUrl": "https://chat.z.ai"
    },
    "serviceKinds": [
      "llm"
    ],
    "authHint": "Paste your token from chat.z.ai (DevTools -> Application -> Local Storage -> token)",
    "modelsCount": 4,
    "sampleModels": [
      "glm-5.3-flash",
      "glm-5.3",
      "glm-5.2",
      "glm-4-plus"
    ]
  },
  {
    "id": "zcode",
    "name": "ZCode (Z.ai)",
    "alias": "zc",
    "category": "oauth",
    "authType": "oauth",
    "authModes": [
      "oauth"
    ],
    "color": "#0F8BFF",
    "textIcon": "ZC",
    "website": "https://zcode.z.ai",
    "apiKeyUrl": "https://zcode.z.ai",
    "baseUrl": "https://zcode.z.ai/api/v1/zcode-plan/anthropic",
    "wireFormat": "claude",
    "priority": 999,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "apiKeyUrl": "https://zcode.z.ai",
      "signupUrl": "https://zcode.z.ai"
    },
    "serviceKinds": [
      "llm"
    ],
    "authHint": "",
    "modelsCount": 4,
    "sampleModels": [
      "GLM-5.3-Flash",
      "glm-5.3-flash",
      "GLM-5.3",
      "glm-5.3"
    ]
  },
  {
    "id": "zed",
    "name": "Zed",
    "alias": "zd",
    "category": "oauth",
    "authType": "oauth",
    "color": "#A855F7",
    "textIcon": "ZE",
    "website": "https://zed.dev",
    "apiKeyUrl": "https://zed.dev",
    "baseUrl": "https://cloud.zed.dev/completions",
    "wireFormat": "openai",
    "priority": 999,
    "noAuth": false,
    "hidden": false,
    "deprecated": false,
    "notice": {
      "signupUrl": "https://zed.dev/native_app_signin"
    },
    "serviceKinds": [
      "llm"
    ],
    "authHint": "",
    "modelsCount": 0,
    "sampleModels": []
  }
];
