package app

import (
	"errors"
	"os"
	"slices"
	"strings"

	"github.com/mpangrazzi/r3/internal/agent"
	"github.com/mpangrazzi/r3/internal/store"
)

// Prompt is the part of an agent job's prompt that says what to do, which the
// Reviewer may replace with prompts/<Key>.md in the State root. The rest of
// the job's prompt (untrusted data, answer format, highlights) is fixed.
type Prompt struct{ Name, Key, Default string }

// Prompts are the prompts the Reviewer may replace that way.
var Prompts = func() (ps []Prompt) {
	for _, d := range agent.Insights {
		if d.Backend != agent.Tests && d.Backend != agent.Bench {
			ps = append(ps, Prompt{d.Name, d.Key, d.Task})
		}
	}
	return append(ps, editPrompt, messagePrompt)
}()

var (
	editPrompt    = Prompt{"Edit", "edit", ""} // added to the instruction of every Edit
	messagePrompt = Prompt{"Commit message", "commit-message", agent.DefaultMessagePrompt}
)

// Text is the Reviewer's text for p, or its default.
func (p Prompt) Text() string { return loadText(p.Default, "prompts", p.Key+".md") }

func (p Prompt) path() (string, error) { return store.State("prompts", p.Key+".md") }

// File is the file that holds p, seeded from its default.
func (p Prompt) File() (string, error) {
	path, err := p.path()
	if err != nil {
		return "", err
	}
	return seed(path, strings.TrimLeft(p.Default+"\n", "\n"))
}

// Reset puts p back to its default.
func (p Prompt) Reset() error {
	path, err := p.path()
	if err != nil {
		return err
	}
	if err := os.Remove(path); !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// DropDefaultPrompts removes the files that say what the defaults say, such
// as one opened and left as it was, so later improvements to the defaults
// still reach the Reviewer.
func DropDefaultPrompts() error {
	var errs []error
	for _, p := range Prompts {
		path, err := p.path()
		if err != nil {
			return err
		}
		b, err := os.ReadFile(path)
		if text := strings.TrimSpace(string(b)); err == nil && (text == "" || text == p.Default) {
			errs = append(errs, os.Remove(path))
		}
	}
	return errors.Join(errs...)
}

// EditInstructions are the Reviewer's instructions for every Edit, or "".
func EditInstructions() string { return editPrompt.Text() }

// MessagePrompt is how the Reviewer wants commit messages written.
func MessagePrompt() string { return messagePrompt.Text() }

// WithPrompt is d with the Reviewer's prompt as its Task.
func WithPrompt(d agent.InsightDef) agent.InsightDef {
	if i := slices.IndexFunc(Prompts, func(p Prompt) bool { return p.Key == d.Key }); i >= 0 {
		d.Task = Prompts[i].Text()
	}
	return d
}
