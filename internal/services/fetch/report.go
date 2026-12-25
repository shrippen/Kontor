package fetch

import (
	"context"
	"errors"
	"log/slog"
	"os/exec"

	"kontor/internal/model"
)

// A plugin may quote the address the owner gave, in its messages and in the
// names of its files, in any spelling. So where that address holds a key, no
// text of an error of the download is stored or logged.

// unshown stands in the log for such a text.
const unshown = "not shown: the address may hold a key"

// hasKey says whether the address of a download has something to cut.
func hasKey(address string) bool { return model.WithoutKeys(address) != address }

// stored is what a download keeps of an error; a page says why it is empty.
func stored(err error, address string) string {
	if hasKey(address) {
		return ""
	}
	return short(err.Error())
}

// logged is what the log gets of an error of a download.
func logged(err error, address string) any {
	if hasKey(address) {
		return unshown
	}
	return err
}

// pluginFlaw keeps the start of what a plugin said; the driver hid the
// secrets already. With a key in the address only its name is logged, and
// how its program ended, if it did.
func pluginFlaw(err error, name, address string) model.Flaw {
	flaw := model.Flaw{Kind: model.FlawPlugin, Text: stored(err, address)}
	if errors.Is(err, context.Canceled) {
		return flaw
	}
	if !hasKey(address) {
		slog.Warn("a plugin failed", "err", flaw.Text)
		return flaw
	}

	said := []any{"plugin", name}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		said = append(said, "ended", exit.String())
	}
	slog.Warn("a plugin failed", said...)
	return flaw
}

// forgetKeys cuts the address of a download that needs it no more. Texts
// stored before they were dropped at once may quote the key: they go too.
func forgetKeys(d *model.Download) {
	if !hasKey(d.URL) {
		return
	}
	for i := range d.Note.Reasons {
		d.Note.Reasons[i].Text = ""
	}
	d.URL = model.WithoutKeys(d.URL)
}
