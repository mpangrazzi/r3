package github

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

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
// refused for already having one; a failure can also be only the answer
// getting lost, so what GitHub holds decides. It returns the Review's id.
func SubmitReview(owner, repo string, number int, headSHA, event, body string, cs []ReviewComment) (int, error) {
	base := fmt.Sprintf("repos/%s/%s/pulls/%d/reviews", owner, repo, number)
	if id, ok := unsettled.Load(base); ok {
		if out, err := settle(id.(string), errNotSent); out {
			unsettled.Delete(base)
			return 0, errors.New("your last Review is on GitHub after all: delete what it already said, then submit the rest")
		} else if err != errNotSent {
			return 0, err
		}
		unsettled.Delete(base)
	}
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
		if out, serr := settle(id, err); !out {
			if serr != err {
				unsettled.Store(base, id)
			}
			return 0, serr
		}
	}
	return r.ID, nil
}

// unsettled holds, by reviews endpoint, a Review GitHub never said it took.
var unsettled sync.Map

var errNotSent = errors.New("not sent")

// ReviewState is GitHub's state of a Review: APPROVED, DISMISSED, …
func ReviewState(owner, repo string, number, id int) (string, error) {
	return reviewState(fmt.Sprintf("repos/%s/%s/pulls/%d/reviews/%d", owner, repo, number, id))
}

func reviewState(endpoint string) (string, error) {
	out, err := gh("api", endpoint)
	if err != nil {
		return "", err
	}
	var r struct{ State string }
	if err := json.Unmarshal(out, &r); err != nil || r.State == "" {
		return "", errors.New("GitHub did not return the Review's state")
	}
	return r.State, nil
}

// settle reports whether the review at endpoint id was submitted although
// failed says it was not, and takes back one that is still pending. If GitHub
// tells neither, the error says so: sending it again could post it twice.
func settle(id string, failed error) (bool, error) {
	for try := range 3 {
		if try > 0 {
			time.Sleep(time.Second)
		}
		state, err := reviewState(id)
		if err != nil {
			continue
		}
		if state != "PENDING" {
			return true, nil
		}
		// GitHub refuses this if the submission lands in between: ask again.
		if _, err := ghJSON(id, "DELETE", nil); err == nil {
			return false, failed
		}
	}
	return false, fmt.Errorf("your Review may be on GitHub: look at the PR there before you submit again (%w)", failed)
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
