// Command check-names finds names of products and companies in the tracked
// files. An installation names the portal itself (its brand file), so a name
// in the code or in a text would show up at somebody else's company.
//
// The names are in forbidden.txt beside this file, the only place they may
// stand in. The import path of the shared platform module is allowed.
package main

import (
	"bufio"
	"bytes"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"unicode/utf8"
)

//go:embed forbidden.txt
var list string

const listFile = "hack/check-names/forbidden.txt"

// modulePath is the import path of the shared platform.
const modulePath = "github.com/aenix-io/aemarket"

func main() {
	n, err := run(context.Background(), os.Stdout)
	if err != nil {
		fmt.Fprintln(os.Stderr, "check-names:", err)
		os.Exit(1)
	}
	if n > 0 {
		fmt.Fprintf(os.Stderr, "check-names: %d places name a product or a company; take the name from the brand file\n", n)
		os.Exit(1)
	}
}

func run(ctx context.Context, out io.Writer) (int, error) {
	forbidden, err := compile(list)
	if err != nil {
		return 0, err
	}
	// Files not added yet count too, so the check works before a commit.
	names, err := exec.CommandContext(ctx, "git", "ls-files", "-z", "--cached", "--others", "--exclude-standard").Output()
	if err != nil {
		return 0, fmt.Errorf("git ls-files: %w", err)
	}
	total := 0
	for name := range strings.SplitSeq(strings.TrimRight(string(names), "\x00"), "\x00") {
		if name == listFile {
			continue
		}
		raw, err := os.ReadFile(name)
		if errors.Is(err, os.ErrNotExist) {
			continue // deleted and not committed yet
		}
		if err != nil {
			return total, fmt.Errorf("read: %w", err)
		}
		for _, f := range check(forbidden, name, raw) {
			total++
			if _, err := fmt.Fprintln(out, f); err != nil {
				return total, fmt.Errorf("output: %w", err)
			}
		}
	}
	return total, nil
}

// compile makes one expression of the list: a name a line, # for comments.
func compile(list string) (*regexp.Regexp, error) {
	var names []string
	for line := range strings.Lines(list) {
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "#") {
			names = append(names, regexp.QuoteMeta(line))
		}
	}
	if len(names) == 0 {
		return nil, errors.New("the list of names is empty")
	}
	re, err := regexp.Compile("(?i)" + strings.Join(names, "|"))
	if err != nil {
		return nil, fmt.Errorf("the list of names: %w", err)
	}
	return re, nil
}

// check finds the names in a file and in its own name.
func check(forbidden *regexp.Regexp, name string, raw []byte) []string {
	var found []string
	if m := forbidden.FindString(name); m != "" {
		found = append(found, fmt.Sprintf("%s: the file's name has %q", name, m))
	}
	if bytes.IndexByte(raw, 0) >= 0 || !utf8.Valid(raw) {
		return found // a picture or a font
	}
	lines := bufio.NewScanner(bytes.NewReader(raw))
	lines.Buffer(nil, len(raw)+1)
	for n := 1; lines.Scan(); n++ {
		line := strings.ReplaceAll(lines.Text(), modulePath, "")
		if m := forbidden.FindString(line); m != "" {
			found = append(found, fmt.Sprintf("%s:%d: %q", name, n, m))
		}
	}
	return found
}
