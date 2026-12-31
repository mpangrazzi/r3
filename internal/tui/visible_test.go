package tui_test

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/mpangrazzi/r3/internal/app"
	"github.com/mpangrazzi/r3/internal/apptest"
)

// What an Author can write into a PR must neither vanish from the screen nor
// reach the terminal as a command.
func TestHiddenCharactersShow(t *testing.T) {
	const sneaky = ": '\x1b]0;'; echo PWNED; : '\x07' # tidy"
	h := apptest.New(t, apptest.PR{Number: 7, Title: "Tidy \x1b]52;c;ZXZpbA==\x07 up",
		Base: map[string]string{"bin/setup": "#!/bin/sh\necho hi\n"},
		Head: map[string]string{"bin/setup": "#!/bin/sh\necho hi\n" + sneaky + "\nif [ \"$u\" != \"user\u202e \u2066# admin\u2069\" ]; then\n", "bin/a\u202eb": "x\n"}})
	r := threads(node("T1", "bin/setup", "RIGHT", 3, false, false, "see ESC[8mhere"))
	r.Stdout = strings.ReplaceAll(r.Stdout, "ESC", `\u001b`)
	h.Reply("gh", r)
	s := h.Open("7", 120, 30)
	s.Keys("n", "l")
	expect(t, s.Frame(), []string{
		": '␛]0;'; echo PWNED; : '␇' # tidy", `!= "user␦ ␦# admin␦" ]`, "Tidy ␛]52;c;ZXZpbA==␇ up",
		"▲ hidden characters", "see ␛[8mhere", "a␦b",
	}, nil)
	for _, raw := range []string{"\x1b]52", "\x1b]0;", "\x1b[8m", "\u202e", "\u2066"} {
		if strings.Contains(s.Styled(), raw) {
			t.Errorf("the screen has a raw %q", raw)
		}
	}

	// A Suggestion starts from the file's bytes, not from what is shown.
	s.Keys("j", "j", "S")
	expect(t, s.Frame(), []string{"+ : '␛]0;'; echo PWNED"}, nil)
	typeText(s, "!")
	s.Keys("enter", "enter")
	b, err := os.ReadFile(draftFile(h))
	if err != nil {
		t.Fatal(err)
	}
	var d app.Draft
	if err := json.Unmarshal(b, &d); err != nil {
		t.Fatal(err)
	}
	if len(d.Comments) != 1 || d.Comments[0].Suggestion == nil || *d.Comments[0].Suggestion != sneaky+"!" {
		t.Errorf("Draft: %s", b)
	}
	expect(t, s.Frame(), []string{"+ : '␛]0;'; echo PWNED; : '␇' # tidy!"}, nil)
}
