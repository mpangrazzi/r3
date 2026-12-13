// Command fake stands in for an external tool (gh, claude) in App-seam tests.
// It is installed under the tool's name. Each run appends its args, stdin and
// working directory to $R3_FAKE_DIR/<name>.calls and answers with the first
// canned reply in $R3_FAKE_DIR/<name>.replies whose Args are a prefix of its
// own args, after writing the reply's Files into its working directory, as
// an Edit agent would. With $R3_FAKE_DIR/<name>.real it records the call and
// runs the real tool instead.
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"time"
)

type reply struct {
	Args   []string
	Stdout string
	Stderr string
	Code   int
	Delay  time.Duration
	Files  map[string]string
}

type call struct {
	Args  []string
	Stdin string
	Dir   string
	Pid   int
}

func main() {
	name := filepath.Base(os.Args[0])
	args := os.Args[1:]
	dir := os.Getenv("R3_FAKE_DIR")

	if real, err := os.ReadFile(filepath.Join(dir, name+".real")); err == nil {
		passThrough(dir, name, string(real), args)
	}

	var stdin []byte
	if fi, err := os.Stdin.Stat(); err == nil && fi.Mode()&os.ModeCharDevice == 0 {
		stdin, _ = io.ReadAll(os.Stdin)
	}
	wd, _ := os.Getwd()
	line, _ := json.Marshal(call{Args: args, Stdin: string(stdin), Dir: wd, Pid: os.Getpid()})
	f, err := os.OpenFile(filepath.Join(dir, name+".calls"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		fmt.Fprintln(os.Stderr, "fake:", err)
		os.Exit(127)
	}
	f.Write(append(line, '\n'))
	f.Close()

	var replies []reply
	if b, err := os.ReadFile(filepath.Join(dir, name+".replies")); err == nil {
		json.Unmarshal(b, &replies)
	}
	for _, r := range replies {
		if len(r.Args) <= len(args) && slices.Equal(r.Args, args[:len(r.Args)]) {
			time.Sleep(r.Delay)
			for name, content := range r.Files {
				os.MkdirAll(filepath.Dir(name), 0o755)
				os.WriteFile(name, []byte(content), 0o644)
			}
			fmt.Fprint(os.Stdout, r.Stdout)
			fmt.Fprint(os.Stderr, r.Stderr)
			os.Exit(r.Code)
		}
	}
	fmt.Fprintf(os.Stderr, "fake %s: no canned reply for %q\n", name, args)
	os.Exit(1)
}

// passThrough records the call without its stdin, which belongs to the real
// tool (git cat-file --batch streams it), then becomes the real tool.
func passThrough(dir, name, real string, args []string) {
	wd, _ := os.Getwd()
	line, _ := json.Marshal(call{Args: args, Dir: wd})
	if f, err := os.OpenFile(filepath.Join(dir, name+".calls"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
		f.Write(append(line, '\n'))
		f.Close()
	}
	err := syscall.Exec(real, append([]string{real}, args...), os.Environ())
	fmt.Fprintln(os.Stderr, "fake:", err)
	os.Exit(127)
}
