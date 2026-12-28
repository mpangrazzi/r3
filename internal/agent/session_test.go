package agent

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestLoggedInStopsClaudeAndWhatItStartedWhenItRunsTooLong(t *testing.T) {
	bin := t.TempDir()
	pidFile := filepath.Join(bin, "sleep.pid")
	if err := os.WriteFile(filepath.Join(bin, "claude"), []byte("#!/bin/sh\nsleep 30 &\necho $! > "+pidFile+"\nwait\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()

	if _, err := LoggedIn(ctx); err == nil {
		t.Fatal("want an error when claude does not answer in time")
	}

	b, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { syscall.Kill(pid, syscall.SIGKILL) })
	for deadline := time.Now().Add(2 * time.Second); syscall.Kill(pid, 0) == nil; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("claude's child %d still runs after LoggedIn gave up", pid)
		}
	}
}

func TestExpandSkillsInlinesOnlyUserOnlySkills(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	skill := func(name, front, body string) {
		dir := filepath.Join(home, ".claude", "skills", name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("---\nname: "+name+"\n"+front+"---\n\n"+body+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	skill("bro", "disable-model-invocation: true\n", "Speak plainly.")
	skill("tdd", "description: x\n", "Red, green.")

	got := ExpandSkills("Follow /bro and /bro again, then /tdd, then /ponytail:ponytail and /missing in /usr/bin.")
	if strings.Count(got, "Speak plainly.") != 1 || !strings.Contains(got, "# The /bro skill") {
		t.Errorf("the user-only /bro skill is not inlined once:\n%s", got)
	}
	if strings.Contains(got, "Red, green.") {
		t.Errorf("a skill the Skill tool can run was inlined:\n%s", got)
	}
	if !strings.HasPrefix(got, "Follow /bro and /bro again") {
		t.Errorf("the original text is not kept first:\n%s", got)
	}
}

func TestExpandSkillsInlinesUserOnlyPluginSkillsFromTheInstalledVersion(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	cache := filepath.Join(home, ".claude", "plugins", "cache", "market", "kit")
	write := func(path, text string) {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	userOnly := "---\nname: retro\ndisable-model-invocation: true\n---\n\n"
	write(filepath.Join(cache, "1.0", "skills", "engineering", "retro", "SKILL.md"), userOnly+"Old retro.")
	write(filepath.Join(cache, "2.0", "skills", "engineering", "retro", "SKILL.md"), userOnly+"Look back.")
	write(filepath.Join(cache, "2.0", "skills", "tdd", "SKILL.md"), "---\nname: tdd\n---\n\nRed, green.")
	write(filepath.Join(home, ".claude", "plugins", "installed_plugins.json"),
		`{"version":2,"plugins":{"kit@market":[{"scope":"user","installPath":"`+filepath.Join(cache, "2.0")+`"}]}}`)

	got := ExpandSkills("Then /kit:retro, and /kit:tdd, and /other:retro.")
	if !strings.Contains(got, "# The /kit:retro skill") || !strings.Contains(got, "Look back.") {
		t.Errorf("the user-only plugin skill of the installed version is not inlined:\n%s", got)
	}
	if strings.Contains(got, "Old retro.") || strings.Contains(got, "Red, green.") || strings.Count(got, "# The /") != 1 {
		t.Errorf("inlined a stale version, a model-invocable skill or an unknown plugin:\n%s", got)
	}
	if l := InlinedSkills("Then /kit:retro, and /kit:tdd."); len(l) != 1 || l[0] != "/kit:retro" {
		t.Errorf("InlinedSkills = %q, want only /kit:retro", l)
	}
}

func TestProgressFollowsTheSessionsTaskListAndLastStep(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	s := Session{SessionID: "11111111-2222-4333-8444-555555555555"}
	if p := s.Progress(); p.Total != 0 || p.Now != "" {
		t.Errorf("no transcript yet, want no progress: %+v", p)
	}
	dir := filepath.Join(home, ".claude", "projects", "-some-worktree")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	use := func(name, input string) string {
		return `{"type":"assistant","message":{"content":[{"type":"tool_use","name":"` + name + `","input":` + input + `}]}}`
	}
	lines := []string{
		`{"type":"user","message":{"content":"review"}}`,
		use("TaskCreate", `{"subject":"Code review","activeForm":"Reviewing code"}`),
		use("TaskCreate", `{"subject":"Security","activeForm":"Checking security"}`),
		use("TaskCreate", `{"subject":"Scratch","activeForm":"Scratching"}`),
		`{"type":"api-request-blob","message":{"content":[{"type":"tool_use","name":"TaskUpdate","input":{"taskId":"2","status":"completed"}}]}}`,
		use("TaskUpdate", `{"taskId":"1","status":"completed"}`),
		use("TaskUpdate", `{"taskId":"3","status":"deleted"}`),
		use("TaskUpdate", `{"taskId":"2","status":"in_progress"}`),
		use("Bash", `{"command":"go test ./...","description":"Run the tests"}`),
	}
	path := filepath.Join(dir, s.SessionID+".jsonl")
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	p := s.Progress()
	if p.Done != 1 || p.Total != 2 || p.Now != "Checking security" || p.Last != "Run the tests" {
		t.Errorf("progress = %+v, want 1/2, now Checking security, last Run the tests", p)
	}
	if len(p.Tasks) != 2 || p.Tasks[0].Subject != "Code review" || p.Tasks[1].Status != "in_progress" {
		t.Errorf("tasks = %+v", p.Tasks)
	}

	// An older harness keeps the list with TodoWrite.
	if err := os.WriteFile(path, []byte(use("TodoWrite", `{"todos":[{"content":"Review","status":"completed","activeForm":"Reviewing"},{"content":"Fix","status":"pending","activeForm":"Fixing"}]}`)+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if p := s.Progress(); p.Done != 1 || p.Total != 2 || p.Now != "" {
		t.Errorf("TodoWrite progress = %+v, want 1/2 and nothing in progress", p)
	}
}

func TestProgressIncrementalAppendPartialLineAndReplace(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	s := Session{SessionID: "aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee"}
	dir := filepath.Join(home, ".claude", "projects", "-inc-worktree")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	use := func(name, input string) string {
		return `{"type":"assistant","message":{"content":[{"type":"tool_use","name":"` + name + `","input":` + input + `}]}}`
	}
	path := filepath.Join(dir, s.SessionID+".jsonl")
	writeAppend := func(data string) {
		t.Helper()
		f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.WriteString(data); err != nil {
			f.Close()
			t.Fatal(err)
		}
		f.Close()
	}

	writeAppend(use("TaskCreate", `{"subject":"One","activeForm":"Doing one"}`) + "\n")
	if p := s.Progress(); p.Total != 1 || p.Done != 0 {
		t.Fatalf("after create: %+v", p)
	}

	full := use("TaskUpdate", `{"taskId":"1","status":"completed"}`) + "\n"
	writeAppend(full[:20])
	if p := s.Progress(); p.Total != 1 || p.Done != 0 {
		t.Fatalf("with partial line: %+v", p)
	}
	writeAppend(full[20:])
	if p := s.Progress(); p.Total != 1 || p.Done != 1 {
		t.Fatalf("after completing partial line: %+v", p)
	}

	tmp := path + ".new"
	replacement := use("TaskCreate", `{"subject":"Fresh A","activeForm":"A"}`) + "\n" +
		use("TaskCreate", `{"subject":"Fresh B","activeForm":"B"}`) + "\n" +
		use("TaskCreate", `{"subject":"Fresh C","activeForm":"C"}`) + "\n"
	if err := os.WriteFile(tmp, []byte(replacement), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmp, path); err != nil {
		t.Fatal(err)
	}
	if p := s.Progress(); p.Total != 3 || p.Done != 0 || p.Tasks[0].Subject != "Fresh A" {
		t.Fatalf("after inode replace: %+v", p)
	}
}
