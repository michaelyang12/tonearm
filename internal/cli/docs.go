package cli

import "strings"

// Headings in AGENTS.md that NewDocs cuts on. Renaming either in AGENTS.md
// without changing it here breaks docs_test.go.
const (
	// contributingHeading starts the part for people changing tonearm,
	// which agents using an installed binary do not need.
	contributingHeading = "## Working on tonearm itself"
	// trackLookupHeading starts the guide to turning songs into URIs; the
	// station refill prompt carries it, since refills never read AGENTS.md.
	trackLookupHeading = "## Finding a track"
)

// NewDocs builds the docs from the embedded AGENTS.md and SKILL.md.
func NewDocs(agents, skill string) Docs {
	usage, _, _ := strings.Cut(agents, "\n"+contributingHeading)
	return Docs{
		Agents:      usage,
		Skill:       skill,
		TrackLookup: section(usage, trackLookupHeading),
	}
}

// section returns the body under a "## " heading, up to the next one, or ""
// when the heading is missing.
func section(doc, heading string) string {
	_, rest, ok := strings.Cut(doc, "\n"+heading+"\n")
	if !ok {
		return ""
	}
	body, _, _ := strings.Cut(rest, "\n## ")
	return strings.TrimSpace(body)
}
