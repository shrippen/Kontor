package fetch

import (
	"context"
	"errors"
	"log/slog"
	"os/exec"
	"syscall"

	"kontor/internal/drivers/plugin"
	"kontor/internal/model"
	"kontor/internal/services/change"
)

// A plugin may quote the address the owner gave, in its messages and in the
// names of its files, in any spelling. So where that address holds a key,
// only what own finds in an error of the download is stored and logged.

// unshown stands in the log for such a text.
const unshown = "not shown: the address may hold a key"

// hasKey says whether the address of a download has something to cut.
func hasKey(address string) bool { return model.WithoutKeys(address) != address }

// own is what of an error is Kontor's or the system's own words, "" if
// nothing: chosen by the value, never read from the text, which may hold a
// path. "mkdir /staging/1-new: no space left on device" -> "no space left on
// device".
func own(err error) string {
	if known := plugin.Known(err); known != nil {
		return known.Error()
	}
	for _, known := range []error{errNoFiles, change.ErrOccupied, change.ErrUsed, change.ErrLibrary, change.ErrInbox} {
		if errors.Is(err, known) {
			return known.Error()
		}
	}
	var cause syscall.Errno
	if errors.As(err, &cause) {
		return cause.Error()
	}
	return ""
}

// stored is what a download keeps of an error; a page says why it is empty.
func stored(err error, address string) string {
	if hasKey(address) {
		return own(err)
	}
	return short(err.Error())
}

// logged is what the log gets of an error of a download.
func logged(err error, address string) any {
	if !hasKey(address) {
		return err
	}
	if said := own(err); said != "" {
		return said
	}
	return unshown
}

// broken is why a step of Kontor's own failed; the log names the step.
func broken(step string, d model.Download, err error) model.Flaw {
	if !errors.Is(err, context.Canceled) {
		slog.Error(step, "id", d.ID, "err", logged(err, d.URL))
	}
	return model.Flaw{Kind: model.FlawPlugin, Text: stored(err, d.URL)}
}

// pluginFlaw keeps the start of what a plugin said; the driver hid the
// secrets already. With a key in the address the log gets its name, the
// driver's own words and how its program ended, if it did.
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
	if flaw.Text != "" {
		said = append(said, "err", flaw.Text)
	}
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
