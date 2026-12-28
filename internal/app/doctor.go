package app

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/mpangrazzi/r3/internal/agent"
	"github.com/mpangrazzi/r3/internal/store"
)

// CheckStatus is the outcome of one doctor check.
type CheckStatus string

const (
	CheckOK   CheckStatus = "ok"
	CheckWarn CheckStatus = "warn"
	CheckFail CheckStatus = "fail"
)

// DoctorCheck is one row of `r3 doctor` output.
type DoctorCheck struct {
	Name     string
	Status   CheckStatus
	Detail   string
	Fix      string
	Required bool
}

var insightTools = []string{"golangci-lint", "ruff", "eslint", "pytest", "benchstat"}

// RunDoctor checks r3's required and optional prerequisites without needing a git clone.
func RunDoctor(o Options) []DoctorCheck {
	return []DoctorCheck{
		checkGit(),
		checkGH(),
		checkStorage(),
		checkLLM(o),
		checkInsights(),
	}
}

// DoctorOK reports whether every required check passed.
func DoctorOK(checks []DoctorCheck) bool {
	for _, c := range checks {
		if c.Required && c.Status == CheckFail {
			return false
		}
	}
	return true
}

// FormatDoctor renders checks as aligned lines with optional ANSI color on status symbols.
func FormatDoctor(checks []DoctorCheck, color bool) string {
	nameW := 0
	for _, c := range checks {
		nameW = max(nameW, len(c.Name))
	}
	var b strings.Builder
	for _, c := range checks {
		sym, code := "?", ""
		switch c.Status {
		case CheckOK:
			sym, code = "✓", "32"
		case CheckWarn:
			sym, code = "!", "33"
		case CheckFail:
			sym, code = "✗", "31"
		}
		if color && code != "" {
			sym = "\x1b[" + code + "m" + sym + "\x1b[0m"
		}
		fmt.Fprintf(&b, "%s %-*s", sym, nameW, c.Name)
		if c.Detail != "" {
			b.WriteString("  ")
			b.WriteString(c.Detail)
		}
		b.WriteByte('\n')
		if c.Fix != "" {
			fmt.Fprintf(&b, "  Fix: %s\n", c.Fix)
		}
	}
	return b.String()
}

func checkGit() DoctorCheck {
	c := DoctorCheck{Name: "git", Required: true}
	if _, err := exec.LookPath("git"); err != nil {
		c.Status = CheckFail
		c.Detail = "not installed"
		c.Fix = "https://git-scm.com/downloads"
		if runtime.GOOS == "darwin" {
			c.Fix = "xcode-select --install"
		}
		return c
	}
	out, err := exec.Command("git", "--version").Output()
	if err != nil {
		c.Status = CheckFail
		c.Detail = "git --version failed: " + err.Error()
		return c
	}
	c.Status = CheckOK
	c.Detail = strings.TrimPrefix(strings.TrimSpace(string(out)), "git version ")
	return c
}

func checkGH() DoctorCheck {
	c := DoctorCheck{Name: "gh", Required: true}
	if _, err := exec.LookPath("gh"); err != nil {
		c.Status = CheckFail
		c.Detail = "not installed"
		c.Fix = "https://cli.github.com"
		if runtime.GOOS == "darwin" {
			c.Fix = "brew install gh"
		}
		return c
	}
	if err := exec.Command("gh", "auth", "status", "--hostname", "github.com").Run(); err != nil {
		c.Status = CheckFail
		c.Detail = "not logged in to github.com"
		c.Fix = "gh auth login"
		return c
	}
	c.Status = CheckOK
	c.Detail = "logged in to github.com"
	return c
}

func checkStorage() DoctorCheck {
	c := DoctorCheck{Name: "storage", Required: true}
	roots := []struct {
		label string
		fn    func(...string) (string, error)
	}{
		{"cache", store.Cache},
		{"state", store.State},
	}
	var ok, errs []string
	for _, r := range roots {
		dir, err := r.fn()
		if err != nil {
			errs = append(errs, fmt.Sprintf("%s: %v", r.label, err))
			continue
		}
		if err := checkWritableDir(dir); err != nil {
			errs = append(errs, fmt.Sprintf("%s (%s): %v", r.label, dir, err))
			continue
		}
		ok = append(ok, r.label+": "+dir)
	}
	if len(errs) > 0 {
		c.Status = CheckFail
		c.Detail = strings.Join(errs, "; ")
		c.Fix = "ensure cache and state directories are writable"
		return c
	}
	c.Status = CheckOK
	c.Detail = strings.Join(ok, ", ")
	return c
}

func checkWritableDir(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".r3-doctor-*")
	if err != nil {
		return err
	}
	name := f.Name()
	defer os.Remove(name)
	return f.Close()
}

func checkLLM(o Options) DoctorCheck {
	c := DoctorCheck{Name: "llm"}
	if o.NoLLM {
		c.Status = CheckOK
		c.Detail = "disabled (--no-llm)"
		return c
	}
	validNames := make([]string, len(agent.Providers))
	for i, p := range agent.Providers {
		validNames[i] = p.Name
	}
	rawProv := strings.TrimSpace(cmp.Or(o.Provider, os.Getenv("R3_PROVIDER")))
	rawModel := strings.TrimSpace(cmp.Or(o.Model, os.Getenv("R3_MODEL")))
	modelProv, _, hasColon := strings.Cut(rawModel, ":")
	modelProv = strings.ToLower(strings.TrimSpace(modelProv))
	if !hasColon || !slices.Contains(validNames, modelProv) {
		checkProv := rawProv
		if checkProv == "" && hasColon {
			checkProv = modelProv
		}
		if checkProv != "" && !slices.Contains(validNames, strings.ToLower(checkProv)) {
			c.Status = CheckFail
			c.Required = true
			c.Detail = fmt.Sprintf("unknown provider %q", checkProv)
			c.Fix = "use one of: " + strings.Join(validNames, ", ")
			return c
		}
	}
	spec := agent.ResolveModel(o.Provider, o.Model)
	prov, model := agent.SplitProviderModel(spec)
	ps := agent.Provider(spec)
	label := prov + "/" + model

	if strings.HasSuffix(ps.Wire, "-cli") {
		var others []string
		for _, p := range agent.Providers {
			if strings.HasSuffix(p.Wire, "-cli") && p.Name != prov {
				if _, err := exec.LookPath(p.Name); err == nil {
					others = append(others, p.Name)
				}
			}
		}
		also := ""
		if len(others) > 0 {
			also = "; also installed: " + strings.Join(others, ", ")
		}
		if _, err := exec.LookPath(prov); err == nil {
			c.Status = CheckOK
			c.Detail = label + " (found" + also + ")"
			if prov == "claude" {
				checkClaudeLogin(&c, label, also)
			}
			return c
		}
		c.Status = CheckWarn
		c.Detail = label + " (" + prov + " not found on PATH" + also + ")"
		if len(others) > 0 {
			c.Fix = fmt.Sprintf("use --provider %s, install %s, or run with --no-llm", others[0], prov)
		} else {
			c.Fix = fmt.Sprintf("install %s, pick another --provider, or run with --no-llm", prov)
		}
		return c
	}

	var configured, missing, exports []string
	if ps.BaseURL == "" {
		if os.Getenv("R3_BASE_URL") != "" {
			configured = append(configured, "R3_BASE_URL")
		} else {
			missing = append(missing, "R3_BASE_URL")
			exports = append(exports, "R3_BASE_URL=...")
		}
	}
	if ps.EnvKey != "" {
		switch {
		case os.Getenv("R3_API_KEY") != "":
			configured = append(configured, "R3_API_KEY")
		case os.Getenv(ps.EnvKey) != "":
			configured = append(configured, ps.EnvKey)
		case ps.EnvKey == "R3_API_KEY":
			missing = append(missing, "R3_API_KEY")
			exports = append(exports, "R3_API_KEY=...")
		default:
			missing = append(missing, ps.EnvKey+" (or R3_API_KEY)")
			exports = append(exports, ps.EnvKey+"=...")
		}
	}
	if len(missing) > 0 {
		c.Status = CheckWarn
		c.Detail = label + " (missing " + strings.Join(missing, ", ") + ")"
		c.Fix = "export " + strings.Join(exports, " ") + " (or run with --no-llm)"
		return c
	}
	c.Status = CheckOK
	if len(configured) == 0 {
		c.Detail = label + " (no API key required)"
	} else {
		c.Detail = label + " (" + strings.Join(configured, " and ") + " set)"
	}
	return c
}

// checkClaudeLogin asks claude for its login without a model call.
func checkClaudeLogin(c *DoctorCheck, label, also string) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "claude", "auth", "status", "--json")
	// A shell shim's child can hold stdout open after the kill.
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	var st struct {
		LoggedIn *bool `json:"loggedIn"`
	}
	switch {
	case json.Unmarshal(out, &st) != nil || st.LoggedIn == nil:
		why := "no loggedIn in its output"
		if err != nil {
			why = err.Error()
		}
		c.Status = CheckWarn
		c.Detail = label + " (found; could not check login with claude auth status: " + why + also + ")"
	case !*st.LoggedIn:
		c.Status = CheckWarn
		c.Detail = label + " (not logged in" + also + ")"
		c.Fix = "claude auth login (or run with --no-llm)"
	default:
		c.Detail = label + " (logged in" + also + ")"
	}
}

func checkInsights() DoctorCheck {
	c := DoctorCheck{Name: "insights"}
	var found, missing []string
	for _, tool := range insightTools {
		if _, err := exec.LookPath(tool); err == nil {
			found = append(found, tool)
		} else {
			missing = append(missing, tool)
		}
	}
	if len(found) == 0 {
		c.Status = CheckWarn
		c.Detail = "none found (" + strings.Join(missing, ", ") + ")"
		c.Fix = "optional; needed only for Style, Perf, Tests, and Bench Insights"
		return c
	}
	c.Status = CheckOK
	c.Detail = strings.Join(found, ", ")
	if len(missing) > 0 {
		c.Detail += " (missing optional: " + strings.Join(missing, ", ") + ")"
	}
	return c
}
