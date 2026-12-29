package app

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/mpangrazzi/r3/internal/store"
)

func setupDoctorEnv(t *testing.T, tools map[string]string) string {
	t.Helper()
	bin := t.TempDir()
	for name, body := range tools {
		p := filepath.Join(bin, name)
		if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	home := t.TempDir()
	t.Setenv("PATH", bin)
	t.Setenv("HOME", home)
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, "cache"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))
	for _, k := range []string{"R3_PROVIDER", "R3_MODEL", "R3_API_KEY", "R3_BASE_URL", "ANTHROPIC_API_KEY", "OPENAI_API_KEY", "DEEPSEEK_API_KEY", "OPENROUTER_API_KEY"} {
		t.Setenv(k, "")
	}
	return home
}

func checkByName(t *testing.T, checks []DoctorCheck, name string) DoctorCheck {
	t.Helper()
	for _, c := range checks {
		if c.Name == name {
			return c
		}
	}
	t.Fatalf("missing check %q in %+v", name, checks)
	return DoctorCheck{}
}

func TestRunDoctorAllPass(t *testing.T) {
	setupDoctorEnv(t, map[string]string{
		"git":    "echo 'git version 2.47.1'",
		"gh":     "exit 0",
		"claude": `case "$*" in --help) echo "--restricted";; *) echo '{"loggedIn":true,"authMethod":"claude.ai"}';; esac`,
		"ruff":   "exit 0",
	})
	checks := RunDoctor(Options{})
	if !DoctorOK(checks) {
		t.Fatalf("expected DoctorOK, got %+v", checks)
	}
	if got := checkByName(t, checks, "git"); got.Status != CheckOK || got.Detail != "2.47.1" || !got.Required {
		t.Errorf("git = %+v", got)
	}
	if got := checkByName(t, checks, "gh"); got.Status != CheckOK || got.Detail != "logged in to github.com" || !got.Required {
		t.Errorf("gh = %+v", got)
	}
	if got := checkByName(t, checks, "storage"); got.Status != CheckOK || !got.Required {
		t.Errorf("storage = %+v", got)
	}
	if got := checkByName(t, checks, "llm"); got.Status != CheckOK || got.Required || !strings.Contains(got.Detail, "claude/sonnet") {
		t.Errorf("llm = %+v", got)
	}
	if got := checkByName(t, checks, "insights"); got.Status != CheckOK || got.Required || !strings.Contains(got.Detail, "ruff") {
		t.Errorf("insights = %+v", got)
	}
	for _, fn := range []func(...string) (string, error){store.Cache, store.State} {
		dir, err := fn()
		if err != nil {
			t.Fatal(err)
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		if len(entries) != 0 {
			t.Errorf("leftover temp files in %s: %v", dir, entries)
		}
	}
	plain := FormatDoctor(checks, false)
	if strings.Contains(plain, "\x1b[") || !strings.Contains(plain, "✓ git") {
		t.Errorf("unexpected plain format:\n%s", plain)
	}
	colored := FormatDoctor(checks, true)
	if !strings.Contains(colored, "\x1b[32m✓\x1b[0m") {
		t.Errorf("missing green symbol in colored format:\n%s", colored)
	}
}

func TestRunDoctorMissingGit(t *testing.T) {
	setupDoctorEnv(t, map[string]string{
		"gh":     "exit 0",
		"claude": "exit 0",
	})
	checks := RunDoctor(Options{})
	if DoctorOK(checks) {
		t.Fatalf("expected DoctorOK=false without git: %+v", checks)
	}
	wantFix := "https://git-scm.com/downloads"
	if runtime.GOOS == "darwin" {
		wantFix = "xcode-select --install"
	}
	got := checkByName(t, checks, "git")
	if got.Status != CheckFail || !got.Required || got.Fix != wantFix {
		t.Errorf("git = %+v, want fail with fix %q", got, wantFix)
	}
}

func TestRunDoctorGHLoggedOut(t *testing.T) {
	setupDoctorEnv(t, map[string]string{
		"git":    "echo 'git version 2.47.1'",
		"gh":     "exit 1",
		"claude": "exit 0",
	})
	checks := RunDoctor(Options{})
	if DoctorOK(checks) {
		t.Fatalf("expected DoctorOK=false with logged-out gh: %+v", checks)
	}
	got := checkByName(t, checks, "gh")
	if got.Status != CheckFail || !got.Required || got.Fix != "gh auth login" {
		t.Errorf("gh = %+v, want fail with gh auth login", got)
	}
}

func TestRunDoctorClaudeLogin(t *testing.T) {
	for _, tc := range []struct {
		name, claude string
		status       CheckStatus
		detail, fix  string
	}{
		{"logged in", `[ "$*" = "auth status --json" ] && echo '{"loggedIn":true}'`, CheckOK, "claude/sonnet (logged in)", ""},
		{"too old", `case "$*" in --help) echo "usage: claude [--print]";; *) echo '{"loggedIn":true}';; esac`, CheckWarn, "claude/sonnet (too old for r3)", "claude update (or run with --no-llm)"},
		{"logged out", `[ "$*" = "auth status --json" ] && echo '{"loggedIn":false}'; exit 1`, CheckWarn, "claude/sonnet (not logged in)", "claude auth login (or run with --no-llm)"},
		{"unknown", "exit 3", CheckWarn, "claude/sonnet (found; could not check login", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setupDoctorEnv(t, map[string]string{"git": "echo 'git version 2.47.1'", "gh": "exit 0", "claude": tc.claude})
			got := checkByName(t, RunDoctor(Options{}), "llm")
			if got.Status != tc.status || got.Required || !strings.HasPrefix(got.Detail, tc.detail) || got.Fix != tc.fix {
				t.Errorf("llm = %+v, want %s %q fix %q", got, tc.status, tc.detail, tc.fix)
			}
		})
	}
}

func TestRunDoctorMissingClaudeWarnsOnly(t *testing.T) {
	setupDoctorEnv(t, map[string]string{
		"git":   "echo 'git version 2.47.1'",
		"gh":    "exit 0",
		"codex": "exit 0",
	})
	checks := RunDoctor(Options{})
	if !DoctorOK(checks) {
		t.Fatalf("expected DoctorOK=true without claude: %+v", checks)
	}
	llm := checkByName(t, checks, "llm")
	if llm.Status != CheckWarn || llm.Required || !strings.Contains(llm.Detail, "codex") || !strings.Contains(llm.Fix, "--provider codex") {
		t.Errorf("llm = %+v", llm)
	}
	ins := checkByName(t, checks, "insights")
	if ins.Status != CheckWarn || ins.Required || !strings.Contains(ins.Fix, "Style, Perf, Tests, and Bench") {
		t.Errorf("insights = %+v", ins)
	}
	out := FormatDoctor(checks, false)
	if !strings.Contains(out, "! llm") || !strings.Contains(out, "  Fix: ") {
		t.Errorf("unexpected warn format:\n%s", out)
	}
}

func TestRunDoctorNoLLMAndHTTPProviders(t *testing.T) {
	setupDoctorEnv(t, map[string]string{
		"git": "echo 'git version 2.47.1'",
		"gh":  "exit 0",
	})

	if got := checkByName(t, RunDoctor(Options{NoLLM: true}), "llm"); got.Status != CheckOK || got.Detail != "disabled (--no-llm)" {
		t.Errorf("--no-llm: %+v", got)
	}

	got := checkByName(t, RunDoctor(Options{Provider: "deepseek"}), "llm")
	if got.Status != CheckWarn || !strings.Contains(got.Detail, "DEEPSEEK_API_KEY") || !strings.Contains(got.Fix, "DEEPSEEK_API_KEY") {
		t.Errorf("deepseek without key: %+v", got)
	}

	t.Setenv("DEEPSEEK_API_KEY", "sk-test-secret")
	got = checkByName(t, RunDoctor(Options{Provider: "deepseek"}), "llm")
	if got.Status != CheckOK || !strings.Contains(got.Detail, "DEEPSEEK_API_KEY") || strings.Contains(got.Detail, "sk-test-secret") {
		t.Errorf("deepseek with key: %+v", got)
	}
	t.Setenv("DEEPSEEK_API_KEY", "")

	t.Setenv("R3_API_KEY", "sk-override")
	got = checkByName(t, RunDoctor(Options{Provider: "anthropic"}), "llm")
	if got.Status != CheckOK || !strings.Contains(got.Detail, "R3_API_KEY") || strings.Contains(got.Detail, "sk-override") {
		t.Errorf("anthropic with R3_API_KEY: %+v", got)
	}
	t.Setenv("R3_API_KEY", "")

	got = checkByName(t, RunDoctor(Options{Provider: "openai-compat"}), "llm")
	if got.Status != CheckWarn || !strings.Contains(got.Detail, "R3_BASE_URL") || !strings.Contains(got.Detail, "R3_API_KEY") {
		t.Errorf("openai-compat missing env: %+v", got)
	}

	t.Setenv("R3_BASE_URL", "http://localhost:8000/v1/chat/completions")
	t.Setenv("R3_API_KEY", "sk-local")
	got = checkByName(t, RunDoctor(Options{Provider: "openai-compat"}), "llm")
	if got.Status != CheckOK || !strings.Contains(got.Detail, "R3_BASE_URL") || !strings.Contains(got.Detail, "R3_API_KEY") {
		t.Errorf("openai-compat configured: %+v", got)
	}

	got = checkByName(t, RunDoctor(Options{Provider: "ollama"}), "llm")
	if got.Status != CheckOK {
		t.Errorf("ollama: %+v", got)
	}
}

func TestRunDoctorInvalidProvider(t *testing.T) {
	setupDoctorEnv(t, map[string]string{
		"git": "echo 'git version 2.47.1'",
		"gh":  "exit 0",
	})
	checks := RunDoctor(Options{Provider: "anthropci"})
	if DoctorOK(checks) {
		t.Fatalf("expected DoctorOK=false for unknown provider: %+v", checks)
	}
	got := checkByName(t, checks, "llm")
	if got.Status != CheckFail || !got.Required || !strings.Contains(got.Detail, "anthropci") || !strings.Contains(got.Fix, "anthropic") || !strings.Contains(got.Fix, "claude") {
		t.Errorf("unknown --provider: %+v", got)
	}
	out := FormatDoctor(checks, false)
	if !strings.Contains(out, "anthropci") || !strings.Contains(out, "openai-compat") {
		t.Errorf("unexpected doctor output:\n%s", out)
	}

	checks = RunDoctor(Options{Model: "anthropci:sonnet"})
	if DoctorOK(checks) {
		t.Fatalf("expected DoctorOK=false for unknown model prefix: %+v", checks)
	}
	if got = checkByName(t, checks, "llm"); got.Status != CheckFail || !got.Required || !strings.Contains(got.Detail, "anthropci") {
		t.Errorf("unknown --model prefix: %+v", got)
	}

	checks = RunDoctor(Options{Provider: "ollama", Model: "qwen2.5-coder:14b"})
	if !DoctorOK(checks) {
		t.Fatalf("valid ollama model tag failed doctor: %+v", checks)
	}

	checks = RunDoctor(Options{Provider: "anthropci", Model: "deepseek:deepseek-chat"})
	if !DoctorOK(checks) {
		t.Fatalf("known model prefix should ignore invalid --provider: %+v", checks)
	}
	if got = checkByName(t, checks, "llm"); !strings.Contains(got.Detail, "deepseek/deepseek-chat") {
		t.Errorf("llm = %+v, want deepseek/deepseek-chat", got)
	}
}
