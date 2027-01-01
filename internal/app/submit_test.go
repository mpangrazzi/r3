package app_test

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/mpangrazzi/r3/internal/app"
	"github.com/mpangrazzi/r3/internal/apptest"
	"github.com/mpangrazzi/r3/internal/github"
	"github.com/mpangrazzi/r3/internal/repo"
	"github.com/mpangrazzi/r3/internal/store"
)

// A stuck r3 holding the record's lock costs a note, not the submit, and the
// Draft GitHub took is gone, so nothing can post it twice.
func TestSubmitDoesNotWaitForAStuckRecord(t *testing.T) {
	h := apptest.New(t, apptest.PR{Number: 7, Base: map[string]string{"a.go": "package a\n"}, Head: map[string]string{"a.go": "package b\n"}})
	h.Reply("gh", apptest.Reply{Args: []string{"api", "repos/acme/widgets/pulls/7/reviews", "-X", "POST"}, Stdout: `{"id":55}`})
	h.Reply("gh", apptest.Reply{Args: []string{"api", "repos/acme/widgets/pulls/7/reviews/55/events"}})
	d := app.Draft{Comments: []app.DraftComment{{Path: "a.go", Side: "RIGHT", Line: 1, Body: "x", Head: "abc"}}}
	draft, _ := app.DraftPath("acme", "widgets", 7)
	if err := app.SaveDraft(draft, d); err != nil {
		t.Fatal(err)
	}
	record, _ := store.State("record", "acme", "widgets", "7.json")
	if err := os.MkdirAll(filepath.Dir(record), 0o755); err != nil {
		t.Fatal(err)
	}
	stuck, err := os.Open(filepath.Dir(record))
	if err != nil {
		t.Fatal(err)
	}
	defer stuck.Close()
	if err := syscall.Flock(int(stuck.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}

	type result struct {
		note string
		err  error
	}
	done := make(chan result, 1)
	go func() {
		note, err := app.Submit(&repo.Repo{Owner: "acme", Name: "widgets"}, github.PR{Number: 7, HeadSHA: "abc"}, "COMMENT", "ok", d, nil)
		done <- result{note, err}
	}()
	select {
	case r := <-done:
		if r.err != nil || !strings.Contains(r.note, "could not record") {
			t.Errorf("Submit = %q, %v", r.note, r.err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Submit hangs on the record's lock")
	}
	if _, err := os.Stat(draft); !os.IsNotExist(err) {
		t.Errorf("the submitted Draft is still on disk: %v", err)
	}
}

// GitHub can take a Review and its answer still get lost. r3 asks what became
// of it, or the retry of what looks like a failure posts it all twice.
func TestSubmitAsksGitHubWhatBecameOfAReviewWithNoAnswer(t *testing.T) {
	const reviews = "repos/acme/widgets/pulls/7/reviews"
	for _, tc := range []struct {
		name, state string // what GitHub says of the Review; "" when it does not answer
		deleted     bool
		want        string // part of the error; "" when the Review went out
	}{
		{"it went out", "APPROVED", false, ""},
		{"it did not", "PENDING", true, "unexpected EOF"},
		{"no way to know", "", false, "look at the PR there before you submit again"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := apptest.New(t, apptest.PR{Number: 7, Base: map[string]string{"a.go": "package a\n"}, Head: map[string]string{"a.go": "package b\n"}})
			h.Reply("gh", apptest.Reply{Args: []string{"api", reviews, "-X", "POST"}, Stdout: `{"id":55}`})
			h.Reply("gh", apptest.Reply{Args: []string{"api", reviews + "/55/events"}, Code: 1, Stderr: "unexpected EOF"})
			state := apptest.Reply{Args: []string{"api", reviews + "/55"}, Stdout: `{"id":55,"state":"` + tc.state + `"}`}
			if tc.state == "" {
				state.Code, state.Stdout, state.Stderr = 1, "", "connection refused"
			}
			h.Reply("gh", state)
			if tc.deleted {
				h.Reply("gh", apptest.Reply{Args: []string{"api", reviews + "/55", "-X", "DELETE"}, Stdout: "{}"})
			}
			d := app.Draft{Comments: []app.DraftComment{{Path: "a.go", Side: "RIGHT", Line: 1, Body: "x", Head: "abc"}}}
			draft, _ := app.DraftPath("acme", "widgets", 7)
			if err := app.SaveDraft(draft, d); err != nil {
				t.Fatal(err)
			}
			_, err := app.Submit(&repo.Repo{Owner: "acme", Name: "widgets"}, github.PR{Number: 7, HeadSHA: "abc"}, "APPROVE", "", d, nil)
			if (err == nil) != (tc.want == "") || err != nil && !strings.Contains(err.Error(), tc.want) {
				t.Errorf("Submit = %v, want %q", err, tc.want)
			}
			if _, serr := os.Stat(draft); os.IsNotExist(serr) != (err == nil) {
				t.Errorf("the Draft must go only with the Review: %v", serr)
			}
		})
	}
}

// After "no way to know", the next submit first asks about the earlier Review.
func TestSubmitDoesNotRepeatAReviewThatWentOutAfterAll(t *testing.T) {
	const reviews = "repos/acme/widgets/pulls/8/reviews"
	h := apptest.New(t, apptest.PR{Number: 8, Base: map[string]string{"a.go": "package a\n"}, Head: map[string]string{"a.go": "package b\n"}})
	h.Reply("gh", apptest.Reply{Args: []string{"api", reviews, "-X", "POST"}, Stdout: `{"id":56}`})
	h.Reply("gh", apptest.Reply{Args: []string{"api", reviews + "/56/events"}, Code: 1, Stderr: "unexpected EOF"})
	h.Reply("gh", apptest.Reply{Args: []string{"api", reviews + "/56"}, Code: 1, Stderr: "connection refused"})
	submit := func() error {
		_, err := app.Submit(&repo.Repo{Owner: "acme", Name: "widgets"}, github.PR{Number: 8, HeadSHA: "abc"}, "COMMENT", "ok", app.Draft{}, nil)
		return err
	}
	if err := submit(); err == nil {
		t.Fatal("the first submit must fail")
	}
	h.Reply("gh", apptest.Reply{Args: []string{"api", reviews + "/56"}, Stdout: `{"id":56,"state":"COMMENTED"}`})
	h.Reply("gh", apptest.Reply{Args: []string{"api", reviews + "/56/events"}})
	if err := submit(); err == nil || !strings.Contains(err.Error(), "is on GitHub after all") {
		t.Errorf("second submit = %v", err)
	}
	n := 0
	for _, c := range h.Calls("gh") {
		if len(c.Args) > 1 && c.Args[1] == reviews+"/56/events" {
			n++
		}
	}
	if n != 1 {
		t.Errorf("sent %d times, want 1", n)
	}
	if err := submit(); err != nil { // the Reviewer has been told
		t.Errorf("third submit = %v", err)
	}
}

// The draft leaves the disk only when GitHub has answered: until then a second
// r3 still has the same comments to send.
func TestTwoR3sDoNotSubmitAtOnce(t *testing.T) {
	const reviews = "repos/acme/widgets/pulls/8/reviews"
	h := apptest.New(t, apptest.PR{Number: 8, Base: map[string]string{"a.go": "package a\n"}, Head: map[string]string{"a.go": "package b\n"}})
	h.Reply("gh", apptest.Reply{Args: []string{"api", reviews, "-X", "POST"}, Stdout: `{"id":57}`, Delay: 2 * time.Second})
	h.Reply("gh", apptest.Reply{Args: []string{"api", reviews + "/57/events"}})
	submit := func() error {
		_, err := app.Submit(&repo.Repo{Owner: "acme", Name: "widgets"}, github.PR{Number: 8, HeadSHA: "abc"}, "COMMENT", "ok", app.Draft{}, nil)
		return err
	}
	errs := make(chan error, 2)
	for range 2 {
		go func() { errs <- submit() }()
	}
	a, b := <-errs, <-errs // the refused one is first
	if a == nil || !strings.Contains(a.Error(), "another r3 is submitting") || b != nil {
		t.Errorf("got %v and %v", a, b)
	}
	if err := submit(); err != nil {
		t.Errorf("afterwards: %v", err)
	}
}
