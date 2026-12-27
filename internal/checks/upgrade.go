package checks

import (
	"cmp"
	"path"
	"regexp"
	"strconv"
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
// length. A track of old with a Problem is not whole: its length tells nothing,
// and a whole one counts as better; lesser quality is warned of all the same
// (a damaged FLAC for a whole MP3).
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
		if otherRecording(track, next.Tracks[at]) {
			out = append(out, model.Doubt{Kind: model.DoubtOther, Name: calledAs(track)})
		}
		if track.Problem != "" {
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
// named, as one is enough to lose by it, and in one line those not measured.
func unsound(next model.AlbumCopy) (out []model.Doubt) {
	var blind []string
	for i, track := range next.Tracks {
		cut := model.Cutoff{}
		if i < len(next.Cuts) {
			cut = next.Cuts[i]
		}
		switch {
		case SharpCut(cut):
			out = append(out, model.Doubt{Kind: model.DoubtFake, Name: calledAs(track)})
		case cut.Hz == 0 && isLossless(track.Audio.Codec):
			blind = append(blind, calledAs(track))
		}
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

// otherRecording says whether both know their recording and these differ.
func otherRecording(a, b model.Track) bool {
	return recordingOf(a) != "" && recordingOf(b) != "" && recordingOf(a) != recordingOf(b)
}

// pairUp gives each old track the index of its new one, or -1: the whole tracks
// first, then the spoiled ones, so that these take no place from them; last, for
// a file without tags, by its name or number.
func pairUp(old, next []model.Track) []int {
	out := make([]int, len(old))
	var whole, spoiled []int
	for i, track := range old {
		out[i] = -1
		if track.Problem == "" {
			whole = append(whole, i)
		} else {
			spoiled = append(spoiled, i)
		}
	}

	taken := make([]bool, len(next))
	for _, group := range [][]int{whole, spoiled} {
		pairKeyed(old, next, group, out, taken)
	}

	for _, i := range spoiled {
		if out[i] >= 0 || missed(old[i]) != model.DoubtUnread {
			continue
		}
		if at := byFileName(old[i], next, taken); at >= 0 {
			out[i], taken[at] = at, true
		}
	}
	return out
}

// pairKeyed pairs these old tracks: first by the recording, then by the title,
// each with the closest in length that is free.
func pairKeyed(old, next []model.Track, group, out []int, taken []bool) {
	for _, key := range []func(model.Track) string{recordingOf, titleKeyOf} {
		for _, i := range group {
			if out[i] >= 0 || key(old[i]) == "" {
				continue
			}
			if at := closestCopy(old[i], next, taken, key); at >= 0 {
				out[i], taken[at] = at, true
			}
		}
	}
}

// closestCopy gives the free new track of the same key that is closest in length,
// or -1.
func closestCopy(t model.Track, next []model.Track, taken []bool, key func(model.Track) string) int {
	at, apart := -1, copyLeeway
	for n, other := range next {
		if taken[n] || key(other) != key(t) {
			continue
		}
		d := (t.Length - other.Length).Abs()
		if t.Problem != "" {
			d = 0 // its length tells nothing
		} else if t.Length <= 0 {
			continue
		}
		if d <= apart {
			at, apart = n, d
		}
	}
	return at
}

// numberedName splits a name as the path rules write it, "1.02 - Fog" or
// "1-02 Fog", into disc, number and the rest; "Track 02" has no rest.
var numberedName = regexp.MustCompile(`(?i)^(?:track)?[ _]*(?:(\d{1,2})[.-])?(\d{1,3})(?:[ ._-]+|$)(.*)$`)

// byFileName gives the new track a file without tags stands for, or -1: the one
// its name tells; a name of numbers only, the single one of that disc and number.
func byFileName(t model.Track, next []model.Track, taken []bool) int {
	name := strings.TrimSuffix(path.Base(t.Place.Rel), path.Ext(t.Place.Rel))
	disc, number := "", ""
	if parts := numberedName.FindStringSubmatch(name); parts != nil {
		disc, number, name = parts[1], parts[2], parts[3]
	}

	var found []int
	for n, other := range next {
		same := isNamed(name, other)
		if name == "" {
			same = sameNumber(number, wrkit.Get(other.Tags, model.TagTrack)) &&
				(disc == "" || sameNumber(disc, cmp.Or(wrkit.Get(other.Tags, model.TagDisc), "1")))
		}
		if same && !taken[n] {
			found = append(found, n)
		}
	}
	if len(found) != 1 {
		return -1
	}
	return found[0]
}

// isNamed says whether a file name, without its numbers, is the title of a
// track, alone or behind its artist: "Fog", "AC_DC - Fog".
func isNamed(name string, t model.Track) bool {
	want := titleKeyOf(t)
	if want == "" {
		return false
	}
	if titleKey(name) == want {
		return true
	}

	artist, title, ok := strings.Cut(name, " - ")
	return ok && wrkit.TitleKey(artist) == wrkit.TitleKey(wrkit.Get(t.Tags, model.TagArtist)) && titleKey(title) == want
}

// sameNumber compares "02" of a file name with the tag "2" or "2/12".
func sameNumber(name, tag string) bool {
	tag, _, _ = strings.Cut(tag, "/")
	a, errName := strconv.Atoi(name)
	b, errTag := strconv.Atoi(tag)
	return errName == nil && errTag == nil && a == b
}

func recordingOf(t model.Track) string { return wrkit.Get(t.Tags, model.TagRecordingID) }

func titleKeyOf(t model.Track) string { return titleKey(wrkit.Get(t.Tags, model.TagTitle)) }

func titleKey(title string) string { return wrkit.TitleKey(wrkit.BareTitle(title)) }

// calledAs names a track: by its title, else its file.
func calledAs(t model.Track) string {
	return cmp.Or(wrkit.Get(t.Tags, model.TagTitle), path.Base(t.Place.Rel))
}

func songOf(t model.Track) Song {
	return Song{Codec: t.Audio.Codec, Bitrate: t.Audio.Bitrate, Rate: t.Audio.SampleRate, Depth: t.Audio.BitDepth}
}
