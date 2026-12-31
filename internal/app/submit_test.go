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
