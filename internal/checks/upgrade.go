package checks

import (
	"cmp"
	"path"
	"time"

	"kontor/internal/model"
	"kontor/internal/wrkit"
)

// copyLeeway is by how much two copies of one recording may differ.
const copyLeeway = 7 * time.Second

// Shortfalls says why next is not proven to be a better and whole copy of
// old (Z-11): every title of old must be in it, none in lesser quality, one at
// least in better, and its lossless files must not look made from lossy ones.
//
//	old {a mp3, b mp3}   next {a flac, b flac}  ─► nothing
//	old {a mp3, b mp3}   next {a flac}          ─► b is lost
//	old {a flac}         next {a mp3}           ─► a is worse
//
// A title is the same recording, or has the same name, and about the same length.
func Shortfalls(old, next model.AlbumCopy) (out []model.Doubt) {
	_, wasFake := Faked(old.Cuts)
	fake, isFake := Faked(next.Cuts)

	gained, worse, lossless := 0, 0, false
	for i, at := range pairUp(old.Tracks, next.Tracks) {
		track := old.Tracks[i]
		if at < 0 {
			out = append(out, model.Doubt{Kind: model.DoubtLost, Name: calledAs(track)})
			continue
		}
		was, is := songOf(track), songOf(next.Tracks[at])
		switch {
		case better(was, is):
			worse++
			out = append(out, model.Doubt{Kind: model.DoubtWorse, Name: calledAs(track)})
		// Lossless in place of lossless only by name is better too.
		case better(is, was), wasFake && !isFake && isLossless(is.Codec):
			gained++
		}
	}
	if gained == 0 && worse == 0 {
		out = append(out, model.Doubt{Kind: model.DoubtSame})
	}

	for _, track := range next.Tracks {
		lossless = lossless || isLossless(track.Audio.Codec)
	}
	switch {
	case isFake:
		out = append(out, model.Doubt{Kind: model.DoubtFake})
	case lossless && (next.Unmeasured || fake.Measured == 0):
		out = append(out, model.Doubt{Kind: model.DoubtUnmeasured})
	}
	return out
}

// pairUp gives each old track the index of its new one, or -1: first by the
// recording, then by the title, each the closest in length that is free.
func pairUp(old, next []model.Track) []int {
	out := make([]int, len(old))
	for i := range out {
		out[i] = -1
	}

	taken := make([]bool, len(next))
	for _, key := range []func(model.Track) string{recordingOf, titleKeyOf} {
		for i, track := range old {
			if out[i] >= 0 || key(track) == "" {
				continue
			}
			at, apart := -1, copyLeeway
			for n, other := range next {
				d := (track.Length - other.Length).Abs()
				if !taken[n] && key(other) == key(track) && track.Length > 0 && d <= apart {
					at, apart = n, d
				}
			}
			if at >= 0 {
				out[i], taken[at] = at, true
			}
		}
	}
	return out
}

func recordingOf(t model.Track) string { return wrkit.Get(t.Tags, model.TagRecordingID) }

func titleKeyOf(t model.Track) string { return wrkit.TitleKey(wrkit.Get(t.Tags, model.TagTitle)) }

// calledAs names a track: by its title, else its file.
func calledAs(t model.Track) string {
	return cmp.Or(wrkit.Get(t.Tags, model.TagTitle), path.Base(t.Place.Rel))
}

func songOf(t model.Track) Song {
	return Song{Codec: t.Audio.Codec, Bitrate: t.Audio.Bitrate, Rate: t.Audio.SampleRate, Depth: t.Audio.BitDepth}
}
