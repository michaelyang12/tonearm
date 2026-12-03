package cli

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/michaelyang12/tonearm/internal/spindle"
)

// toURI turns a Spotify URI or open.spotify.com URL into a URI; ok is false
// for anything else.
func toURI(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "spotify:") {
		return s, len(strings.Split(s, ":")) == 3
	}
	u, err := url.Parse(s)
	if err != nil || u.Host != "open.spotify.com" {
		return "", false
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) >= 2 && strings.HasPrefix(parts[0], "intl-") {
		parts = parts[1:]
	}
	if len(parts) != 2 {
		return "", false
	}
	return "spotify:" + parts[0] + ":" + parts[1], true
}

func uriKind(uri string) string {
	parts := strings.Split(uri, ":")
	if len(parts) != 3 {
		return ""
	}
	return parts[1]
}

type findResult struct {
	Items []struct {
		Type   string `json:"type"`
		URI    string `json:"uri"`
		Name   string `json:"name"`
		Detail string `json:"detail"`
	} `json:"items"`
}

// findOne looks up one playlist or album of the user's by name. An exact
// (case-insensitive) name match wins; otherwise exactly one hit is needed.
func (a *app) findOne(ctx context.Context, kind, name string) (string, error) {
	sp, err := a.spindle()
	if err != nil {
		return "", err
	}
	var res findResult
	if err := sp.JSON(ctx, &res, "find", name, "--type", kind); err != nil {
		var se *spindle.Error
		if errors.As(err, &se) && se.ExitCode == exitNotFound {
			return "", withFix(fmt.Errorf("no %s of yours matches %q", kind, name), "spindle find "+shellQuote(name)+" --type "+kind, "", exitNotFound)
		}
		return "", err
	}
	var exact []string
	for _, it := range res.Items {
		if strings.EqualFold(strings.TrimSpace(it.Name), strings.TrimSpace(name)) {
			exact = append(exact, it.URI)
		}
	}
	switch {
	case len(exact) == 1:
		return exact[0], nil
	case len(exact) == 0 && len(res.Items) == 1:
		return res.Items[0].URI, nil
	case len(res.Items) == 0:
		return "", withFix(fmt.Errorf("no %s of yours matches %q", kind, name), "spindle find "+shellQuote(name)+" --type "+kind, "", exitNotFound)
	}
	var names []string
	for _, it := range res.Items {
		names = append(names, fmt.Sprintf("%s (%s)", it.Name, it.URI))
	}
	return "", withFix(fmt.Errorf("%q matches more than one %s: %s", name, kind, strings.Join(names, "; ")),
		"tonearm play <one of the URIs>", "", exitNotFound)
}

// shellQuote quotes s for a POSIX shell when needed.
func shellQuote(s string) string {
	if s != "" && strings.IndexFunc(s, func(r rune) bool {
		return !(r == '-' || r == '_' || r == '.' || r == '/' || r == ':' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z')
	}) < 0 {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
