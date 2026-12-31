package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestResolveAndSplitProviderModel(t *testing.T) {
	t.Setenv("R3_PROVIDER", "")
	t.Setenv("R3_MODEL", "")

	if got := ResolveModel("", ""); got != "sonnet" {
		t.Errorf("default: got %q, want sonnet", got)
	}
	if got := ResolveModel("deepseek", ""); got != "deepseek:deepseek-chat" {
		t.Errorf("deepseek default: got %q", got)
	}
	if got := ResolveModel("", "openai:gpt-4o-mini"); got != "openai:gpt-4o-mini" {
		t.Errorf("prefix override: got %q", got)
	}
	p, m := SplitProviderModel("deepseek:deepseek-reasoner")
	if p != "deepseek" || m != "deepseek-reasoner" {
		t.Errorf("split got (%q, %q)", p, m)
	}
}

func TestRunOpenAICompatProviderParsesStructuredJSON(t *testing.T) {
	orig := httpClient
	defer func() { httpClient = orig }()
	httpClient = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.Header.Get("Authorization") != "Bearer test-key" {
			t.Errorf("missing auth header: %q", r.Header.Get("Authorization"))
		}
		if r.URL.String() != "https://api.deepseek.com/v1/chat/completions" {
			t.Errorf("unexpected url: %q", r.URL.String())
		}
		b, _ := json.Marshal(map[string]any{
			"choices": []map[string]any{
				{"message": map[string]string{
					"content": "```json\n{\"goal\":\"Ship multi-LLM support\",\"themes\":[]}\n```",
				}},
			},
		})
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(b)), Header: http.Header{}}, nil
	})}

	t.Setenv("R3_BASE_URL", "")
	t.Setenv("DEEPSEEK_API_KEY", "test-key")

	var out OverviewResult
	err := Run(context.Background(), Job{
		Kind:   Overview,
		Prompt: "Summarize PR",
		Schema: `{"type":"object"}`,
		Model:  "deepseek:deepseek-chat",
	}, &out)
	if err != nil {
		t.Fatalf("Run failed: %v", err)
	}
	if out.Goal != "Ship multi-LLM support" {
		t.Errorf("unexpected goal: %q", out.Goal)
	}
}

func TestRunAnthropicProviderParsesStructuredJSON(t *testing.T) {
	orig := httpClient
	defer func() { httpClient = orig }()
	httpClient = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.Header.Get("x-api-key") != "ant-key" {
			t.Errorf("missing x-api-key: %q", r.Header.Get("x-api-key"))
		}
		if r.URL.String() != "https://api.anthropic.com/v1/messages" {
			t.Errorf("unexpected url: %q", r.URL.String())
		}
		b, _ := json.Marshal(map[string]any{
			"content": []map[string]string{
				{"type": "text", "text": `{"goal":"Anthropic direct works","themes":[]}`},
			},
		})
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(b)), Header: http.Header{}}, nil
	})}

	t.Setenv("R3_BASE_URL", "")
	t.Setenv("ANTHROPIC_API_KEY", "ant-key")

	var out OverviewResult
	err := Run(context.Background(), Job{
		Kind:   Overview,
		Prompt: "Summarize PR",
		Schema: `{"type":"object"}`,
		Model:  "anthropic:claude-sonnet-4-5-20250929",
	}, &out)
	if err != nil {
		t.Fatalf("Run failed: %v", err)
	}
	if out.Goal != "Anthropic direct works" {
		t.Errorf("unexpected goal: %q", out.Goal)
	}
}

func TestAProvidersErrorNamesThatProvider(t *testing.T) {
	t.Setenv("DEEPSEEK_API_KEY", "")
	t.Setenv("R3_API_KEY", "")
	var out OverviewResult
	err := Run(context.Background(), Job{Kind: Overview, Prompt: "p", Schema: "{}", Model: "deepseek:deepseek-chat"}, &out)
	if err == nil || !strings.HasPrefix(err.Error(), "deepseek: auth: ") {
		t.Errorf("err = %v, want it to begin with deepseek", err)
	}
}
