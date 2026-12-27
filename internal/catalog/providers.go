package catalog

import (
	_ "embed"
	"encoding/json"
	"sort"
	"strings"

	"nexroute/internal/storage"
)

//go:embed xrouter_catalog.json
var xrouterCatalogJSON []byte

// Wire format identifiers matching xrouter/open-sse conventions.
const (
	FormatOpenAI          = "openai"
	FormatOpenAIResponses = "openai-responses"
	FormatClaude          = "claude"
	FormatGemini          = "gemini"
	FormatOllama          = "ollama"
)

// Capabilities describes what modalities and features a model supports.
type Capabilities struct {
	Vision     bool `json:"vision"`
	PDF        bool `json:"pdf"`
	AudioInput bool `json:"audioInput"`
	VideoInput bool `json:"videoInput"`
	Tools      bool `json:"tools"`
	Reasoning  bool `json:"reasoning"`
}

// ModelSpec defines a built-in model entry for a provider.
type ModelSpec struct {
	ID            string             `json:"id"`
	Name          string             `json:"name"`
	ContextWindow int                `json:"contextWindow"`
	Kind          string             `json:"kind,omitempty"` // llm | embedding | image | audio
	Capabilities  Capabilities       `json:"capabilities"`
	Pricing       storage.PriceEntry `json:"pricing"`
}

// ModelEntry is the flattened catalog model returned by GET /api/models.
type ModelEntry struct {
	ID            string             `json:"id"`
	Provider      string             `json:"provider"`
	Model         string             `json:"model"`
	Name          string             `json:"name"`
	WireFormat    string             `json:"wireFormat"`
	ContextWindow int                `json:"contextWindow"`
	Kind          string             `json:"kind"`
	Disabled      bool               `json:"disabled"`
	Capabilities  Capabilities       `json:"capabilities"`
	Pricing       storage.PriceEntry `json:"pricing"`
}

// CatalogProvider describes a built-in upstream AI provider.
type CatalogProvider struct {
	ID            string      `json:"id"`
	Alias         string      `json:"alias"`
	Name          string      `json:"name"`
	Category      string      `json:"category"` // apikey | oauth | free | local
	AuthType      string      `json:"authType"` // apikey | oauth | none
	WireFormat    string      `json:"wireFormat"`
	BaseURL       string      `json:"baseUrl"`
	AuthHeader    string      `json:"authHeader"`
	AuthPrefix    string      `json:"authPrefix"`
	NoAuth        bool              `json:"noAuth"`
	ForceStream   bool              `json:"forceStream"`
	Aliases       []string          `json:"aliases,omitempty"`
	Headers       map[string]string `json:"headers,omitempty"`
	URLSuffix     string            `json:"urlSuffix,omitempty"`
	ResponsesURL  string            `json:"responsesUrl,omitempty"`
	Description   string            `json:"description"`
	DefaultModels []ModelSpec       `json:"defaultModels"`
}

var builtinProviders = []CatalogProvider{
	{
		ID:          "openai",
		Alias:       "oai",
		Name:        "OpenAI",
		Category:    "apikey",
		AuthType:    "apikey",
		WireFormat:  FormatOpenAI,
		BaseURL:     "https://api.openai.com/v1",
		AuthHeader:  "Authorization",
		AuthPrefix:  "Bearer ",
		Description: "GPT-4o, GPT-4.1, o3, o4-mini, and embeddings via OpenAI API.",
		DefaultModels: []ModelSpec{
			{ID: "gpt-4.1", Name: "GPT-4.1", ContextWindow: 1047576, Kind: "llm", Capabilities: Capabilities{Vision: true, PDF: true, Tools: true}, Pricing: storage.PriceEntry{InputPer1M: 2.0, OutputPer1M: 8.0, CachedPer1M: 0.5}},
			{ID: "gpt-4.1-mini", Name: "GPT-4.1 Mini", ContextWindow: 1047576, Kind: "llm", Capabilities: Capabilities{Vision: true, PDF: true, Tools: true}, Pricing: storage.PriceEntry{InputPer1M: 0.4, OutputPer1M: 1.6, CachedPer1M: 0.1}},
			{ID: "gpt-4o", Name: "GPT-4o", ContextWindow: 128000, Kind: "llm", Capabilities: Capabilities{Vision: true, AudioInput: true, Tools: true}, Pricing: storage.PriceEntry{InputPer1M: 2.5, OutputPer1M: 10.0, CachedPer1M: 1.25}},
			{ID: "gpt-4o-mini", Name: "GPT-4o Mini", ContextWindow: 128000, Kind: "llm", Capabilities: Capabilities{Vision: true, Tools: true}, Pricing: storage.PriceEntry{InputPer1M: 0.15, OutputPer1M: 0.6, CachedPer1M: 0.075}},
			{ID: "o3", Name: "o3", ContextWindow: 200000, Kind: "llm", Capabilities: Capabilities{Vision: true, Tools: true, Reasoning: true}, Pricing: storage.PriceEntry{InputPer1M: 2.0, OutputPer1M: 8.0, CachedPer1M: 0.5}},
			{ID: "o4-mini", Name: "o4-mini", ContextWindow: 200000, Kind: "llm", Capabilities: Capabilities{Vision: true, Tools: true, Reasoning: true}, Pricing: storage.PriceEntry{InputPer1M: 1.1, OutputPer1M: 4.4, CachedPer1M: 0.275}},
			{ID: "text-embedding-3-small", Name: "Text Embedding 3 Small", ContextWindow: 8191, Kind: "embedding", Pricing: storage.PriceEntry{InputPer1M: 0.02}},
			{ID: "text-embedding-3-large", Name: "Text Embedding 3 Large", ContextWindow: 8191, Kind: "embedding", Pricing: storage.PriceEntry{InputPer1M: 0.13}},
		},
	},
	{
		ID:          "anthropic",
		Alias:       "cc",
		Name:        "Anthropic",
		Category:    "apikey",
		AuthType:    "apikey",
		WireFormat:  FormatClaude,
		BaseURL:     "https://api.anthropic.com/v1",
		AuthHeader:  "x-api-key",
		AuthPrefix:  "",
		Description: "Claude Opus, Sonnet, and Haiku via native Messages API.",
		DefaultModels: []ModelSpec{
			{ID: "claude-opus-4-6", Name: "Claude Opus 4.6", ContextWindow: 200000, Kind: "llm", Capabilities: Capabilities{Vision: true, PDF: true, Tools: true, Reasoning: true}, Pricing: storage.PriceEntry{InputPer1M: 15.0, OutputPer1M: 75.0, CachedPer1M: 1.5}},
			{ID: "claude-sonnet-4-6", Name: "Claude Sonnet 4.6", ContextWindow: 200000, Kind: "llm", Capabilities: Capabilities{Vision: true, PDF: true, Tools: true, Reasoning: true}, Pricing: storage.PriceEntry{InputPer1M: 3.0, OutputPer1M: 15.0, CachedPer1M: 0.3}},
			{ID: "claude-sonnet-4-5", Name: "Claude Sonnet 4.5", ContextWindow: 200000, Kind: "llm", Capabilities: Capabilities{Vision: true, PDF: true, Tools: true, Reasoning: true}, Pricing: storage.PriceEntry{InputPer1M: 3.0, OutputPer1M: 15.0, CachedPer1M: 0.3}},
			{ID: "claude-haiku-4-5", Name: "Claude Haiku 4.5", ContextWindow: 200000, Kind: "llm", Capabilities: Capabilities{Vision: true, PDF: true, Tools: true}, Pricing: storage.PriceEntry{InputPer1M: 0.8, OutputPer1M: 4.0, CachedPer1M: 0.08}},
		},
	},
	{
		ID:          "gemini",
		Alias:       "gem",
		Name:        "Google Gemini",
		Category:    "apikey",
		AuthType:    "apikey",
		WireFormat:  FormatGemini,
		BaseURL:     "https://generativelanguage.googleapis.com/v1beta",
		AuthHeader:  "x-goog-api-key",
		AuthPrefix:  "",
		Description: "Gemini 2.5 Pro, Flash, and Lite via Google Generative Language API.",
		DefaultModels: []ModelSpec{
			{ID: "gemini-2.5-pro", Name: "Gemini 2.5 Pro", ContextWindow: 1048576, Kind: "llm", Capabilities: Capabilities{Vision: true, PDF: true, AudioInput: true, VideoInput: true, Tools: true, Reasoning: true}, Pricing: storage.PriceEntry{InputPer1M: 1.25, OutputPer1M: 10.0, CachedPer1M: 0.31}},
			{ID: "gemini-2.5-flash", Name: "Gemini 2.5 Flash", ContextWindow: 1048576, Kind: "llm", Capabilities: Capabilities{Vision: true, PDF: true, AudioInput: true, VideoInput: true, Tools: true, Reasoning: true}, Pricing: storage.PriceEntry{InputPer1M: 0.15, OutputPer1M: 0.6, CachedPer1M: 0.0375}},
			{ID: "gemini-2.5-flash-lite", Name: "Gemini 2.5 Flash Lite", ContextWindow: 1048576, Kind: "llm", Capabilities: Capabilities{Vision: true, PDF: true, Tools: true}, Pricing: storage.PriceEntry{InputPer1M: 0.075, OutputPer1M: 0.3, CachedPer1M: 0.018}},
		},
	},
	{
		ID:          "deepseek",
		Alias:       "ds",
		Name:        "DeepSeek",
		Category:    "apikey",
		AuthType:    "apikey",
		WireFormat:  FormatOpenAI,
		BaseURL:     "https://api.deepseek.com/v1",
		AuthHeader:  "Authorization",
		AuthPrefix:  "Bearer ",
		Description: "DeepSeek Chat (V3) and DeepSeek Reasoner (R1).",
		DefaultModels: []ModelSpec{
			{ID: "deepseek-chat", Name: "DeepSeek Chat", ContextWindow: 128000, Kind: "llm", Capabilities: Capabilities{Tools: true}, Pricing: storage.PriceEntry{InputPer1M: 0.27, OutputPer1M: 1.1, CachedPer1M: 0.07}},
			{ID: "deepseek-reasoner", Name: "DeepSeek Reasoner", ContextWindow: 128000, Kind: "llm", Capabilities: Capabilities{Tools: true, Reasoning: true}, Pricing: storage.PriceEntry{InputPer1M: 0.55, OutputPer1M: 2.19, CachedPer1M: 0.14}},
		},
	},
	{
		ID:          "openrouter",
		Alias:       "or",
		Name:        "OpenRouter",
		Category:    "apikey",
		AuthType:    "apikey",
		WireFormat:  FormatOpenAI,
		BaseURL:     "https://openrouter.ai/api/v1",
		AuthHeader:  "Authorization",
		AuthPrefix:  "Bearer ",
		Description: "Unified gateway to 200+ models via OpenRouter.",
		DefaultModels: []ModelSpec{
			{ID: "openai/gpt-4o", Name: "OpenRouter GPT-4o", ContextWindow: 128000, Kind: "llm", Capabilities: Capabilities{Vision: true, Tools: true}, Pricing: storage.PriceEntry{InputPer1M: 2.5, OutputPer1M: 10.0}},
			{ID: "anthropic/claude-sonnet-4", Name: "OpenRouter Claude Sonnet 4", ContextWindow: 200000, Kind: "llm", Capabilities: Capabilities{Vision: true, PDF: true, Tools: true, Reasoning: true}, Pricing: storage.PriceEntry{InputPer1M: 3.0, OutputPer1M: 15.0}},
			{ID: "google/gemini-2.5-flash", Name: "OpenRouter Gemini 2.5 Flash", ContextWindow: 1048576, Kind: "llm", Capabilities: Capabilities{Vision: true, Tools: true}, Pricing: storage.PriceEntry{InputPer1M: 0.15, OutputPer1M: 0.6}},
		},
	},
	{
		ID:          "groq",
		Alias:       "groq",
		Name:        "Groq",
		Category:    "apikey",
		AuthType:    "apikey",
		WireFormat:  FormatOpenAI,
		BaseURL:     "https://api.groq.com/openai/v1",
		AuthHeader:  "Authorization",
		AuthPrefix:  "Bearer ",
		Description: "Low-latency LPU inference for Llama, Qwen, and Mixtral.",
		DefaultModels: []ModelSpec{
			{ID: "llama-3.3-70b-versatile", Name: "Llama 3.3 70B Versatile", ContextWindow: 128000, Kind: "llm", Capabilities: Capabilities{Tools: true}, Pricing: storage.PriceEntry{InputPer1M: 0.59, OutputPer1M: 0.79}},
			{ID: "llama-3.1-8b-instant", Name: "Llama 3.1 8B Instant", ContextWindow: 128000, Kind: "llm", Capabilities: Capabilities{Tools: true}, Pricing: storage.PriceEntry{InputPer1M: 0.05, OutputPer1M: 0.08}},
		},
	},
	{
		ID:          "mistral",
		Alias:       "mis",
		Name:        "Mistral AI",
		Category:    "apikey",
		AuthType:    "apikey",
		WireFormat:  FormatOpenAI,
		BaseURL:     "https://api.mistral.ai/v1",
		AuthHeader:  "Authorization",
		AuthPrefix:  "Bearer ",
		Description: "Mistral Large, Codestral, and Pixtral models.",
		DefaultModels: []ModelSpec{
			{ID: "mistral-large-latest", Name: "Mistral Large", ContextWindow: 128000, Kind: "llm", Capabilities: Capabilities{Tools: true}, Pricing: storage.PriceEntry{InputPer1M: 2.0, OutputPer1M: 6.0}},
			{ID: "codestral-latest", Name: "Codestral", ContextWindow: 256000, Kind: "llm", Capabilities: Capabilities{Tools: true}, Pricing: storage.PriceEntry{InputPer1M: 0.3, OutputPer1M: 0.9}},
		},
	},
	{
		ID:          "together",
		Alias:       "tog",
		Name:        "Together AI",
		Category:    "apikey",
		AuthType:    "apikey",
		WireFormat:  FormatOpenAI,
		BaseURL:     "https://api.together.xyz/v1",
		AuthHeader:  "Authorization",
		AuthPrefix:  "Bearer ",
		Description: "Open-weights inference for Llama, DeepSeek, and Qwen.",
		DefaultModels: []ModelSpec{
			{ID: "meta-llama/Llama-3.3-70B-Instruct-Turbo", Name: "Llama 3.3 70B Turbo", ContextWindow: 131072, Kind: "llm", Capabilities: Capabilities{Tools: true}, Pricing: storage.PriceEntry{InputPer1M: 0.88, OutputPer1M: 0.88}},
			{ID: "deepseek-ai/DeepSeek-R1", Name: "DeepSeek R1", ContextWindow: 163840, Kind: "llm", Capabilities: Capabilities{Reasoning: true}, Pricing: storage.PriceEntry{InputPer1M: 3.0, OutputPer1M: 7.0}},
		},
	},
	{
		ID:          "fireworks",
		Alias:       "fw",
		Name:        "Fireworks AI",
		Category:    "apikey",
		AuthType:    "apikey",
		WireFormat:  FormatOpenAI,
		BaseURL:     "https://api.fireworks.ai/inference/v1",
		AuthHeader:  "Authorization",
		AuthPrefix:  "Bearer ",
		Description: "Fast serverless open-weights inference.",
		DefaultModels: []ModelSpec{
			{ID: "accounts/fireworks/models/deepseek-v3", Name: "DeepSeek V3", ContextWindow: 131072, Kind: "llm", Capabilities: Capabilities{Tools: true}, Pricing: storage.PriceEntry{InputPer1M: 0.9, OutputPer1M: 0.9}},
		},
	},
	{
		ID:          "cerebras",
		Alias:       "cer",
		Name:        "Cerebras",
		Category:    "apikey",
		AuthType:    "apikey",
		WireFormat:  FormatOpenAI,
		BaseURL:     "https://api.cerebras.ai/v1",
		AuthHeader:  "Authorization",
		AuthPrefix:  "Bearer ",
		Description: "Wafer-scale high-speed inference.",
		DefaultModels: []ModelSpec{
			{ID: "llama-3.3-70b", Name: "Llama 3.3 70B", ContextWindow: 128000, Kind: "llm", Capabilities: Capabilities{Tools: true}, Pricing: storage.PriceEntry{InputPer1M: 0.85, OutputPer1M: 1.2}},
			{ID: "qwen-3-32b", Name: "Qwen 3 32B", ContextWindow: 128000, Kind: "llm", Capabilities: Capabilities{Tools: true, Reasoning: true}, Pricing: storage.PriceEntry{InputPer1M: 0.4, OutputPer1M: 0.8}},
		},
	},
	{
		ID:          "xai",
		Alias:       "xai",
		Name:        "xAI",
		Category:    "apikey",
		AuthType:    "apikey",
		WireFormat:  FormatOpenAI,
		BaseURL:     "https://api.x.ai/v1",
		AuthHeader:  "Authorization",
		AuthPrefix:  "Bearer ",
		Description: "Grok 3 and Grok 3 Mini models via xAI API.",
		DefaultModels: []ModelSpec{
			{ID: "grok-3", Name: "Grok 3", ContextWindow: 131072, Kind: "llm", Capabilities: Capabilities{Vision: true, Tools: true}, Pricing: storage.PriceEntry{InputPer1M: 3.0, OutputPer1M: 15.0}},
			{ID: "grok-3-mini", Name: "Grok 3 Mini", ContextWindow: 131072, Kind: "llm", Capabilities: Capabilities{Tools: true, Reasoning: true}, Pricing: storage.PriceEntry{InputPer1M: 0.3, OutputPer1M: 0.5}},
		},
	},
	{
		ID:          "ollama",
		Alias:       "ol",
		Name:        "Ollama (Local)",
		Category:    "local",
		AuthType:    "none",
		WireFormat:  FormatOllama,
		BaseURL:     "http://127.0.0.1:11434",
		AuthHeader:  "Authorization",
		AuthPrefix:  "Bearer ",
		NoAuth:      true,
		Description: "Local Ollama server via /api/chat or OpenAI-compatible /v1.",
		DefaultModels: []ModelSpec{
			{ID: "llama3.2", Name: "Llama 3.2", ContextWindow: 128000, Kind: "llm", Capabilities: Capabilities{Tools: true}},
			{ID: "qwen2.5-coder:14b", Name: "Qwen 2.5 Coder 14B", ContextWindow: 32768, Kind: "llm", Capabilities: Capabilities{Tools: true}},
		},
	},
	{
		ID:          "opencode",
		Alias:       "oc",
		Name:        "OpenCode",
		Category:    "free",
		AuthType:    "none",
		WireFormat:  FormatOpenAI,
		BaseURL:     "https://opencode.ai/zen/v1",
		AuthHeader:  "Authorization",
		AuthPrefix:  "Bearer ",
		NoAuth:      true,
		ForceStream: true,
		Description: "OpenCode Zen / free tier OpenAI-compatible inference.",
		DefaultModels: []ModelSpec{
			{ID: "gpt-5-nano", Name: "GPT-5 Nano (OpenCode)", ContextWindow: 128000, Kind: "llm", Capabilities: Capabilities{Tools: true}},
			{ID: "glm-4.7-free", Name: "GLM 4.7 Free", ContextWindow: 128000, Kind: "llm", Capabilities: Capabilities{Tools: true}},
		},
	},
	{
		ID:          "perplexity",
		Alias:       "pplx",
		Name:        "Perplexity",
		Category:    "apikey",
		AuthType:    "apikey",
		WireFormat:  FormatOpenAI,
		BaseURL:     "https://api.perplexity.ai",
		AuthHeader:  "Authorization",
		AuthPrefix:  "Bearer ",
		Description: "Sonar online search-grounded models.",
		DefaultModels: []ModelSpec{
			{ID: "sonar-pro", Name: "Sonar Pro", ContextWindow: 200000, Kind: "llm", Pricing: storage.PriceEntry{InputPer1M: 3.0, OutputPer1M: 15.0}},
			{ID: "sonar", Name: "Sonar", ContextWindow: 127072, Kind: "llm", Pricing: storage.PriceEntry{InputPer1M: 1.0, OutputPer1M: 1.0}},
		},
	},
	{
		ID:          "nvidia",
		Alias:       "nv",
		Name:        "NVIDIA NIM",
		Category:    "apikey",
		AuthType:    "apikey",
		WireFormat:  FormatOpenAI,
		BaseURL:     "https://integrate.api.nvidia.com/v1",
		AuthHeader:  "Authorization",
		AuthPrefix:  "Bearer ",
		Description: "NVIDIA Build / NIM hosted open models.",
		DefaultModels: []ModelSpec{
			{ID: "meta/llama-3.3-70b-instruct", Name: "Llama 3.3 70B (NIM)", ContextWindow: 128000, Kind: "llm", Capabilities: Capabilities{Tools: true}},
		},
	},
	{
		ID:          "cohere",
		Alias:       "coh",
		Name:        "Cohere",
		Category:    "apikey",
		AuthType:    "apikey",
		WireFormat:  FormatOpenAI,
		BaseURL:     "https://api.cohere.ai/compatibility/v1",
		AuthHeader:  "Authorization",
		AuthPrefix:  "Bearer ",
		Description: "Command A and Command R+ via Cohere OpenAI compatibility endpoint.",
		DefaultModels: []ModelSpec{
			{ID: "command-a-03-2025", Name: "Command A", ContextWindow: 256000, Kind: "llm", Capabilities: Capabilities{Tools: true}, Pricing: storage.PriceEntry{InputPer1M: 2.5, OutputPer1M: 10.0}},
		},
	},
	{
		ID:          "siliconflow",
		Alias:       "sf",
		Name:        "SiliconFlow",
		Category:    "apikey",
		AuthType:    "apikey",
		WireFormat:  FormatOpenAI,
		BaseURL:     "https://api.siliconflow.cn/v1",
		AuthHeader:  "Authorization",
		AuthPrefix:  "Bearer ",
		Description: "SiliconFlow hosted Qwen and DeepSeek models.",
		DefaultModels: []ModelSpec{
			{ID: "deepseek-ai/DeepSeek-V3", Name: "DeepSeek V3 (SF)", ContextWindow: 128000, Kind: "llm", Capabilities: Capabilities{Tools: true}},
		},
	},
	{
		ID:          "glm",
		Alias:       "glm",
		Name:        "Zhipu GLM",
		Category:    "apikey",
		AuthType:    "apikey",
		WireFormat:  FormatOpenAI,
		BaseURL:     "https://open.bigmodel.cn/api/paas/v4",
		AuthHeader:  "Authorization",
		AuthPrefix:  "Bearer ",
		Description: "Zhipu AI GLM-4.5 / GLM-4 series.",
		DefaultModels: []ModelSpec{
			{ID: "glm-4.5", Name: "GLM 4.5", ContextWindow: 128000, Kind: "llm", Capabilities: Capabilities{Tools: true, Reasoning: true}},
			{ID: "glm-4-flash", Name: "GLM 4 Flash", ContextWindow: 128000, Kind: "llm", Capabilities: Capabilities{Tools: true}},
		},
	},
	{
		ID:          "minimax",
		Alias:       "mm",
		Name:        "MiniMax",
		Category:    "apikey",
		AuthType:    "apikey",
		WireFormat:  FormatOpenAI,
		BaseURL:     "https://api.minimaxi.chat/v1",
		AuthHeader:  "Authorization",
		AuthPrefix:  "Bearer ",
		Description: "MiniMax M1 and Text-01 models.",
		DefaultModels: []ModelSpec{
			{ID: "MiniMax-M1", Name: "MiniMax M1", ContextWindow: 1000000, Kind: "llm", Capabilities: Capabilities{Tools: true, Reasoning: true}},
		},
	},
	{
		ID:          "kimi",
		Alias:       "km",
		Name:        "Kimi (Moonshot)",
		Category:    "apikey",
		AuthType:    "apikey",
		WireFormat:  FormatOpenAI,
		BaseURL:     "https://api.moonshot.cn/v1",
		AuthHeader:  "Authorization",
		AuthPrefix:  "Bearer ",
		Description: "Moonshot Kimi K2 and long-context models.",
		DefaultModels: []ModelSpec{
			{ID: "kimi-k2-0711-preview", Name: "Kimi K2", ContextWindow: 128000, Kind: "llm", Capabilities: Capabilities{Tools: true}, Pricing: storage.PriceEntry{InputPer1M: 0.6, OutputPer1M: 2.5}},
		},
	},
	{
		ID:          "qwen",
		Alias:       "qw",
		Name:        "Qwen (DashScope)",
		Category:    "apikey",
		AuthType:    "apikey",
		WireFormat:  FormatOpenAI,
		BaseURL:     "https://dashscope-intl.aliyuncs.com/compatible-mode/v1",
		AuthHeader:  "Authorization",
		AuthPrefix:  "Bearer ",
		Description: "Alibaba DashScope Qwen 3 and Qwen Coder models.",
		DefaultModels: []ModelSpec{
			{ID: "qwen-max", Name: "Qwen Max", ContextWindow: 128000, Kind: "llm", Capabilities: Capabilities{Tools: true}, Pricing: storage.PriceEntry{InputPer1M: 1.6, OutputPer1M: 6.4}},
			{ID: "qwen3-coder-plus", Name: "Qwen 3 Coder Plus", ContextWindow: 128000, Kind: "llm", Capabilities: Capabilities{Tools: true}},
		},
	},
	{
		ID:          "azure",
		Alias:       "az",
		Name:        "Azure OpenAI",
		Category:    "apikey",
		AuthType:    "apikey",
		WireFormat:  FormatOpenAI,
		BaseURL:     "https://{resource}.openai.azure.com/openai/deployments/{deployment}",
		AuthHeader:  "api-key",
		AuthPrefix:  "",
		Description: "Enterprise Azure OpenAI Service deployments.",
		DefaultModels: []ModelSpec{
			{ID: "gpt-4o", Name: "Azure GPT-4o", ContextWindow: 128000, Kind: "llm", Capabilities: Capabilities{Vision: true, Tools: true}},
		},
	},
	{
		ID:          "vertex",
		Alias:       "vtx",
		Name:        "Google Vertex AI",
		Category:    "apikey",
		AuthType:    "apikey",
		WireFormat:  FormatGemini,
		BaseURL:     "https://aiplatform.googleapis.com/v1",
		AuthHeader:  "Authorization",
		AuthPrefix:  "Bearer ",
		Description: "Google Cloud Vertex AI Gemini endpoints.",
		DefaultModels: []ModelSpec{
			{ID: "gemini-2.5-pro", Name: "Vertex Gemini 2.5 Pro", ContextWindow: 1048576, Kind: "llm", Capabilities: Capabilities{Vision: true, PDF: true, AudioInput: true, VideoInput: true, Tools: true, Reasoning: true}},
		},
	},
	{
		ID:          "huggingface",
		Alias:       "hf",
		Name:        "Hugging Face",
		Category:    "apikey",
		AuthType:    "apikey",
		WireFormat:  FormatOpenAI,
		BaseURL:     "https://router.huggingface.co/v1",
		AuthHeader:  "Authorization",
		AuthPrefix:  "Bearer ",
		Description: "Hugging Face Inference Router.",
		DefaultModels: []ModelSpec{
			{ID: "meta-llama/Llama-3.3-70B-Instruct", Name: "Llama 3.3 70B (HF)", ContextWindow: 128000, Kind: "llm", Capabilities: Capabilities{Tools: true}},
		},
	},
	{
		ID:          "venice",
		Alias:       "ven",
		Name:        "Venice AI",
		Category:    "apikey",
		AuthType:    "apikey",
		WireFormat:  FormatOpenAI,
		BaseURL:     "https://api.venice.ai/api/v1",
		AuthHeader:  "Authorization",
		AuthPrefix:  "Bearer ",
		Description: "Privacy-focused OpenAI-compatible inference.",
		DefaultModels: []ModelSpec{
			{ID: "llama-3.3-70b", Name: "Llama 3.3 70B (Venice)", ContextWindow: 128000, Kind: "llm", Capabilities: Capabilities{Tools: true}},
		},
	},
	{
		ID:          "codex",
		Alias:       "cx",
		Name:        "OpenAI Responses / Codex",
		Category:    "oauth",
		AuthType:    "oauth",
		WireFormat:  FormatOpenAIResponses,
		BaseURL:     "https://api.openai.com/v1",
		AuthHeader:  "Authorization",
		AuthPrefix:  "Bearer ",
		ForceStream: true,
		Description: "OpenAI Responses API wire format for Codex CLI and Responses clients.",
		DefaultModels: []ModelSpec{
			{ID: "gpt-5-codex", Name: "GPT-5 Codex", ContextWindow: 200000, Kind: "llm", Capabilities: Capabilities{Vision: true, Tools: true, Reasoning: true}, Pricing: storage.PriceEntry{InputPer1M: 1.5, OutputPer1M: 6.0}},
		},
	},
	{
		ID:          "antigravity",
		Alias:       "ag",
		Name:        "Antigravity",
		Category:    "oauth",
		AuthType:    "oauth",
		WireFormat:  FormatGemini,
		BaseURL:     "https://daily-cloudcode-pa.googleapis.com",
		AuthHeader:  "Authorization",
		AuthPrefix:  "Bearer ",
		Headers:     map[string]string{"User-Agent": "antigravity/hub/2.34.0 darwin/arm64"},
		Description: "Antigravity OAuth gateway for Gemini and Claude models.",
		DefaultModels: []ModelSpec{
			{ID: "gemini-2.5-pro", Name: "Gemini 2.5 Pro (AG)", ContextWindow: 1048576, Kind: "llm", Capabilities: Capabilities{Vision: true, PDF: true, Tools: true, Reasoning: true}},
		},
	},
}

var (
	providerByID    map[string]CatalogProvider
	providerByAlias map[string]string
)

func init() {
	providerByID = make(map[string]CatalogProvider, len(builtinProviders))
	providerByAlias = make(map[string]string, len(builtinProviders)*2)
	for _, p := range builtinProviders {
		providerByID[p.ID] = p
		providerByAlias[strings.ToLower(p.ID)] = p.ID
		if p.Alias != "" {
			providerByAlias[strings.ToLower(p.Alias)] = p.ID
		}
	}
	// Extra convenience aliases from xrouter.
	extraAliases := map[string]string{
		"google":          "gemini",
		"dashscope":       "qwen",
		"moonshot":        "kimi",
		"kimi-coding":     "kimi",
		"arena":           "arena-ai",
		"zhipu":           "glm",
		"ollama-local":    "ollama",
		"gaip":            "google-ai-plan",
		"adc":             "adcode",
		"cgt":             "chatgpt",
		"chatgpt-plan":    "chatgpt",
		"siwc":            "chatgpt",
		"kf":              "kilo-free",
		"aq":              "aws-quick",
		"jb":              "jetbrains",
		"grazie":          "jetbrains",
		"junie":           "jetbrains",
		"fp":              "freepi",
		"gm":              "gptme",
		"gcli":            "grok-cli",
		"gb":              "grok-cli",
		"dsw":             "deepseek-web",
		"deepseek-cookie": "deepseek-web",
		"cgw":             "chatgpt-web",
		"chatgpt-cookie":  "chatgpt-web",
		"gweb":            "gemini-web",
		"gemini-cookie":   "gemini-web",
		"kweb":            "kimi-web",
		"kimi-cookie":     "kimi-web",
		"ocg":             "opencode-go",
		"ocz":             "opencode-zen",
		"cbcn":            "codebuddy-cn",
		"cbai":            "codebuddy-intl",
		"mmg":             "minimax-code-global",
		"zc":              "zcode",
		"qd":              "qoder",
		"qdcn":            "qoder-cn",
		"tr":              "trae",
		"ws":              "windsurf",
		"zd":              "zed",
		"venice-ai":       "venice",
		"veniceai":        "venice",
	}
	for k, v := range extraAliases {
		providerByAlias[k] = v
	}

	// Merge full xrouter catalog: enrich built-in entries with new models/headers/metadata and add missing providers.
	type xrouterEntry struct {
		ID           string            `json:"id"`
		Alias        string            `json:"alias"`
		Aliases      []string          `json:"aliases"`
		Name         string            `json:"name"`
		Category     string            `json:"category"`
		AuthType     string            `json:"authType"`
		WireFormat   string            `json:"wireFormat"`
		BaseURL      string            `json:"baseUrl"`
		URLSuffix    string            `json:"urlSuffix"`
		ResponsesURL string            `json:"responsesUrl"`
		NoAuth       bool              `json:"noAuth"`
		Headers      map[string]string `json:"headers"`
		Models       []string          `json:"models"`
	}
	builtinIdx := make(map[string]int, len(builtinProviders))
	for i, p := range builtinProviders {
		builtinIdx[p.ID] = i
	}
	var xr []xrouterEntry
	if err := json.Unmarshal(xrouterCatalogJSON, &xr); err == nil {
		for _, item := range xr {
			if item.ID == "" {
				continue
			}
			if idx, exists := builtinIdx[item.ID]; exists {
				existing := &builtinProviders[idx]
				seenModels := make(map[string]struct{}, len(existing.DefaultModels))
				for _, m := range existing.DefaultModels {
					seenModels[strings.ToLower(m.ID)] = struct{}{}
				}
				for _, mid := range item.Models {
					if mid == "" {
						continue
					}
					if _, ok := seenModels[strings.ToLower(mid)]; !ok {
						seenModels[strings.ToLower(mid)] = struct{}{}
						existing.DefaultModels = append(existing.DefaultModels, ModelSpec{
							ID:           mid,
							Name:         mid,
							Kind:         "llm",
							Capabilities: GetModelCapabilities(existing.ID, mid),
						})
					}
				}
				if len(existing.Headers) == 0 && len(item.Headers) > 0 {
					existing.Headers = item.Headers
				}
				if existing.URLSuffix == "" && item.URLSuffix != "" {
					existing.URLSuffix = item.URLSuffix
				}
				if existing.ResponsesURL == "" && item.ResponsesURL != "" {
					existing.ResponsesURL = item.ResponsesURL
				}
				if len(existing.Aliases) == 0 && len(item.Aliases) > 0 {
					existing.Aliases = item.Aliases
				}
				for _, al := range item.Aliases {
					low := strings.ToLower(strings.TrimSpace(al))
					if low != "" {
						if _, ok := providerByAlias[low]; !ok {
							providerByAlias[low] = existing.ID
						}
					}
				}
				providerByID[existing.ID] = *existing
				continue
			}
			wf := normalizeWireFormat(item.WireFormat)
			authHeader, authPrefix := defaultAuthHeaderForWire(wf, item.AuthType)
			models := make([]ModelSpec, 0, len(item.Models))
			for _, m := range item.Models {
				models = append(models, ModelSpec{
					ID:           m,
					Name:         m,
					Kind:         "llm",
					Capabilities: Capabilities{Tools: true},
				})
			}
			cp := CatalogProvider{
				ID:            item.ID,
				Alias:         item.Alias,
				Aliases:       item.Aliases,
				Name:          item.Name,
				Category:      item.Category,
				AuthType:      item.AuthType,
				WireFormat:    wf,
				BaseURL:       item.BaseURL,
				AuthHeader:    authHeader,
				AuthPrefix:    authPrefix,
				NoAuth:        item.NoAuth,
				Headers:       item.Headers,
				URLSuffix:     item.URLSuffix,
				ResponsesURL:  item.ResponsesURL,
				DefaultModels: models,
			}
			builtinProviders = append(builtinProviders, cp)
			providerByID[cp.ID] = cp
			// Exact provider IDs always resolve to themselves (e.g. "claude" -> "claude", distinct from "anthropic").
			providerByAlias[strings.ToLower(cp.ID)] = cp.ID
			if cp.Alias != "" {
				if _, ok := providerByAlias[strings.ToLower(cp.Alias)]; !ok {
					providerByAlias[strings.ToLower(cp.Alias)] = cp.ID
				}
			}
			for _, al := range cp.Aliases {
				low := strings.ToLower(strings.TrimSpace(al))
				if low != "" {
					if _, ok := providerByAlias[low]; !ok {
						providerByAlias[low] = cp.ID
					}
				}
			}
		}
	}
}

func normalizeWireFormat(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "claude", "anthropic":
		return FormatClaude
	case "gemini", "antigravity":
		return FormatGemini
	case "ollama":
		return FormatOllama
	case "openai-responses", "responses":
		return FormatOpenAIResponses
	default:
		return FormatOpenAI
	}
}

func defaultAuthHeaderForWire(wf, authType string) (string, string) {
	if authType == "cookie" {
		return "Cookie", ""
	}
	switch wf {
	case FormatClaude:
		return "x-api-key", ""
	case FormatGemini:
		return "x-goog-api-key", ""
	default:
		return "Authorization", "Bearer "
	}
}

// ListProviders returns a copy of all built-in catalog providers.
func ListProviders() []CatalogProvider {
	out := make([]CatalogProvider, len(builtinProviders))
	copy(out, builtinProviders)
	return out
}

// ResolveProviderID maps a provider ID or short alias to its canonical provider ID.
// Returns "" if unknown.
func ResolveProviderID(idOrAlias string) string {
	key := strings.ToLower(strings.TrimSpace(idOrAlias))
	if key == "" {
		return ""
	}
	return providerByAlias[key]
}

// GetProvider returns a built-in provider definition by ID or alias.
func GetProvider(idOrAlias string) (CatalogProvider, bool) {
	id := ResolveProviderID(idOrAlias)
	if id == "" {
		return CatalogProvider{}, false
	}
	p, ok := providerByID[id]
	return p, ok
}

// IsReservedPrefix returns true if prefix matches a built-in provider ID or alias.
func IsReservedPrefix(prefix string) bool {
	return ResolveProviderID(prefix) != ""
}

// GetModelCapabilities returns known capabilities for a provider/model pair,
// falling back to sensible defaults when a custom/unknown model is queried.
func GetModelCapabilities(provider, model string) Capabilities {
	if p, ok := GetProvider(provider); ok {
		for _, m := range p.DefaultModels {
			if strings.EqualFold(m.ID, model) {
				return m.Capabilities
			}
		}
	}
	lm := strings.ToLower(model)
	caps := Capabilities{Tools: true}
	if strings.Contains(lm, "vision") || strings.Contains(lm, "gpt-4o") || strings.Contains(lm, "gpt-4.1") ||
		strings.Contains(lm, "claude-3") || strings.Contains(lm, "claude-sonnet") || strings.Contains(lm, "claude-opus") ||
		strings.Contains(lm, "gemini") || strings.Contains(lm, "pixtral") {
		caps.Vision = true
	}
	if strings.Contains(lm, "claude") || strings.Contains(lm, "gemini") || strings.Contains(lm, "gpt-4.1") {
		caps.PDF = true
	}
	if strings.Contains(lm, "gemini-2") || strings.Contains(lm, "gpt-4o") {
		caps.AudioInput = true
	}
	if strings.Contains(lm, "gemini-2") {
		caps.VideoInput = true
	}
	if strings.Contains(lm, "reason") || strings.Contains(lm, "r1") || strings.HasPrefix(lm, "o1") ||
		strings.HasPrefix(lm, "o3") || strings.HasPrefix(lm, "o4") || strings.Contains(lm, "thinking") {
		caps.Reasoning = true
	}
	return caps
}

// GetDefaultPricing looks up default per-1M pricing for a provider/model pair.
func GetDefaultPricing(provider, model string) (storage.PriceEntry, bool) {
	if p, ok := GetProvider(provider); ok {
		for _, m := range p.DefaultModels {
			if strings.EqualFold(m.ID, model) {
				return m.Pricing, true
			}
		}
	}
	// Fallback match by bare model ID across all built-ins.
	for _, p := range builtinProviders {
		for _, m := range p.DefaultModels {
			if strings.EqualFold(m.ID, model) {
				return m.Pricing, true
			}
		}
	}
	return storage.PriceEntry{}, false
}

// DefaultPricingMap returns all built-in pricing entries keyed by "provider/model".
func DefaultPricingMap() map[string]storage.PriceEntry {
	out := make(map[string]storage.PriceEntry)
	for _, p := range builtinProviders {
		for _, m := range p.DefaultModels {
			if m.Pricing.InputPer1M > 0 || m.Pricing.OutputPer1M > 0 {
				out[p.ID+"/"+m.ID] = m.Pricing
			}
		}
	}
	return out
}

// AllDefaultModels returns the flattened built-in model catalog with disabled state applied.
func AllDefaultModels(disabled map[string][]string) []ModelEntry {
	disabledSet := map[string]struct{}{}
	for prov, list := range disabled {
		for _, m := range list {
			disabledSet[prov+"/"+m] = struct{}{}
		}
	}
	out := make([]ModelEntry, 0, 64)
	for _, p := range builtinProviders {
		for _, m := range p.DefaultModels {
			id := p.ID + "/" + m.ID
			_, isDis := disabledSet[id]
			kind := m.Kind
			if kind == "" {
				kind = "llm"
			}
			out = append(out, ModelEntry{
				ID:            id,
				Provider:      p.ID,
				Model:         m.ID,
				Name:          m.Name,
				WireFormat:    p.WireFormat,
				ContextWindow: m.ContextWindow,
				Kind:          kind,
				Disabled:      isDis,
				Capabilities:  m.Capabilities,
				Pricing:       m.Pricing,
			})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}
