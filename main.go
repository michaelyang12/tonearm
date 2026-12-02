package main

import (
	_ "embed"
	"os"
	"strings"

	"github.com/michaelyang12/tonearm/internal/cli"
)

var (
	//go:embed AGENTS.md
	agents string
	//go:embed SKILL.md
	skill string
)

// contributing starts the part of AGENTS.md for people changing tonearm,
// which agents using an installed binary do not need.
const contributing = "\n## Working on tonearm itself"

var docs = cli.Docs{Agents: usage(agents), Skill: skill}

func usage(s string) string {
	before, _, _ := strings.Cut(s, contributing)
	return before
}

func main() {
	os.Exit(cli.Execute(docs))
}
