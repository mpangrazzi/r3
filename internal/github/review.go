package github

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/mpangrazzi/r3/internal/proc"
)

// ReviewComment is one inline comment of a Review. StartLine is 0 for a
// single-line comment; Side is LEFT (base file) or RIGHT (head file).
type ReviewComment struct {
	Path      string `json:"path"`
	Body      string `json:"body"`
	Line      int    `json:"line"`
	Side      string `json:"side"`
	StartLine int    `json:"start_line,omitempty"`
	StartSide string `json:"start_side,omitempty"`
}

// SubmitReview sends one Review: a pending review carrying all comments,
// then its submission with event (APPROVE, REQUEST_CHANGES or COMMENT). If
// the submission fails the pending review is deleted, so a retry is not
// refused for already having one. It returns the Review's id.
func SubmitReview(owner, repo string, number int, headSHA, event, body string, cs []ReviewComment) (int, error) {
	base := fmt.Sprintf("repos/%s/%s/pulls/%d/reviews", owner, repo, number)
	if cs == nil {
		cs = []ReviewComment{}
	}
	out, err := ghJSON(base, "POST", map[string]any{"commit_id": headSHA, "comments": cs})
	if err != nil {
		return 0, err
	}
	var r struct{ ID int }
	if err := json.Unmarshal(out, &r); err != nil || r.ID == 0 {
		return 0, errors.New("GitHub did not return the pending review's id")
	}
	id := fmt.Sprintf("%s/%d", base, r.ID)
	if _, err := ghJSON(id+"/events", "POST", map[string]any{"event": event, "body": body}); err != nil {
		ghJSON(id, "DELETE", nil)
		return 0, err
	}
	return r.ID, nil
}

// ghJSON calls the REST endpoint with a JSON body on stdin.
func ghJSON(endpoint, method string, body any) ([]byte, error) {
	args := []string{"api", endpoint, "-X", method}
	if body == nil {
		return gh(args...)
	}
	b, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	return proc.Run("", bytes.NewReader(b), "gh", append(args, "--input", "-")...)
}
