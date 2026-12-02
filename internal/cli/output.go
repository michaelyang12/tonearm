package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
)

// List is the envelope every list command prints with --json, the same
// shape spindle uses.
type List[T any] struct {
	Items []T    `json:"items"`
	Total int    `json:"total"`
	Shown int    `json:"shown"`
	Hint  string `json:"hint,omitempty"`
}

func newList[T any](items []T, total int, hint string) List[T] {
	if items == nil {
		items = []T{}
	}
	l := List[T]{Items: items, Total: total, Shown: len(items)}
	if total > len(items) {
		l.Hint = hint
	}
	return l
}

func (a *app) writeJSON(v any) error {
	return writeJSONTo(a.stdout, v)
}

func writeJSONTo(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	return enc.Encode(v)
}

// printTable prints aligned columns.
func (a *app) printTable(cols []string, rows [][]string) {
	if len(rows) == 0 {
		fmt.Fprintln(a.stdout, "(none)")
		return
	}
	tw := tabwriter.NewWriter(a.stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, strings.Join(cols, "\t"))
	for _, r := range rows {
		cells := make([]string, len(r))
		for i, c := range r {
			cells[i] = oneLine(c)
		}
		fmt.Fprintln(tw, strings.Join(cells, "\t"))
	}
	tw.Flush()
}

// printFields prints label/value pairs, skipping empty values.
func (a *app) printFields(pairs ...string) {
	tw := tabwriter.NewWriter(a.stdout, 0, 0, 2, ' ', 0)
	for i := 0; i+1 < len(pairs); i += 2 {
		if pairs[i+1] != "" {
			fmt.Fprintf(tw, "%s:\t%s\n", pairs[i], oneLine(pairs[i+1]))
		}
	}
	tw.Flush()
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// clock formats milliseconds as m:ss.
func clock(ms int64) string {
	if ms < 0 {
		ms = 0
	}
	s := ms / 1000
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}
