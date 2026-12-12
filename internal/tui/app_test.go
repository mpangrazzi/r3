package tui_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/mpangrazzi/r3/internal/apptest"
)

var widgets = apptest.PR{
	Number: 7,
	Title:  "Add widget sizes",
	Author: "octocat",
	Base: map[string]string{
		"widget/size.go": "package widget\n\nfunc Small() int {\n\treturn 1\n}\n",
		"README.md":      "# widgets\n",
	},
	Head: map[string]string{
		"widget/size.go": "package widget\n\nfunc Small() int {\n\treturn 1\n}\n\nfunc Large() int {\n\treturn 99\n}\n",
		"README.md":      "# widgets\n\nNow with sizes.\n",
	},
}

func TestMetadataShowsWhileHeadIsFetched(t *testing.T) {
	h := apptest.New(t, widgets)

	s, err := h.Start("7", 100, 30)
	if err != nil {
		t.Fatal(err)
	}

	f := s.Frame()
	for _, want := range []string{"#7 Add widget sizes", "@octocat", "+6 -0", "2 files", "Fetching pull/7/head"} {
		if !strings.Contains(f, want) {
			t.Errorf("loading frame lacks %q:\n%s", want, f)
		}
	}
	if !calledWith(h.Calls("gh"), "api", "repos/acme/widgets/pulls/7") {
		t.Errorf("no PR metadata call; gh calls: %v", h.Calls("gh"))
	}
}

func calledWith(calls []apptest.Call, args ...string) bool {
	return slices.ContainsFunc(calls, func(c apptest.Call) bool { return slices.Equal(c.Args, args) })
}
