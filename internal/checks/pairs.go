package checks

import (
	"cmp"
	"path"
	"regexp"
	"strconv"
	"strings"

	"kontor/internal/model"
	"kontor/internal/wrkit"
)

// pairUp gives each old track of a replacement the index of its new one, or -1:
// the whole tracks first, then the spoiled ones, so that these take no place
// from them.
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
		pairNamed(old, next, group, out, taken)
	}
	return out
}

// pairKeyed pairs these old tracks, each with the closest in length that is
// free: by the recording, by the same title, without a guest that hides
// nothing, and only then without one that may hide a version.
func pairKeyed(old, next []model.Track, group, out []int, taken []bool) {
	for _, key := range []func(model.Track) string{recordingOf, wholeKeyOf, titleKeyOf, versionKeyOf, looseKeyOf} {
		// Each key is worked out once, not per pair.
		free := map[string][]int{}
		for n, track := range next {
			if !taken[n] {
				free[key(track)] = append(free[key(track)], n)
			}
		}

		for _, i := range group {
			if out[i] >= 0 || key(old[i]) == "" {
				continue
			}
			if at := closestCopy(old[i], next, free[key(old[i])], taken); at >= 0 {
				out[i], taken[at] = at, true
			}
		}
	}
}

// pairNamed pairs the files without a title by their name or number.
func pairNamed(old, next []model.Track, group, out []int, taken []bool) {
	for _, i := range group {
		if out[i] >= 0 || wrkit.Get(old[i].Tags, model.TagTitle) != "" {
			continue
		}
		// With the guest it names first, then without.
		for _, key := range []func(string) string{guestFileKey, fileKey} {
			if at := byFileName(old[i], next, taken, key); at >= 0 {
				out[i], taken[at] = at, true
				break
			}
		}
	}
}

// closestCopy gives the one of these new tracks that is free and closest in
// length, or -1.
func closestCopy(t model.Track, next []model.Track, among []int, taken []bool) int {
	at, apart := -1, copyLeeway
	for _, n := range among {
		if taken[n] || !fits(t, next[n]) {
			continue
		}
		if d := (t.Length - next[n].Length).Abs(); d <= apart || t.Problem != "" {
			at, apart = n, min(d, apart)
		}
	}
	return at
}

// fits says whether the lengths allow two copies of one title; that of a
// spoiled file tells nothing.
func fits(old, next model.Track) bool {
	return old.Problem != "" || old.Length > 0 && (old.Length-next.Length).Abs() <= copyLeeway
}

// numberedName splits a name as the path rules write it, "1.02 - Fog" or
// "1-02 Fog", into disc, number and the rest; "Track 02" has no rest.
var numberedName = regexp.MustCompile(`(?i)^(?:track)?[ _]*(?:(\d{1,2})[.-])?(\d{1,3})(?:[ ._-]+|$)(.*)$`)

// byFileName gives the new track a file without a title stands for, or -1: the
// one its name tells; a name of numbers only, the single one of that disc and
// number.
func byFileName(t model.Track, next []model.Track, taken []bool, key func(string) string) int {
	name := strings.TrimSuffix(path.Base(t.Place.Rel), path.Ext(t.Place.Rel))
	disc, number := "", ""
	if parts := numberedName.FindStringSubmatch(name); parts != nil {
		disc, number, name = parts[1], parts[2], parts[3]
	}

	var found []int
	for n, other := range next {
		same := isNamed(name, other, key)
		if name == "" {
			same = sameNumber(number, wrkit.Get(other.Tags, model.TagTrack)) &&
				(disc == "" || sameNumber(disc, cmp.Or(wrkit.Get(other.Tags, model.TagDisc), "1")))
		}
		if same && !taken[n] && fits(t, other) {
			found = append(found, n)
		}
	}
	if len(found) != 1 {
		return -1
	}
	return found[0]
}

// isNamed says whether a file name, without its numbers, is the title of a
// track, alone or behind its artist: "Fog", "AC_DC - Fog". Accents are left
// out, as path rules may replace them.
func isNamed(name string, t model.Track, key func(string) string) bool {
	title := wrkit.Get(t.Tags, model.TagTitle)
	if title == "" {
		return false
	}
	is := key(name)
	return is == key(title) || is == key(wrkit.Get(t.Tags, model.TagArtist)+" - "+title)
}

func guestFileKey(name string) string { return wrkit.FoldedKey(wrkit.GuestKey(name)) }

func fileKey(name string) string { return wrkit.FoldedKey(wrkit.BareTitle(name)) }

// sameNumber compares "02" of a file name with the tag "2" or "2/12".
func sameNumber(name, tag string) bool {
	tag, _, _ = strings.Cut(tag, "/")
	a, errName := strconv.Atoi(name)
	b, errTag := strconv.Atoi(tag)
	return errName == nil && errTag == nil && a == b
}

func recordingOf(t model.Track) string { return wrkit.Get(t.Tags, model.TagRecordingID) }

func wholeKeyOf(t model.Track) string { return wrkit.GuestKey(wrkit.Get(t.Tags, model.TagTitle)) }

func titleKeyOf(t model.Track) string {
	return wrkit.TitleKey(wrkit.BareTitle(wrkit.Get(t.Tags, model.TagTitle)))
}

func versionKeyOf(t model.Track) string { return guestless(t, wrkit.GuestToDash) }

func looseKeyOf(t model.Track) string { return guestless(t, wrkit.GuestToBracket) }

func guestless(t model.Track, end wrkit.GuestEnd) string {
	return wrkit.TitleKey(wrkit.LooseTitle(wrkit.Get(t.Tags, model.TagTitle), end))
}

func hasGuest(t model.Track) bool {
	return titleKeyOf(t) != wrkit.TitleKey(wrkit.Get(t.Tags, model.TagTitle))
}

// maybeOther says whether two paired tracks may be different recordings: both
// know theirs and these differ; or one does not, and the titles name different
// guests, or are the same only without one that may hide a version.
func maybeOther(old, next model.Track) bool {
	if recordingOf(old) != "" && recordingOf(next) != "" {
		return recordingOf(old) != recordingOf(next)
	}
	if wrkit.Get(old.Tags, model.TagTitle) == "" || wholeKeyOf(old) == wholeKeyOf(next) {
		return false
	}
	return titleKeyOf(old) != titleKeyOf(next) || hasGuest(old) && hasGuest(next)
}
