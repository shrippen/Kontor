package checks

import (
	"cmp"
	"path"
	"strings"
	"time"

	"kontor/internal/model"
	"kontor/internal/wrkit"
)

// copyLeeway is by how much two copies of one recording may differ.
const copyLeeway = 7 * time.Second

// Shortfalls says why next is not proven to be a better and whole copy of
// old (Z-12): every title of old must be in it, none in lesser quality, one at
// least in better, and its lossless files must not look made from lossy ones.
//
//	old {a mp3, b mp3}   next {a flac, b flac}  ─► nothing
//	old {a mp3, b mp3}   next {a flac}          ─► b is lost
//	old {a flac}         next {a mp3}           ─► a is worse
//
// A title is the same recording, or has the same name, and about the same
// length; a guest that may hide a version is warned of (see maybeOther). A
// track of old with a Problem is not whole: its length tells nothing,
// and a whole one counts as better; lesser quality is warned of all the same
// (a damaged FLAC for a whole MP3). For a frayed track of old, one of the same
// quality counts as better.
func Shortfalls(old, next model.AlbumCopy) (out []model.Doubt) {
	_, wasFake := Faked(old.Cuts)
	_, isFake := Faked(next.Cuts)

	gained, worse := 0, 0
	for i, at := range pairUp(old.Tracks, next.Tracks) {
		track := old.Tracks[i]
		if at < 0 {
			out = append(out, model.Doubt{Kind: missed(track), Name: calledAs(track)})
			continue
		}
		if maybeOther(track, next.Tracks[at]) {
			out = append(out, model.Doubt{Kind: model.DoubtOther, Name: calledAs(track)})
		}
		if track.Problem != "" || i < len(old.Frayed) && old.Frayed[i] {
			gained++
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
	return append(out, unsound(next)...)
}

// unsound is why the lossless files of next may be none: each suspect one is
// named, as one is enough to lose by it, and in one line those not measured. A
// quiet one, short or silent, counts so only if fewer others were measured.
func unsound(next model.AlbumCopy) (out []model.Doubt) {
	var blind, quiet []string
	told := 0
	for i, track := range next.Tracks {
		cut := model.Cutoff{}
		if i < len(next.Cuts) {
			cut = next.Cuts[i]
		}
		switch {
		case SharpCut(cut):
			told++
			out = append(out, model.Doubt{Kind: model.DoubtFake, Name: calledAs(track)})
		case !isLossless(track.Audio.Codec):
		case cut.Hz != 0:
			told++
		case i < len(next.Quiet) && next.Quiet[i]:
			quiet = append(quiet, calledAs(track))
		default:
			blind = append(blind, calledAs(track))
		}
	}

	if len(quiet) > told {
		blind = append(blind, quiet...)
	}
	if len(blind) > 0 {
		out = append(out, model.Doubt{Kind: model.DoubtUnmeasured, Name: strings.Join(blind, ", ")})
	}
	return out
}

// missed is how bad it is that no new track pairs with this one: of a file
// whose title nobody can read, only that it may lack.
func missed(t model.Track) model.DoubtKind {
	if t.Problem != "" && wrkit.Get(t.Tags, model.TagTitle) == "" {
		return model.DoubtUnread
	}
	return model.DoubtLost
}

// calledAs names a track: by its title, else its file.
func calledAs(t model.Track) string {
	return cmp.Or(wrkit.Get(t.Tags, model.TagTitle), path.Base(t.Place.Rel))
}

func songOf(t model.Track) Song {
	return Song{Codec: t.Audio.Codec, Bitrate: t.Audio.Bitrate, Rate: t.Audio.SampleRate, Depth: t.Audio.BitDepth}
}
