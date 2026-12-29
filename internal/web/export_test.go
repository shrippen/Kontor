package web

import (
	"kontor/internal/model"
	"kontor/internal/services/jobs"
)

// QuickLinks are the addresses of all pages and actions the search names
// without a library of audiobooks.
func QuickLinks() (out []string) {
	for _, l := range append(append([]quickLink{}, quickPages...), quickActions...) {
		out = append(out, l.link)
	}
	return out
}

// JobText is how the page of the activity says a kind of job, "" if not at all.
func JobText(kind jobs.Kind) string { return jobTexts[kind].text }

// ChoreLink is where the page of the activity sends for a chore, "" nowhere.
func ChoreLink(chore model.Chore) string { return choreLinks[chore] }
