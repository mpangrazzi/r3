package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/mpangrazzi/r3/internal/apptest"
	"github.com/mpangrazzi/r3/internal/tui"
)

func TestNewer(t *testing.T) {
	for _, tc := range []struct {
		latest, current string
		want            bool
	}{
		{"v0.3.1", "v0.3.0", true},
		{"v0.10.0", "v0.9.9", true},
		{"v1.0.0", "v0.99.0", true},
		{"v0.3.0", "v0.3.0", false},
		{"v0.2.9", "v0.3.0", false},
		{"v0.4.0", "(devel)", false},
		{"v0.4.0", "v0.3.1-0.20261215140000-5808c3f0d1b1+dirty", false},
		{"", "v0.3.0", false},
		{"v1.-2.3", "v0.4.0", false},
		{"v1.2.+3", "v0.4.0", false},
	} {
		if got := newer(tc.latest, tc.current); got != tc.want {
			t.Errorf("newer(%q, %q) = %v, want %v", tc.latest, tc.current, got, tc.want)
		}
	}
}

func TestUpdateNoticeStaysInHeader(t *testing.T) {
	h := apptest.New(t, apptest.PR{Number: 7, Base: map[string]string{"a.go": "package a\n"}, Head: map[string]string{"a.go": "package a\nfunc A() {}\n"}})
	m, err := tui.Open(h.Clone, "7", tui.Options{NoLLM: true})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 25})
	m.Update(tui.UpdateAvailable("v0.4.1"))
	m.Update(tea.KeyPressMsg{Code: 'j', Text: "j"})
	header, _, _ := strings.Cut(ansi.Strip(m.View().Content), "\n")
	if !strings.Contains(header, "v0.4.1") {
		t.Errorf("missing update in %q", header)
	}
}

func setupMainDoctorEnv(t *testing.T, tools map[string]string) {
	t.Helper()
	bin := t.TempDir()
	for name, body := range tools {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	home := t.TempDir()
	t.Setenv("PATH", bin)
	t.Setenv("HOME", home)
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, "cache"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))
	for _, k := range []string{"R3_PROVIDER", "R3_MODEL", "R3_API_KEY", "R3_BASE_URL", "DEEPSEEK_API_KEY"} {
		t.Setenv(k, "")
	}
	t.Chdir(t.TempDir())
}

func TestRunDoctorCommand(t *testing.T) {
	t.Run("passes without git clone or claude", func(t *testing.T) {
		setupMainDoctorEnv(t, map[string]string{
			"git": "echo 'git version 2.47.1'",
			"gh":  "exit 0",
		})
		var out, errBuf bytes.Buffer
		if code := run([]string{"doctor"}, &out, &errBuf, false); code != 0 {
			t.Fatalf("exit = %d, want 0\nstdout:\n%s\nstderr:\n%s", code, out.String(), errBuf.String())
		}
		if !strings.Contains(out.String(), "! llm") {
			t.Errorf("expected llm warning in output:\n%s", out.String())
		}
	})

	t.Run("fails when git missing", func(t *testing.T) {
		setupMainDoctorEnv(t, map[string]string{"gh": "exit 0"})
		var out, errBuf bytes.Buffer
		if code := run([]string{"doctor"}, &out, &errBuf, false); code != 1 {
			t.Fatalf("exit = %d, want 1\nstdout:\n%s", code, out.String())
		}
		if !strings.Contains(out.String(), "✗ git") || !strings.Contains(out.String(), "Fix:") {
			t.Errorf("expected git failure and fix:\n%s", out.String())
		}
	})

	t.Run("fails when gh logged out", func(t *testing.T) {
		setupMainDoctorEnv(t, map[string]string{
			"git": "echo 'git version 2.47.1'",
			"gh":  "exit 1",
		})
		var out, errBuf bytes.Buffer
		if code := run([]string{"doctor"}, &out, &errBuf, false); code != 1 {
			t.Fatalf("exit = %d, want 1\nstdout:\n%s", code, out.String())
		}
		if !strings.Contains(out.String(), "gh auth login") {
			t.Errorf("expected gh auth login fix:\n%s", out.String())
		}
	})

	t.Run("accepts flags after doctor", func(t *testing.T) {
		setupMainDoctorEnv(t, map[string]string{
			"git": "echo 'git version 2.47.1'",
			"gh":  "exit 0",
		})
		var out, errBuf bytes.Buffer
		if code := run([]string{"doctor", "--provider", "deepseek"}, &out, &errBuf, false); code != 0 {
			t.Fatalf("exit = %d, want 0\nstdout:\n%s\nstderr:\n%s", code, out.String(), errBuf.String())
		}
		if !strings.Contains(out.String(), "DEEPSEEK_API_KEY") {
			t.Errorf("expected DEEPSEEK_API_KEY hint:\n%s", out.String())
		}
	})

	for _, args := range [][]string{{"--version"}, {"version"}, {"serve", "--version"}, {"serve", "123", "--version"}} {
		t.Run(strings.Join(args, " ")+" prints the version", func(t *testing.T) {
			var out, errBuf bytes.Buffer
			if code := run(args, &out, &errBuf, false); code != 0 {
				t.Fatalf("exit = %d, want 0\nstderr:\n%s", code, errBuf.String())
			}
			if v := strings.TrimSpace(out.String()); !strings.HasPrefix(v, "r3 ") || len(v) <= len("r3 ") {
				t.Errorf("stdout = %q, want r3 and a version", out.String())
			}
		})
	}

	t.Run("help mentions r3 doctor and r3 serve", func(t *testing.T) {
		var out, errBuf bytes.Buffer
		if code := run([]string{"--help"}, &out, &errBuf, false); code != 0 {
			t.Fatalf("exit = %d, want 0", code)
		}
		if !strings.Contains(errBuf.String(), "usage: r3") || !strings.Contains(errBuf.String(), "r3 doctor") || !strings.Contains(errBuf.String(), "r3 serve") {
			t.Errorf("unexpected usage:\n%s", errBuf.String())
		}
	})
}

func TestRunLearnCommand(t *testing.T) {
	in, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	w.WriteString("y\ny\n")
	w.Close()
	for _, tc := range []struct {
		args []string
		code int
		want string
	}{
		{nil, 1, "run it in a terminal"},
		{[]string{"--forget"}, 1, "run it in a terminal"},
		{[]string{"--forget", "--repo", "acme/widgets"}, 2, "usage: r3 learn"},
		{[]string{"acme/widgets"}, 2, "usage: r3 learn"},
		{[]string{"--yes"}, 2, "usage: r3 learn"},
		{[]string{"--help"}, 0, "-forget"},
	} {
		var out, errBuf bytes.Buffer
		if code := runLearn(tc.args, in, true, &out, &errBuf); code != tc.code || !strings.Contains(errBuf.String(), tc.want) || out.Len() > 0 {
			t.Errorf("r3 learn %q: exit %d, want %d\n%s%s", tc.args, code, tc.code, out.String(), errBuf.String())
		}
	}
}

func TestRunServeCommand(t *testing.T) {
	t.Run("help shows serve flags", func(t *testing.T) {
		var out, errBuf bytes.Buffer
		if code := run([]string{"serve", "--help"}, &out, &errBuf, false); code != 0 {
			t.Fatalf("exit = %d, want 0", code)
		}
		if !strings.Contains(errBuf.String(), "usage: r3 serve") || !strings.Contains(errBuf.String(), "-addr") || !strings.Contains(errBuf.String(), "-no-open") {
			t.Errorf("unexpected serve usage:\n%s", errBuf.String())
		}
	})

	t.Run("rejects non-loopback addr", func(t *testing.T) {
		var out, errBuf bytes.Buffer
		if code := run([]string{"serve", "--addr", "0.0.0.0:9999"}, &out, &errBuf, false); code != 2 {
			t.Fatalf("exit = %d, want 2\nstderr:\n%s", code, errBuf.String())
		}
		if !strings.Contains(errBuf.String(), "non-loopback") {
			t.Errorf("expected non-loopback error, got:\n%s", errBuf.String())
		}
	})

	t.Run("flags before serve are accepted", func(t *testing.T) {
		var out, errBuf bytes.Buffer
		if code := run([]string{"--no-open", "--provider", "deepseek", "serve", "--addr", "0.0.0.0:9999"}, &out, &errBuf, false); code != 2 {
			t.Fatalf("exit = %d, want 2\nstderr:\n%s", code, errBuf.String())
		}
		if !strings.Contains(errBuf.String(), "non-loopback") {
			t.Errorf("expected non-loopback error, got:\n%s", errBuf.String())
		}
	})

	t.Run("model value named serve does not trigger serve subcommand", func(t *testing.T) {
		if _, ok := extractServeArgs([]string{"--model", "serve", "123"}); ok {
			t.Fatal("extractServeArgs misclassified --model value as serve subcommand")
		}
	})

	t.Run("double dash before positional prevents parsing trailing --help as flag", func(t *testing.T) {
		var out, errBuf bytes.Buffer
		if code := run([]string{"serve", "--", "7", "--help"}, &out, &errBuf, false); code != 2 {
			t.Fatalf("exit = %d, want 2\nstderr:\n%s", code, errBuf.String())
		}
	})

	t.Run("serve-only flag routes to serve usage", func(t *testing.T) {
		var out, errBuf bytes.Buffer
		if code := run([]string{"--addr", "serve"}, &out, &errBuf, false); code != 2 {
			t.Fatalf("exit = %d, want 2\nstderr:\n%s", code, errBuf.String())
		}
		if !strings.Contains(errBuf.String(), "r3 serve") {
			t.Errorf("expected r3 serve error/usage, got:\n%s", errBuf.String())
		}
	})

	t.Run("bare dash is treated as positional", func(t *testing.T) {
		if _, ok := extractServeArgs([]string{"-", "serve"}); ok {
			t.Fatal("extractServeArgs treated bare - as flag instead of positional")
		}
	})
}

func TestLearnWrapsBetweenWords(t *testing.T) {
	var b strings.Builder
	fmt.Fprint(wrapWriter{&b, 25}, "  + When a call can fail, ask who notices.\nshort\n")
	fmt.Fprint(wrapWriter{&b, 25}, "  /home/me/Application Support/r3-my-review/SKILL.md\nask about r3-my-review-skills\n")
	if want := "  + When a call can fail,\n    ask who notices.\nshort\n  /home/me/Application Support/r3-my-review/SKILL.md\nask about\nr3-my-review-skills\n"; b.String() != want {
		t.Errorf("got %q", b.String())
	}
}
