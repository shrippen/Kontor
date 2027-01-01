package main

// The wiring of what listens to the files: ffmpeg, keyfinder, fpcalc.

import (
	"log/slog"

	"kontor/internal/drivers/acoustid"
	"kontor/internal/drivers/ffmpeg"
	"kontor/internal/drivers/fpcalc"
	"kontor/internal/drivers/keyfinder"
	"kontor/internal/files/audio"
	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/services/albumcare"
	"kontor/internal/services/books"
	"kontor/internal/services/inbox"
	"kontor/internal/services/jobs"
	"kontor/internal/services/library"
	"kontor/internal/services/prepare"
	"kontor/internal/settings"
)

// useSound has the planner find loudness, tempo and key, as far as the settings
// ask for them and the programs are there.
func useSound(prep *prepare.Planner, set settings.Settings) {
	if !set.Loudness && !set.Tempo && !set.Key {
		return
	}
	meter, err := ffmpeg.New(ffmpeg.Program)
	if err != nil {
		slog.Warn("importing without loudness, tempo and key", "err", err)
		return
	}
	if set.Loudness {
		prep.UseMeter(meter)
	}
	if set.Tempo {
		prep.UseTempo(meter)
	}
	if !set.Key {
		return
	}
	finder, err := keyfinder.New(keyfinder.Program, meter)
	if err != nil {
		slog.Warn("importing without the key", "err", err)
		return
	}
	prep.UseKeys(finder)
}

// useLoudness lets albums of the library get their loudness again (Z-04), as
// far as the settings write loudness tags and there is ffmpeg.
func useLoudness(care *albumcare.Service, set settings.Settings, rules plan.TagRules, queue *jobs.Queue) {
	if !set.Loudness {
		return
	}
	meter, err := ffmpeg.New(ffmpeg.Program)
	if err != nil {
		slog.Warn("no loudness is recomputed", "err", err)
		return
	}
	care.UseMeter(meter, set.LoudnessTarget, rules, queue)
}

// useFingerprints hands over what works with them.
func useFingerprints(b *base, lib *library.Service, care *albumcare.Service) {
	usePrinter(lib, care)
	useSoundCheck(lib, b.set, b.acoustID, b.outside)
}

// usePrinter lets the server find the same recording twice (Z-06): local
// only, so it needs no key of AcoustID.
func usePrinter(lib *library.Service, care *albumcare.Service) {
	printer, err := fpcalc.New(fpcalc.Program)
	if err != nil {
		slog.Warn("no doubles are looked for", "err", err)
		return
	}
	lib.UsePrinter(printer)
	care.UseRatings(audio.Rated)
}

// useListening hands over what listens to the files: the player and the measure of
// the highs.
func useListening(lib *library.Service, in *inbox.Service, shelf *books.Service) {
	usePlayer(lib, in, shelf)
	useSpectrum(lib)
}

// useSoundCheck has the tags checked against the sound (#290), as far as the
// settings ask for it and there are both keys and fpcalc.
func useSoundCheck(lib *library.Service, set settings.Settings, ac *acoustid.Client, outside *outsideServices) {
	if !set.CheckSound || ac == nil {
		return
	}
	outside.use(model.ServiceAcoustID, "") // set up, even if fpcalc is missing
	printer, err := fpcalc.New(fpcalc.Program)
	if err != nil {
		slog.Warn("no tags are checked against the sound", "err", err)
		return
	}
	lib.UseSound(printer, ac)
}

// usePlayer lets what browsers cannot play be converted while listened to.
// One player for all: the limit of what is converted at once is for all.
func usePlayer(lib *library.Service, in *inbox.Service, shelf *books.Service) {
	program, err := ffmpeg.New(ffmpeg.Program)
	if err != nil {
		slog.Warn("only what browsers play can be listened to", "err", err)
		return
	}
	player := ffmpeg.NewPlayer(program)
	lib.UsePlayer(player)
	in.UsePlayer(player)
	shelf.UsePlayer(player)
}

// useSpectrum lets the server find lossless files made from lossy ones (Z-10)
// and hear how a file ends that may be cut (E-13).
func useSpectrum(lib *library.Service) {
	spectrum, err := ffmpeg.New(ffmpeg.Program)
	if err != nil {
		slog.Warn("no files made from lossy ones are looked for, no ends heard", "err", err)
		return
	}
	lib.UseSpectrum(spectrum)
	lib.UseEars(spectrum)
}

// useFingerprint has the planner ask AcoustID by the sound of the files, as far
// as the settings ask for it and there are both keys and fpcalc.
func useFingerprint(prep *prepare.Planner, set settings.Settings, ac *acoustid.Client, outside *outsideServices) {
	if !set.Fingerprint || ac == nil {
		return
	}
	outside.use(model.ServiceAcoustID, "") // set up, even if fpcalc is missing
	printer, err := fpcalc.New(fpcalc.Program)
	if err != nil {
		slog.Warn("searching without fingerprints", "err", err)
		return
	}
	prep.UseFingerprint(printer, ac)
}
