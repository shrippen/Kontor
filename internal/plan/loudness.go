package plan

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"kontor/internal/model"
	"kontor/internal/wrkit"
)

const (
	// The loudness a gain of R128 leads to, in LUFS, fixed for Opus; it
	// counts gains in 1/256 dB.
	referenceR128   = -23.0
	referenceReplay = -18.0
	stepsR128       = 256
)

// loudnessPrefixes start the names of all loudness tags.
var loudnessPrefixes = []string{"REPLAYGAIN_", "R128_"}

// Gains says which values the tracks get.
type Gains int

const (
	// AlbumGains: each track's own and the album's, for a whole album.
	AlbumGains Gains = iota
	// TrackGains: each track's own only, for a part of an album: values
	// of the album would hold for these tracks alone.
	TrackGains
	// KeepAlbum: each track's own only, and those of the album stay as
	// they are: the album is not known whole.
	KeepAlbum
)

// albumGains are the tags that hold values of the album.
var albumGains = []string{model.TagAlbumGain, model.TagAlbumPeak, model.TagAlbumGainR128}

// The tags follow the specifications:
//
//	ReplayGain 2.0  https://wiki.hydrogenaud.io/index.php?title=ReplayGain_2.0_specification
//	                REPLAYGAIN_*_GAIN "-9.46 dB" to the reference (-18 LUFS there,
//	                loudness_target here), *_PEAK the true peak, 1 = full scale
//	Opus, RFC 7845  section 5.2.1: R128_*_GAIN in Q7.8 to -23 LUFS, and no
//	                REPLAYGAIN_* tags
//
// Loudness is the loudness tags of each track of one album; measured is in
// the order of the tracks. target is the loudness ReplayGain leads to, in
// LUFS. A track gets its own and, with AlbumGains, the album's values, and
// loses every other loudness tag. Silent tracks and those of unknown
// loudness stay as they are; with an unknown one the album has no values.
func Loudness(tracks []model.Track, measured []model.Loudness, target float64, gains Gains) []model.Tags {
	album, hasAlbum := albumLoudness(measured)
	hasAlbum = hasAlbum && gains == AlbumGains
	out := make([]model.Tags, len(tracks))
	for i, track := range tracks {
		own := measured[i]
		if own.Unknown || own.Blocks == 0 || !model.TakesLoudness(track.Place.Rel) {
			continue
		}

		tags := model.Tags{}
		for name := range track.Tags {
			norm := wrkit.NormKey(name)
			kept := gains == KeepAlbum && slices.Contains(albumGains, norm) && takes(track.Audio.Codec, norm)
			if !kept && slices.ContainsFunc(loudnessPrefixes, func(p string) bool { return strings.HasPrefix(norm, p) }) {
				tags[norm] = nil
			}
		}
		if track.Audio.Codec == model.CodecOpus {
			tags[model.TagTrackGainR128] = gainR128(own.LUFS)
			if hasAlbum {
				tags[model.TagAlbumGainR128] = gainR128(album.LUFS)
			}
			out[i] = tags
			continue
		}
		tags[model.TagTrackGain], tags[model.TagTrackPeak] = gain(target, own.LUFS), peak(own.Peak)
		if hasAlbum {
			tags[model.TagAlbumGain], tags[model.TagAlbumPeak] = gain(target, album.LUFS), peak(album.Peak)
		}
		out[i] = tags
	}
	return out
}

// takes says whether a codec has this loudness tag at all: Opus those of R128
// alone.
func takes(codec, tag string) bool {
	return (codec == model.CodecOpus) == (tag == model.TagAlbumGainR128)
}

// albumLoudness is the mean energy of the blocks of all tracks above their
// gates, as beets does it, and the highest peak. A long loud track weighs
// more than a short quiet one. None with an unknown track, or all silent.
func albumLoudness(measured []model.Loudness) (model.Loudness, bool) {
	var out model.Loudness
	var energy float64
	for _, m := range measured {
		if m.Unknown {
			return model.Loudness{}, false
		}
		energy += float64(m.Blocks) * math.Pow(10, m.LUFS/10)
		out.Blocks += m.Blocks
		out.Peak = max(out.Peak, m.Peak)
	}
	if out.Blocks == 0 {
		return model.Loudness{}, false
	}
	out.LUFS = 10 * math.Log10(energy/float64(out.Blocks))
	return out, true
}

// gain is e.g. "-9.46 dB".
func gain(target, lufs float64) []string { return []string{fmt.Sprintf("%.2f dB", target-lufs)} }

// peak is e.g. "0.902080".
func peak(value float64) []string { return []string{fmt.Sprintf("%.6f", value)} }

// gainR128 is the gain as a whole number of Q7.8: -9.46 dB is "-2422".
func gainR128(lufs float64) []string {
	value := math.Round((referenceR128 - lufs) * stepsR128)
	return []string{fmt.Sprintf("%d", int(max(math.MinInt16, min(math.MaxInt16, value))))}
}

// TrackGain is the gain in dB the tags name for a track, to the reference of
// ReplayGain; false without one.
func TrackGain(tags model.Tags) (float64, bool) {
	if text, _ := strings.CutSuffix(wrkit.Get(tags, model.TagTrackGain), "dB"); text != "" {
		gain, err := strconv.ParseFloat(strings.TrimSpace(text), 64)
		return gain, err == nil
	}
	q78, err := strconv.Atoi(wrkit.Get(tags, model.TagTrackGainR128))
	// R128 gains lead to -23 LUFS, those of ReplayGain to -18.
	return float64(q78)/stepsR128 + referenceReplay - referenceR128, err == nil
}
