package app

import (
	"os"
	"time"

	"github.com/mpangrazzi/r3/internal/store"
)

// ConsentPath is the record that the Reviewer allowed this head SHA to run PR code.
func ConsentPath(owner, name, headSHA string) (string, error) {
	return store.State("consent", owner, name, headSHA+".json")
}

// HasConsent reports whether headSHA has recorded consent to run PR code.
func HasConsent(owner, name, headSHA string) bool {
	p, err := ConsentPath(owner, name, headSHA)
	if err != nil {
		return false
	}
	_, err = os.Stat(p)
	return err == nil
}

// GrantConsent persists consent for headSHA.
func GrantConsent(owner, name, headSHA string, fork bool) error {
	p, err := ConsentPath(owner, name, headSHA)
	if err != nil {
		return err
	}
	return store.WriteJSON(p, map[string]any{"fork": fork, "at": time.Now().UTC().Format(time.RFC3339)})
}
