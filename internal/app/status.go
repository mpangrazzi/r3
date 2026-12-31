package app

import "github.com/mpangrazzi/r3/internal/github"

// StatusFlag is one thing GitHub says about a PR. Against is set when it
// speaks against approving or merging now.
type StatusFlag struct {
	Text    string `json:"text"`
	Against bool   `json:"against"`
}

// StatusFlags words st for a Reviewer reading the PR at head, whose base
// branch is base. What GitHub did not say gives no flag. refresh names what
// the Reviewer presses to load a newer head.
func StatusFlags(st github.Status, head, base, refresh string) []StatusFlag {
	if st.Head != "" && head != "" && st.Head != head {
		// The rest is about commits the Reviewer has not seen.
		return []StatusFlag{{"new commits: " + refresh, true}}
	}
	var out []StatusFlag
	switch st.Checks {
	case "FAILURE", "ERROR":
		out = append(out, StatusFlag{"checks failing", true})
	case "PENDING", "EXPECTED":
		out = append(out, StatusFlag{"checks running", true})
	case "SUCCESS":
		out = append(out, StatusFlag{"checks passed", false})
	}
	if st.Mergeable == "CONFLICTING" {
		out = append(out, StatusFlag{"conflicts with " + base, true})
	}
	switch st.Decision {
	case "CHANGES_REQUESTED":
		out = append(out, StatusFlag{"changes requested", true})
	case "APPROVED":
		out = append(out, StatusFlag{"approved", false})
	}
	return out
}

// VerdictLabel words the verdict of a Review someone submitted, "" for a comment.
func VerdictLabel(state string) string {
	switch state {
	case "APPROVED":
		return "approved"
	case "CHANGES_REQUESTED":
		return "requested changes"
	case "COMMENTED":
		return "reviewed"
	case "DISMISSED":
		return "review dismissed"
	}
	return ""
}
