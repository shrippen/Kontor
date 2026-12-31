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

// JobKinds are the kinds of jobs the page has words for.
func JobKinds() (out []jobs.Kind) {
	for kind := range jobTexts {
		if kind != kindScan && kind != kindDownload {
			out = append(out, kind)
		}
	}
	return out
}

// CountingKinds are the kinds whose progress the page shows.
func CountingKinds() (out []jobs.Kind) {
	for kind, text := range jobTexts {
		if text.progress != nil {
			out = append(out, kind)
		}
	}
	return out
}

// ChoreLink is where the page of the activity sends for a chore, "" nowhere.
func ChoreLink(chore model.Chore) string { return choreLinks[chore] }

// NewsOf is newsOf for the tests.
var NewsOf = newsOf
