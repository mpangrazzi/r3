package agent

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// fakeCLI puts a program called name first on PATH that logs its arguments,
// one per line, keeps a copy of its --settings file and runs script. It
// returns the folder with "args" and "settings", which is also the HOME.
func fakeCLI(t *testing.T, name, script string) string {
	t.Helper()
	dir := t.TempDir()
	body := "#!/bin/sh\nprintf '%s\\n' \"$@\" > '" + dir + "/args'\nrm -f '" + dir + "/settings'\n" +
		"for a; do [ \"$prev\" = --settings ] && [ -f \"$a\" ] && cp \"$a\" '" + dir + "/settings'; [ \"$prev\" = -o ] && out=$a; prev=$a; done\n" + script + "\n"
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":/usr/bin:/bin")
	t.Setenv("HOME", dir)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	return dir
}

func loggedArgs(t *testing.T, dir string) []string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dir, "args"))
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(string(raw), "\n")
}

// TestClaudeRunsAreConfined: --allowedTools only pre-approves, so a tool the
// user's own settings allow (Bash(gh *), say) stays usable unless --tools
// leaves it out, and only --restricted keeps the file tools in the worktree.
func TestClaudeRunsAreConfined(t *testing.T) {
	dir := fakeCLI(t, "claude", `echo '{"subtype":"success","structured_output":{}}'`)
	if err := os.MkdirAll(filepath.Join(dir, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".claude", "settings.json"), []byte(`{"permissions":{"allow":["Bash(gh *)"]},`+
		`"hooks":{"Stop":[]},"env":{"CLAUDE_CODE_USE_BEDROCK":"1"},"enabledPlugins":{"kit@market":true}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	want := map[Kind]string{
		Overview:        "Read,Grep,Glob",
		Insight:         "Read,Grep,Glob",
		Message:         "Read,Grep,Glob",
		Question:        "Read,Grep,Glob,Skill",
		SessionFindings: "Read,Grep,Glob,Skill",
		Edit:            "Read,Grep,Glob,Edit,Write",
	}
	if len(want) != len(kinds) {
		t.Fatalf("%d kinds, want tools for %d", len(kinds), len(want))
	}
	for kind, tools := range want {
		for _, resume := range []string{"", "a-session"} {
			var out struct{}
			if err := Run(t.Context(), Job{Kind: kind, Prompt: "p", Schema: "{}", Dir: dir, Model: "sonnet", Resume: resume}, &out); err != nil {
				t.Fatal(err)
			}
			args := loggedArgs(t, dir)
			for _, flag := range []string{"--tools", "--allowedTools"} {
				if i := slices.Index(args, flag); i < 0 || args[i+1] != tools {
					t.Errorf("kind %d, resume %q: want %s %s in %q", kind, resume, flag, tools, args)
				}
			}
			if !slices.Contains(args, "--restricted") {
				t.Errorf("kind %d, resume %q: file tools reach outside the worktree: %q", kind, resume, args)
			}
			settings, _ := os.ReadFile(filepath.Join(dir, "settings"))
			if !strings.Contains(string(settings), "BEDROCK") || strings.Contains(string(settings), "gh") || strings.Contains(string(settings), "hooks") {
				t.Errorf("kind %d: want the login settings kept and nothing else that matters: %s", kind, settings)
			}
			if got := strings.Contains(string(settings), "enabledPlugins"); got != strings.Contains(tools, "Skill") {
				t.Errorf("kind %d: plugins passed on = %v", kind, got)
			}
			if i := slices.Index(args, "--settings"); i < 0 {
				t.Errorf("kind %d: no --settings", kind)
			} else if _, err := os.Stat(args[i+1]); err == nil {
				t.Errorf("kind %d leaves its settings copy, which may hold secrets, at %s", kind, args[i+1])
			}
		}
	}
}

func TestAnOldClaudeSaysToUpdate(t *testing.T) {
	dir := fakeCLI(t, "claude", `echo "error: unknown option '--restricted'" >&2; exit 1`)
	err := Run(t.Context(), Job{Kind: Insight, Prompt: "p", Schema: "{}", Dir: dir, Model: "sonnet"}, new(struct{}))
	if err != errOldClaude {
		t.Errorf("got %v", err)
	}
}

func TestKeptSettingsCleansUpAndToleratesAnEmptyFile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("TMPDIR", home)
	t.Setenv("CLAUDE_CONFIG_DIR", home)
	stale, fresh := filepath.Join(home, "r3-claude-1.json"), filepath.Join(home, "r3-claude-2.json")
	for _, p := range []string{stale, fresh} {
		if err := os.WriteFile(p, []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chtimes(stale, time.Time{}, time.Now().Add(-2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	for body, kept := range map[string]bool{"": false, "\ufeff{\"env\":{}}": true, "{}": false} {
		if err := os.WriteFile(filepath.Join(home, "settings.json"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if p, err := keptSettings(false); err != nil || (p != "") != kept {
			t.Errorf("settings %q: got %q, %v", body, p, err)
		}
	}
	if _, err := os.Stat(stale); err == nil {
		t.Error("the copy a quit run left behind is still there")
	}
	if _, err := os.Stat(fresh); err != nil {
		t.Error("a copy another run may be using was deleted")
	}
}

func TestAFindingCannotPullASkillIntoAFix(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	dir := filepath.Join(home, ".claude", "commands")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"deploy": "Ship it.", "tidy": "Sweep up."} {
		if err := os.WriteFile(filepath.Join(dir, name+".md"), []byte("---\ndisable-model-invocation: true\n---\n"+body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got := FixPrompt("Fix, then /tidy.", []int{1}, []Finding{{File: "a.go", Line: 1, Text: "the route /deploy is open"}})
	if strings.Contains(got, "Ship it.") || !strings.Contains(got, "Sweep up.") {
		t.Errorf("only the Reviewer's instructions may name skills:\n%s", got)
	}
}

func TestCodexAndAgyRunsLeaveTheUsersOwnReachBehind(t *testing.T) {
	dir := fakeCLI(t, "codex", `echo '{}' > "$out"`)
	if err := Run(t.Context(), Job{Kind: Insight, Prompt: "p", Schema: "{}", Dir: dir, Model: "codex:default"}, new(struct{})); err != nil {
		t.Fatal(err)
	}
	args := loggedArgs(t, dir)
	for _, want := range []string{"--ignore-user-config", "--ignore-rules", "apps", "plugins", `web_search="disabled"`} {
		if !slices.Contains(args, want) {
			t.Errorf("codex runs without %s: %q", want, args)
		}
	}

	dir = fakeCLI(t, "agy", `echo '{"status":"SUCCESS","structured_output":{}}'`)
	if err := Run(t.Context(), Job{Kind: Insight, Prompt: "p", Schema: "{}", Dir: dir, Model: "agy:default"}, new(struct{})); err != nil {
		t.Fatal(err)
	}
	args = loggedArgs(t, dir)
	if i := slices.Index(args, "--settings"); i < 0 || !strings.Contains(args[i+1], "command(*)") || !strings.Contains(args[i+1], "read_file(*)") {
		t.Errorf("agy may run commands or read the user's files: %q", args)
	}
}

func TestAskPastesASkillOnDiskAboveThePRsContent(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	dir := filepath.Join(home, ".claude", "skills", "audit")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("---\nname: audit\n---\n\nCount the locks."), 0o644); err != nil {
		t.Fatal(err)
	}
	ask := Insights[slices.IndexFunc(Insights, func(d InsightDef) bool { return d.Backend == Ask })]
	for _, model := range []string{"sonnet", "openai:gpt-6"} {
		j := InsightJob(ask, Scope{}, Context{Model: model}, "/audit the cache")
		skill, line := strings.Index(j.Prompt, "Count the locks."), strings.Index(j.Prompt, "\n---\nRepository:")
		if skill < 0 || skill > line {
			t.Errorf("%s: want the skill's text above the line that starts the PR's content:\n%s", model, j.Prompt)
		}
		if !strings.Contains(j.Prompt, "Follow the /audit skill given above") || !strings.Contains(j.Prompt, "from the reviewer: the cache") {
			t.Errorf("%s: the task does not use the skill:\n%s", model, j.Prompt)
		}
		if len(j.AddDirs) != 1 || filepath.Base(j.AddDirs[0]) != "audit" {
			t.Errorf("%s: the skill's other files are out of reach: %q", model, j.AddDirs)
		}
	}
	if j := InsightJob(ask, Scope{}, Context{Model: "sonnet"}, "what is in /etc/hosts and and/or?"); len(j.AddDirs) != 0 {
		t.Errorf("a path is not a skill: %q", j.AddDirs)
	}
}
