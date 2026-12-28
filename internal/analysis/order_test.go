package analysis_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/mpangrazzi/r3/internal/analysis"
)

func TestOrderIsAPIThenLogicThenTestsThenDocsThenNoise(t *testing.T) {
	r := analyze(t,
		map[string]string{
			"lib/api.go":     "package lib\n\nfunc Run(a int) int {\n\treturn a\n}\n",
			"lib/in.go":      "package lib\n\nfunc run(a int) int {\n\treturn a\n}\n",
			"lib/in_test.go": "package lib\n\nfunc TestX() {}\n",
			"docs/a.md":      "a\n",
			"go.sum":         "x v1 h1:a\n",
		},
		map[string]string{
			"lib/api.go":     "package lib\n\nfunc Run(a, b int) int {\n\treturn a\n}\n",
			"lib/in.go":      "package lib\n\nfunc run(a int) int {\n\treturn a + 1\n\t// more\n\t// lines\n}\n",
			"lib/in_test.go": "package lib\n\nfunc TestX() { _ = 1 }\n",
			"docs/a.md":      "b\n",
			"go.sum":         "x v1 h1:a\nx v2 h1:b\n",
		})
	var got []string
	for _, th := range r.Themes {
		for _, id := range th.ChangeIDs {
			got = append(got, r.Changes[id].File)
		}
	}
	want := "lib/api.go lib/in.go lib/in_test.go docs/a.md go.sum"
	if strings.Join(got, " ") != want {
		t.Errorf("order:\n got %v\nwant %s", got, want)
	}
}

func TestGroupSimilarThemesMergesMultipleTestAreas(t *testing.T) {
	r := analyze(t,
		map[string]string{
			"core/engine.go":       "package core\n\nfunc Run() int { return 1 }\n",
			"tests/unit/a_test.go": "package unit\n\nfunc TestA() {}\n",
			"tests/e2e/b_test.go":  "package e2e\n\nfunc TestB() {}\n",
		},
		map[string]string{
			"core/engine.go":       "package core\n\nfunc Run() int { return 2 }\n",
			"tests/unit/a_test.go": "package unit\n\nfunc TestA() { _ = 1 }\n",
			"tests/e2e/b_test.go":  "package e2e\n\nfunc TestB() { _ = 2 }\n",
		})

	var titles []string
	for _, th := range r.Themes {
		titles = append(titles, th.Title)
	}
	want := "core Tests"
	if got := strings.Join(titles, " "); got != want {
		t.Fatalf("themes = %q, want %q", got, want)
	}
	if len(r.Themes[1].ChangeIDs) != 2 {
		t.Errorf("Tests theme has %d changes, want 2", len(r.Themes[1].ChangeIDs))
	}
}

func TestBodyEditOfExportedFuncIsLogicAndPerLanguageExports(t *testing.T) {
	for _, tc := range []struct {
		file, base, head string
		public           bool
	}{
		{"a.go", "package a\n\nfunc F() int {\n\treturn 1\n}\n", "package a\n\nfunc F() int {\n\treturn 2\n}\n", false},
		{"a.go", "package a\n\nfunc F() int {\n\treturn 1\n}\n", "package a\n\nfunc F() int64 {\n\treturn 1\n}\n", true},
		{"a.go", "package a\n\nfunc f() int {\n\treturn 1\n}\n", "package a\n\nfunc f() int64 {\n\treturn 1\n}\n", false},
		{"a.py", "def f(a):\n    return 1\n", "def f(a, b):\n    return 1\n", true},
		{"a.py", "def _f(a):\n    return 1\n", "def _f(a, b):\n    return 1\n", false},
		{"a.ts", "export function f(a: number) {\n  return 1;\n}\n", "export function f(a: string) {\n  return 1;\n}\n", true},
		{"a.ts", "function f(a: number) {\n  return 1;\n}\n", "function f(a: string) {\n  return 1;\n}\n", false},
	} {
		r := analyze(t, map[string]string{tc.file: tc.base}, map[string]string{tc.file: tc.head})
		for _, c := range r.Changes {
			if c.Public != tc.public {
				t.Errorf("%s %q: Public=%v, want %v", tc.file, tc.head, c.Public, tc.public)
			}
		}
	}
}

func TestRiskByPathAndSymbolButNotOrder(t *testing.T) {
	r := analyze(t,
		map[string]string{
			"lib/auth/login.go": "package auth\n\nfunc a() {}\n",
			"lib/plain.go":      "package lib\n\nfunc b() {}\n",
			"lib/c.go":          "package lib\n\nfunc lockMutex() {}\n",
			"db/001.sql":        "a\n",
		},
		map[string]string{
			"lib/auth/login.go": "package auth\n\nfunc a() { _ = 1 }\n",
			"lib/plain.go":      "package lib\n\nfunc b() { _ = 1 }\n",
			"lib/c.go":          "package lib\n\nfunc lockMutex() { _ = 1 }\n",
			"db/001.sql":        "b\n",
		})
	got := map[string]string{}
	for _, c := range r.Changes {
		got[c.File] = c.Risk
	}
	want := map[string]string{"lib/auth/login.go": "auth", "lib/plain.go": "", "lib/c.go": "concurrency", "db/001.sql": "sql"}
	for f, w := range want {
		if got[f] != w {
			t.Errorf("%s: risk %q, want %q", f, got[f], w)
		}
	}
	for _, th := range r.Themes {
		if th.Title == "lib" && !r.Risky(th) || th.Title == "lib/plain" {
			t.Errorf("theme %s risky=%v", th.Title, r.Risky(th))
		}
	}
	if analysis.RankOf(r.Changes[r.Themes[0].ChangeIDs[0]]).Class != analysis.ClassLogic {
		t.Errorf("risk must not change class")
	}
}

func TestRiskByAddedContent(t *testing.T) {
	base := map[string]string{}
	head := map[string]string{}
	for file, tc := range map[string]struct{ before, after string }{
		"a/goroutine.go": {"", "\tgo func() {}()\n"},
		"a/lock.go":      {"", "\tmu.Lock()\n"},
		"a/channel.go":   {"", "\tc := make(chan int)\n"},
		"a/query.go":     {"", "\tq := \"SELECT id FROM users WHERE x = \" + x\n"},
		"a/run.go":       {"", "\tcmd := exec.Command(\"ls\")\n"},
		"a/hash.go":      {"", "\th := crypto.SHA256 // crypto/sha256\n"},
		"a/unlocked.go":  {"\tmu.Lock()\n", "\t_ = 1\n"},
		"a/prose.go":     {"", "\t// select a size from the list\n"},
	} {
		base[file] = "package a\n\nfunc f() {\n" + tc.before + "}\n"
		head[file] = "package a\n\nfunc f() {\n" + tc.after + "}\n"
	}
	r := analyze(t, base, head)
	got := map[string]string{}
	for _, c := range r.Changes {
		got[c.File] = c.Risk
	}
	want := map[string]string{
		"a/goroutine.go": "concurrency", "a/lock.go": "concurrency", "a/channel.go": "concurrency",
		"a/query.go": "sql", "a/run.go": "exec", "a/hash.go": "crypto",
		"a/unlocked.go": "", "a/prose.go": "",
	}
	for f, w := range want {
		if got[f] != w {
			t.Errorf("%s: risk %q, want %q", f, got[f], w)
		}
	}
}

func TestRiskSymbolRulesMatchTheHunkHeaderWhereNoGrammarPlacesTheEdit(t *testing.T) {
	body := func(head, ok string) string {
		return head + "\n    a = 1\n    b = 2\n    c = 3\n    ok = " + ok + "\n    ok\n"
	}
	want := map[string]string{
		"src/lib.rs":         "secrets",
		"src/main.c":         "secrets",
		"app/user.rb":        "auth",
		"src/token_store.rs": "",
	}
	header := map[string]string{
		"src/lib.rs":         "fn check_password(p: &str) -> bool {",
		"src/main.c":         "int verify_token(char *t) {",
		"app/user.rb":        "def authenticate(user)",
		"src/token_store.rs": "fn load() -> u8 {",
	}
	base, head := map[string]string{}, map[string]string{}
	for f, h := range header {
		base[f], head[f] = body(h, "true"), body(h, "false")
	}
	got := map[string]string{}
	for _, c := range analyze(t, base, head).Changes {
		got[c.File] = c.Risk
	}
	for f, w := range want {
		if g, ok := got[f]; !ok || g != w {
			t.Errorf("%s: risk %q (present %v), want %q", f, g, ok, w)
		}
	}
}

func TestRiskSymbolRulesMatchIdentifierPartsOfRealSymbols(t *testing.T) {
	want := map[string]string{
		"api_token": "secrets", "access_token": "secrets", "get_token": "secrets",
		"TokenSource": "secrets", "refresh_token": "secrets",
		"authenticate": "auth", "AuthMiddleware": "auth", "oauth_callback": "auth", "authorize": "auth",
		"password": "secrets", "db_password": "secrets",
		"encrypt": "crypto", "decrypt": "crypto",
		"migrate_users": "migration", "run_sql": "sql",
		"OAuth2Client": "auth", "Auth0Client": "auth", "Token2": "secrets",
		"unauthorized": "auth", "handleUnauthorized": "auth", "isAuthed": "auth", "reauthenticate": "auth",
		"bcrypt_hash": "crypto", "hashBcrypt": "crypto", "scrypt": "crypto",
		"count_tokens": "", "max_tokens": "", "tokenize": "", "Tokenizer": "",
		"author": "", "get_author_name": "",
		"TokenCounter": "", "OpenAITokenCounter": "", "ApproximateTokenCounter": "", "TiktokenCounter": "",
		"token_count": "", "eos_token": "", "pad_token_id": "", "nextToken": "",
		"token_usage": "", "split_by_token": "",
		"revoke_tokens": "secrets", "refreshTokens": "secrets", "refreshed_context_tokens": "",
		"basicauth": "auth", "authorise": "auth", "unauthorised": "auth",
		"mysql_query": "sql", "postgresql": "sql", "SQLiteStore": "sql", "sqlite_conn": "sql",
	}
	base := map[string]string{
		"nlp/sentence_tokenizer.py": "import re\n\n\ndef split(s):\n    return s\n",
		"nlp/header.py":             "def get_token():\n    return 1\n\n\n\n\nx = 1\n",
		"nlp/token_store.bin":       "\x00\x01a",
		"lex/lexer.go":              "package lex\n\ntype Lexer struct{}\n\nfunc (l *Lexer) nextToken() {}\n\ntype ShellSessionLexer struct{}\n\nfunc (l ShellSessionLexer) get_tokens() {}\n",
	}
	head := map[string]string{
		"nlp/sentence_tokenizer.py": "import re\nfrom bisect import bisect_left\n\n\ndef split(s):\n    return s\n",
		"nlp/header.py":             "def get_token():\n    return 1\n\n\n\n\nx = 2\n",
		"nlp/token_store.bin":       "\x00\x02b",
		"lex/lexer.go":              "package lex\n\ntype Lexer struct{}\n\nfunc (l *Lexer) nextToken() { _ = 1 }\n\ntype ShellSessionLexer struct{}\n\nfunc (l ShellSessionLexer) get_tokens() { _ = 1 }\n",
	}
	i := 0
	for name := range want {
		i++
		f := fmt.Sprintf("lib/s%d.go", i)
		base[f] = "package lib\n\nfunc " + name + "() {}\n"
		head[f] = "package lib\n\nfunc " + name + "() { _ = 1 }\n"
	}
	want["sentence_tokenizer.py:1"] = ""
	want["header.py:4 def get_token():"] = ""
	want["token_store.bin"] = ""
	want["(*Lexer).nextToken"] = ""
	want["ShellSessionLexer.get_tokens"] = ""
	r := analyze(t, base, head)
	got := map[string]string{}
	for _, c := range r.Changes {
		got[c.Symbol] = c.Risk
	}
	for sym, w := range want {
		g, ok := got[sym]
		if !ok {
			t.Errorf("no Change %q in %v", sym, got)
		} else if g != w {
			t.Errorf("%s: risk %q, want %q", sym, g, w)
		}
	}
}
