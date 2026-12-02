package cli

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

var (
	placeholder = regexp.MustCompile(`<[^<>]+>`)
	inlineCode  = regexp.MustCompile("`([^`]+)`")
)

// documentedCommands returns every "tonearm ..." command written in code in
// a markdown file: inline code spans and lines of fenced blocks.
func documentedCommands(t *testing.T, path string) []string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	add := func(s string) {
		for _, part := range strings.FieldsFunc(s, func(r rune) bool { return r == '|' || r == ';' }) {
			part = strings.TrimSpace(part)
			if strings.HasPrefix(part, "&& ") {
				part = strings.TrimPrefix(part, "&& ")
			}
			if strings.HasPrefix(part, "tonearm ") || part == "tonearm" {
				out = append(out, part)
			}
		}
	}
	fenced := false
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			fenced = !fenced
			continue
		}
		if fenced {
			if i := strings.Index(line, " #"); i >= 0 {
				line = line[:i]
			}
			add(line)
			continue
		}
		for _, m := range inlineCode.FindAllStringSubmatch(line, -1) {
			add(m[1])
		}
	}
	return out
}

// words splits a documented command, keeping quoted words together and
// dropping redirections.
func words(line string) []string {
	line = placeholder.ReplaceAllString(line, "1")
	var out []string
	var cur strings.Builder
	var quote rune
	in := false
	flush := func() {
		if in {
			out = append(out, cur.String())
		}
		cur.Reset()
		in = false
	}
	for _, r := range line {
		switch {
		case quote != 0 && r == quote:
			quote = 0
		case quote != 0:
			cur.WriteRune(r)
		case r == '"' || r == '\'':
			quote, in = r, true
		case r == ' ' || r == '\t':
			flush()
		default:
			cur.WriteRune(r)
			in = true
		}
	}
	flush()
	for i, w := range out {
		if w == "<" || w == ">" || strings.HasPrefix(w, "<") || w == "2>" {
			return out[:i]
		}
	}
	return out
}

func TestDocsNameRealCommands(t *testing.T) {
	root := (&app{}).rootCmd()
	total := 0
	for _, f := range []string{"README.md", "AGENTS.md", "SKILL.md"} {
		for _, line := range documentedCommands(t, filepath.Join("..", "..", f)) {
			total++
			args := words(line)[1:]
			if len(args) == 0 || args[0] == "..." {
				continue
			}
			if args[0] == "help" {
				// cobra adds help when it executes; the topics are ours.
				if len(args) > 1 {
					if c, _, err := root.Find(args[1:]); err != nil || c == root {
						t.Errorf("%s: %q names no help topic", f, line)
					}
				}
				continue
			}
			cmd, rest, err := root.Find(args)
			if err != nil || cmd == root {
				t.Errorf("%s: %q is not a tonearm command", f, line)
				continue
			}
			if err := checkFlags(cmd, rest); err != nil {
				t.Errorf("%s: %q: %v", f, line, err)
			}
		}
	}
	if total < 40 {
		t.Errorf("found only %d documented commands; is the extraction broken?", total)
	}
}

func checkFlags(cmd *cobra.Command, args []string) error {
	fs := cmd.Flags()
	fs.AddFlagSet(cmd.InheritedFlags())
	var flags []string
	for _, a := range args {
		if strings.HasPrefix(a, "-") && a != "-" {
			flags = append(flags, a)
		}
	}
	// Re-parse only the flags, so positional placeholders do not matter;
	// a flag's value follows it in args, so parse the original slice.
	if len(flags) == 0 {
		return nil
	}
	return fs.Parse(args)
}

func TestEmbeddedSkillHasFrontMatter(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "SKILL.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(data), "---\nname: tonearm\ndescription: ") {
		t.Error("SKILL.md must start with name and description front matter")
	}
}
