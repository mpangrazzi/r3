package agent

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

// ProviderSpec describes a supported LLM provider.
type ProviderSpec struct {
	Name         string
	DefaultModel string
	BaseURL      string
	EnvKey       string // environment variable holding the API key ("" for local/CLI)
	Wire         string // "claude-cli" | "codex-cli" | "agy-cli" | "anthropic" | "openai"
	// Repo means the provider reads the PR worktree, so it can run the
	// Insights that need the repository, and make Edits.
	Repo   bool
	Effort bool // takes --effort
}

// Providers is the registry of supported LLM backends.
var Providers = []ProviderSpec{
	{Name: "claude", DefaultModel: "sonnet", Wire: "claude-cli", Repo: true, Effort: true},
	{Name: "codex", DefaultModel: "default", Wire: "codex-cli", Repo: true, Effort: true},
	{Name: "agy", DefaultModel: "default", Wire: "agy-cli", Effort: true},
	{Name: "anthropic", DefaultModel: "claude-sonnet-4-5-20250929", BaseURL: "https://api.anthropic.com/v1/messages", EnvKey: "ANTHROPIC_API_KEY", Wire: "anthropic"},
	{Name: "openai", DefaultModel: "gpt-4o", BaseURL: "https://api.openai.com/v1/chat/completions", EnvKey: "OPENAI_API_KEY", Wire: "openai"},
	{Name: "deepseek", DefaultModel: "deepseek-chat", BaseURL: "https://api.deepseek.com/v1/chat/completions", EnvKey: "DEEPSEEK_API_KEY", Wire: "openai"},
	{Name: "openrouter", DefaultModel: "anthropic/claude-sonnet-4.5", BaseURL: "https://openrouter.ai/api/v1/chat/completions", EnvKey: "OPENROUTER_API_KEY", Wire: "openai"},
	{Name: "ollama", DefaultModel: "qwen2.5-coder:14b", BaseURL: "http://localhost:11434/v1/chat/completions", Wire: "openai"},
	{Name: "openai-compat", DefaultModel: "default", EnvKey: "R3_API_KEY", Wire: "openai"},
}

func lookupProvider(name string) (ProviderSpec, bool) {
	name = strings.ToLower(strings.TrimSpace(name))
	for _, p := range Providers {
		if p.Name == name {
			return p, true
		}
	}
	return ProviderSpec{}, false
}

// ResolveModel combines --provider / $R3_PROVIDER and --model / $R3_MODEL into
// a canonical "<provider>:<model>" string (or plain "<model>" for claude).
func ResolveModel(providerFlag, modelFlag string) string {
	rawModel := cmp.Or(modelFlag, os.Getenv("R3_MODEL"))
	if p, m, ok := strings.Cut(rawModel, ":"); ok {
		if spec, known := lookupProvider(p); known {
			if m == "" {
				m = spec.DefaultModel
			}
			if spec.Name == "claude" {
				return m
			}
			return spec.Name + ":" + m
		}
	}
	prov := strings.ToLower(strings.TrimSpace(cmp.Or(providerFlag, os.Getenv("R3_PROVIDER"), "claude")))
	spec, known := lookupProvider(prov)
	if !known {
		spec = Providers[0]
	}
	m := cmp.Or(rawModel, spec.DefaultModel)
	if spec.Name == "claude" {
		return m
	}
	return spec.Name + ":" + m
}

// Provider is the spec of modelSpec's provider.
func Provider(modelSpec string) ProviderSpec {
	p, _ := SplitProviderModel(modelSpec)
	spec, _ := lookupProvider(p)
	return spec
}

// SplitProviderModel splits a canonical model string into provider and model.
func SplitProviderModel(spec string) (provider, model string) {
	if p, m, ok := strings.Cut(spec, ":"); ok {
		if ps, known := lookupProvider(p); known {
			return ps.Name, cmp.Or(m, ps.DefaultModel)
		}
	}
	return "claude", cmp.Or(spec, "sonnet")
}

// ProviderLabel returns a human-readable label like "deepseek/deepseek-chat" or "claude/sonnet".
func ProviderLabel(modelSpec string) string {
	p, m := SplitProviderModel(modelSpec)
	return p + "/" + m
}

// A local model on a CPU needs minutes for a PR.
var httpClient = &http.Client{Timeout: 10 * time.Minute}

func runHTTPProvider(ctx context.Context, spec ProviderSpec, model string, j Job, out any) error {
	if j.Kind == Edit {
		return &Error{Subtype: "unsupported", Detail: fmt.Sprintf("provider %q supports Overview, Insights, and Commit Messages; file Edits require --provider claude or codex", spec.Name)}
	}
	baseURL := cmp.Or(os.Getenv("R3_BASE_URL"), spec.BaseURL)
	if baseURL == "" {
		return &Error{Subtype: "config", Detail: fmt.Sprintf("provider %q requires R3_BASE_URL to be set", spec.Name)}
	}
	apiKey := os.Getenv("R3_API_KEY")
	if apiKey == "" && spec.EnvKey != "" {
		apiKey = os.Getenv(spec.EnvKey)
	}
	if apiKey == "" && spec.EnvKey != "" {
		return &Error{Subtype: "auth", Detail: fmt.Sprintf("missing %s for provider %s", spec.EnvKey, spec.Name)}
	}

	systemPrompt := "You are a precise code review assistant. Return ONLY a valid JSON object matching this exact JSON Schema (no markdown fences, no commentary):\n" + j.Schema
	var rawText string
	var err error
	switch spec.Wire {
	case "anthropic":
		rawText, err = callAnthropic(ctx, baseURL, apiKey, model, systemPrompt, j.Prompt)
	default:
		rawText, err = callOpenAICompat(ctx, baseURL, apiKey, model, systemPrompt, j.Prompt)
	}
	if err != nil {
		return err
	}
	cleaned := extractJSON(rawText)
	if err := json.Unmarshal([]byte(cleaned), out); err != nil {
		return &Error{Subtype: "invalid_output", Detail: err.Error()}
	}
	return nil
}

func postJSON(ctx context.Context, url string, headers map[string]string, payload any) ([]byte, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, &Error{Subtype: "network", Detail: firstLine(err.Error()), Err: err}
	}
	defer resp.Body.Close()
	const maxResponseBytes = 4 << 20
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, &Error{Subtype: "network", Detail: firstLine(err.Error()), Err: err}
	}
	if len(data) > maxResponseBytes {
		return nil, &Error{Subtype: "response_too_large", Detail: "provider response exceeded 4 MiB"}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, &Error{Subtype: fmt.Sprintf("http_%d", resp.StatusCode), Detail: firstLine(string(data))}
	}
	return data, nil
}

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

func callAnthropic(ctx context.Context, url, apiKey, model, system, prompt string) (string, error) {
	payload := struct {
		Model     string        `json:"model"`
		MaxTokens int           `json:"max_tokens"`
		System    string        `json:"system"`
		Messages  []chatMessage `json:"messages"`
	}{
		Model:     model,
		MaxTokens: 8192,
		System:    system,
		Messages:  []chatMessage{{Role: "user", Content: prompt}},
	}
	data, err := postJSON(ctx, url, map[string]string{
		"x-api-key":         apiKey,
		"anthropic-version": "2023-06-01",
	}, payload)
	if err != nil {
		return "", err
	}
	var parsed struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		StopReason string `json:"stop_reason"`
	}
	if err := json.Unmarshal(data, &parsed); err != nil {
		return "", &Error{Subtype: "invalid_response", Detail: err.Error(), Err: err}
	}
	var sb strings.Builder
	for _, block := range parsed.Content {
		if block.Type == "text" {
			sb.WriteString(block.Text)
		}
	}
	if parsed.StopReason == "max_tokens" {
		return "", &Error{Subtype: "truncated", Detail: "the answer outgrew max_tokens"}
	}
	if sb.Len() == 0 {
		return "", &Error{Subtype: "empty_response"}
	}
	return sb.String(), nil
}

func callOpenAICompat(ctx context.Context, url, apiKey, model, system, prompt string) (string, error) {
	payload := struct {
		Model          string        `json:"model"`
		Messages       []chatMessage `json:"messages"`
		ResponseFormat struct {
			Type string `json:"type"`
		} `json:"response_format"`
	}{
		Model: model,
		Messages: []chatMessage{
			{Role: "system", Content: system},
			{Role: "user", Content: prompt},
		},
	}
	payload.ResponseFormat.Type = "json_object"
	var headers map[string]string
	if apiKey != "" {
		headers = map[string]string{"Authorization": "Bearer " + apiKey}
	}
	data, err := postJSON(ctx, url, headers, payload)
	if err != nil {
		return "", err
	}
	var parsed struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(data, &parsed); err != nil {
		return "", &Error{Subtype: "invalid_response", Detail: err.Error(), Err: err}
	}
	if len(parsed.Choices) > 0 && parsed.Choices[0].FinishReason == "length" {
		return "", &Error{Subtype: "truncated", Detail: "the answer outgrew the model's output limit"}
	}
	if len(parsed.Choices) == 0 || strings.TrimSpace(parsed.Choices[0].Message.Content) == "" {
		return "", &Error{Subtype: "empty_response"}
	}
	return parsed.Choices[0].Message.Content, nil
}

// extractJSON strips optional ```json fences and isolates the JSON object.
func extractJSON(s string) string {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "```") {
		if _, rest, ok := strings.Cut(s, "\n"); ok {
			s = rest
		}
		if i := strings.LastIndex(s, "```"); i >= 0 {
			s = s[:i]
		}
		s = strings.TrimSpace(s)
	}
	if i := strings.IndexByte(s, '{'); i >= 0 {
		if j := strings.LastIndexByte(s, '}'); j > i {
			return s[i : j+1]
		}
	}
	return s
}
