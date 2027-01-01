package checks

import (
	"cmp"
	"slices"
)

// Albums that are there twice (Z-08): one whose every recording another album
// holds as well may go; of the two the better one stays.
//
//	A {1 2 3} flac    B {1 2 3} mp3     ─► B goes, A is lossless
//	A {1 2 3}         B {1 2 3 4}       ─► A goes, B holds more
//	A {1 2 3}         B {1 2 4}         ─► nothing: neither holds the other
//
// A lossless one that looks made from a lossy file never pushes out another
// lossless one by itself, nor a lossy one by its format: the owner chooses.
// Which of two stays: the undamaged one, then the one that holds more, the complete one, lossless before
// lossy, more bits, then a studio album before a compilation; else the owner says,
// also where the one to go has a title in a better version. A title that lacks
// only its last moment is no damage: of equals the whole one stays, and where
// more would speak for the frayed one, the owner says.
// One that lies in a larger one of lesser quality, or a studio album in a larger
// compilation, gets no proposal: it is likely there on purpose.

// Release is an album as the rule sees it, all its folders together.
type Release struct {
	Songs       []Song
	Expected    int // tracks it should have; 0: the tags do not say
	Compilation bool
	Barred      Bar  // why it takes no part, or ""
	Damaged     bool // a file of it is known to be damaged
	Left        bool // a half written file of Kontor lies in it: its folder cannot go
	Doubted     bool // its lossless files look made from lossy ones (Z-10)
}

// Song is one audio file of a release.
type Song struct {
	Sound   int // which recording it is, from 1; 0: no other file has it
	Unheard Bar // why its sound is not known, or ""
	Codec   string
	Bitrate int // kbit/s, 0: unknown
	Rate    int // sample rate, 0: unknown
	Depth   int // bit depth, 0: unknown or lossy
	Damaged bool
	Frayed  bool // it lacks only its last moment: worse than whole, not Damaged
}

// Bar is why two albums that look alike get no proposal; the texts are
// twice.bar.<bar>.
type Bar string

const (
	NoBar      Bar = ""
	BarNoPrint Bar = "noprint" // a title of one has no fingerprint
	BarUnread  Bar = "unread"  // a title of one cannot be read
	BarBootleg Bar = "bootleg"
	BarParts   Bar = "parts"    // not sure that the folders are one album
	BarNested  Bar = "nested"   // another album lies inside
	BarShut    Bar = "shut"     // a folder of it may not be readable
	BarLeft    Bar = "leftover" // a half written file of Kontor lies in it
	BarChanged Bar = "changed"  // the files are not as the catalogue has them
	BarBetter  Bar = "better"   // the larger one is of lesser quality
	BarStudio  Bar = "studio"   // a studio album inside a larger compilation
	BarDamaged Bar = "damaged"  // the one that would stay is damaged
	BarLink    Bar = "link"     // a folder of one is, or holds, a link
	BarDoubted Bar = "doubted"  // the larger one looks made from lossy files (Z-10)
)

// Why is the step of the rule that decided; the texts are twice.why.<why>.
type Why string

const (
	ByOwner    Why = "owner" // nothing tells them apart: the owner chooses
	ByMore     Why = "more"
	ByWhole    Why = "whole"
	ByLossless Why = "lossless"
	ByDepth    Why = "depth"
	ByRate     Why = "rate"
	ByBitrate  Why = "bitrate"
	ByStudio   Why = "studio"
	ByDamage   Why = "damage"
	ByFrayed   Why = "frayed"
)

// Spare is a release that may go because another holds all of it.
type Spare struct {
	Gone, Stays int // indexes into the releases
	Why         Why
	Either      bool // the other way round leaves nothing missing either
}

// Blocked is a release that would be spare, were it not for a bar.
type Blocked struct {
	Album, Other int
	Bar          Bar
}

// Spares pairs every release that another one holds with the best of those.
func Spares(releases []Release) (spares []Spare, blocked []Blocked) {
	sounds, holders := soundsOf(releases)
	covers := func(a, b int) bool { return covers(releases[a], sounds[a], releases[b], sounds[b]) }
	var mutual []Blocked // of two that hold each other, told at the end
	var later []Spare    // equals of a later one only, told at the end too

	for x := range releases {
		var others []int
		for sound := range sounds[x] {
			others = append(others, holders[sound]...)
		}
		slices.Sort(others)
		others = slices.DeleteFunc(slices.Compact(others), func(y int) bool { return y == x || !covers(y, x) })
		if len(others) == 0 {
			continue
		}

		bar := func(y int) Bar {
			own := barOf(releases[x], releases[y])
			switch {
			case own != NoBar:
				return own
			case releases[x].Left:
				return BarLeft
			case releases[y].Damaged:
				return BarDamaged
			// The sound one is doubted: neither goes.
			case releases[x].Damaged && covers(x, y) && outshines(releases[y], releases[x]):
				return BarDamaged
			case covers(x, y):
				return NoBar
			case outshines(releases[y], releases[x]):
				return BarDoubted
			case releases[x].Damaged:
				return NoBar
			}
			return lesser(releases[x], releases[y])
		}
		barred := func(y int) bool { return bar(y) != NoBar }
		if !slices.ContainsFunc(others, func(y int) bool { return !barred(y) }) {
			// One that holds more is a case of x alone, whatever comes first.
			at := slices.IndexFunc(others, func(y int) bool { return !covers(x, y) })
			if at < 0 {
				// Among copies the sound one says why none goes.
				at = slices.IndexFunc(others, func(y int) bool { return !releases[y].Damaged })
			}
			other := others[max(at, 0)]
			found := Blocked{Album: x, Other: other, Bar: bar(other)}
			if covers(x, other) {
				mutual = append(mutual, found)
			} else {
				blocked = append(blocked, found)
			}
			continue
		}
		switch spare, when := best(x, slices.DeleteFunc(others, barred), releases, covers); when {
		case spareNow:
			spares = append(spares, spare)
		case spareLater:
			later = append(later, spare)
		}
	}
	spares = offerEquals(later, spares)
	return spares, tellMutual(mutual, spares, blocked)
}

// tellMutual adds the barred pairs of copies, but none of an album that is
// told already, as where the damaged one goes for the sound one.
func tellMutual(mutual []Blocked, spares []Spare, blocked []Blocked) []Blocked {
	told := map[int]bool{}
	for _, s := range spares {
		told[s.Gone], told[s.Stays] = true, true
	}
	for _, b := range blocked {
		told[b.Album], told[b.Other] = true, true
	}
	for _, b := range mutual {
		if !told[b.Album] {
			blocked = append(blocked, b)
			told[b.Album], told[b.Other] = true, true
		}
	}
	slices.SortStableFunc(blocked, func(a, b Blocked) int { return cmp.Compare(a.Album, b.Album) })
	return blocked
}

// soundsOf counts the recordings of each release, and lists the releases that
// hold each.
func soundsOf(releases []Release) (sounds []map[int]int, holders map[int][]int) {
	sounds, holders = make([]map[int]int, len(releases)), map[int][]int{}
	for i, r := range releases {
		sounds[i] = map[int]int{}
		for _, song := range r.Songs {
			if song.Sound != 0 {
				sounds[i][song.Sound]++
			}
		}
		for sound := range sounds[i] {
			holders[sound] = append(holders[sound], i)
		}
	}
	return sounds, holders
}

// covers says whether a holds every recording of b, as often as b does. Songs of
// b without a known sound leave that open: they count as held, so that the bar
// can be told.
func covers(a Release, has map[int]int, b Release, wants map[int]int) bool {
	heard := 0
	for _, n := range wants {
		heard += n
	}
	silent := 0
	for _, song := range b.Songs {
		if song.Unheard != NoBar {
			silent++
		}
	}
	if heard == 0 || heard+silent != len(b.Songs) || len(a.Songs) < len(b.Songs) {
		return false
	}
	for sound, n := range wants {
		if has[sound] < n {
			return false
		}
	}
	return true
}

// barOf is why x may not go for y.
func barOf(x, y Release) Bar {
	if bar := cmp.Or(x.Barred, y.Barred); bar != NoBar {
		return bar
	}
	for _, song := range slices.Concat(x.Songs, y.Songs) {
		if song.Unheard != NoBar {
			return song.Unheard
		}
	}
	return NoBar
}

// lesser is why x stays though y holds more.
func lesser(x, y Release) Bar {
	switch {
	case hasBetter(x, y):
		return BarBetter
	case studio(x) > studio(y):
		return BarStudio
	}
	return NoBar
}

// TakesBetter says whether a damaged release that goes holds a sound title in a
// better version than the one that stays.
func TakesBetter(gone, stays Release) bool {
	if !gone.Damaged {
		return false
	}
	gone.Songs = slices.DeleteFunc(slices.Clone(gone.Songs), func(s Song) bool { return s.Damaged })
	return hasBetter(gone, stays)
}

// bitrateLeeway is by how many percent a lossy file must have more bitrate to
// count as the better one: 192 against 185 kbit/s is the same.
const bitrateLeeway = 10

// hasBetter says whether a has a recording in a better version than b has it.
//
//	a {1 flac, 2 mp3}   b {1 mp3, 2 flac} ─► a has 1 better, b has 2 better
func hasBetter(a, b Release) bool {
	return slices.ContainsFunc(a.Songs, func(s Song) bool {
		return s.Sound != 0 && slices.ContainsFunc(b.Songs, func(t Song) bool { return t.Sound == s.Sound && better(s, t) })
	})
}

// better compares two files of one recording: lossless beats lossy, then whole
// beats frayed, then bits and sample rate, or the bitrate of two lossy ones.
func better(s, t Song) bool {
	lossless := isLossless(s.Codec)
	if lossless != isLossless(t.Codec) {
		return lossless
	}
	if s.Frayed != t.Frayed {
		return t.Frayed
	}
	if lossless {
		return t.Depth > 0 && s.Depth > t.Depth || t.Rate > 0 && s.Rate > t.Rate
	}
	return t.Bitrate > 0 && s.Bitrate*100 > t.Bitrate*(100+bitrateLeeway)
}

// offerEquals adds, for each album that may go for a later equal only and is
// not offered to go by now, that pair: the later one may have gone elsewhere.
func offerEquals(later, spares []Spare) []Spare {
	for _, spare := range later {
		offered := slices.ContainsFunc(spares, func(s Spare) bool { return s.Gone == spare.Gone || s.Either && s.Stays == spare.Gone })
		if !offered {
			spares = append(spares, spare)
		}
	}
	slices.SortStableFunc(spares, func(a, b Spare) int { return cmp.Compare(a.Gone, b.Gone) })
	return spares
}

// offer says when best's spare is told.
type offer int

const (
	noSpare offer = iota
	spareNow
	spareLater // an equal that stands later: its own turn tells the pair
)

// best is the spare x gets among the releases that hold it: the best one that beats
// it, else the first that nothing tells apart from it. Of such equals the later
// ones are spare, so that each pair is told once; see offerEquals for the rest.
func best(x int, others []int, releases []Release, covers func(a, b int) bool) (Spare, offer) {
	out := Spare{Gone: x, Stays: -1}
	for _, y := range others {
		why, order := judge(releases[y], releases[x], covers(y, x), covers(x, y))
		if order <= 0 {
			continue
		}
		either := covers(x, y) && !oneWay(why) && !releases[y].Left
		if out.Stays >= 0 {
			// Of two as good, one that holds more: that offers to remove no other.
			_, better := judge(releases[y], releases[out.Stays], covers(y, out.Stays), covers(out.Stays, y))
			if better < 0 || better == 0 && (either || !out.Either) {
				continue
			}
		}
		out.Stays, out.Why, out.Either = y, why, either
	}
	if out.Stays >= 0 {
		return out, spareNow
	}

	// others is sorted: the first equal is the earliest.
	for _, y := range others {
		if _, order := judge(releases[y], releases[x], covers(y, x), covers(x, y)); order != 0 {
			continue
		}
		spare := Spare{Gone: x, Stays: y, Why: ByOwner, Either: covers(x, y) && !releases[y].Left}
		if y > x {
			return spare, spareLater
		}
		return spare, spareNow
	}
	return Spare{}, noSpare
}

// oneWay says whether the step tells one apart as the worse, so that the other
// never goes instead.
func oneWay(why Why) bool { return why == ByDamage || why == ByFrayed }

// judge says which of two stays: above 0 a, below 0 b, 0 either. aHolds says
// that a holds all of b.
func judge(a, b Release, aHolds, bHolds bool) (Why, int) {
	why, order := rank(a, b, aHolds, bHolds)
	// No whole one goes by itself for one with more frayed titles.
	frays := why != ByDamage && order*cmp.Compare(frayed(a), frayed(b)) > 0
	if frays || order > 0 && outshines(a, b) || order < 0 && outshines(b, a) {
		return ByOwner, 0
	}
	return why, order
}

// outshines says whether fake looks made from lossy files and lossless does not
// while it has lossless ones: that never goes by itself.
func outshines(fake, lossless Release) bool {
	return fake.Doubted && !lossless.Doubted && keeps(lossless) > 0
}

// rank is judge by the properties alone.
func rank(a, b Release, aHolds, bHolds bool) (Why, int) {
	// A sound one never goes for a damaged one.
	if a.Damaged != b.Damaged {
		if b.Damaged {
			return ByDamage, 1
		}
		return ByDamage, -1
	}
	if aHolds != bHolds {
		if aHolds {
			return ByMore, 1
		}
		return ByMore, -1
	}
	for _, step := range []struct {
		why   Why
		order int
	}{
		{ByWhole, cmp.Compare(whole(a), whole(b))},
		{ByLossless, cmp.Compare(keeps(a), keeps(b))},
		{ByDepth, ofLossless(a, b, func(s Song) int { return s.Depth })},
		{ByRate, ofLossless(a, b, func(s Song) int { return s.Rate })},
		{ByBitrate, bitrates(a, b)},
		{ByStudio, cmp.Compare(studio(a), studio(b))},
		{ByFrayed, cmp.Compare(frayed(b), frayed(a))},
	} {
		if step.order == 0 {
			continue
		}
		// Lossless only by its format: that does not beat a lossy one.
		if ofSound(step.why) && doubted(a, b, step.order) {
			return ByOwner, 0
		}
		// Both hold the same: one with a better version of a title does not go
		// by itself.
		if step.order > 0 && hasBetter(b, a) || step.order < 0 && hasBetter(a, b) {
			return ByOwner, 0
		}
		return step.why, step.order
	}
	return ByOwner, 0
}

// frayed counts the files that lack their last moment.
func frayed(r Release) (n int) {
	for _, s := range r.Songs {
		if s.Frayed {
			n++
		}
	}
	return n
}

// ofSound says whether a step trusts what the format claims.
func ofSound(why Why) bool { return why == ByLossless || why == ByDepth || why == ByRate }

// doubted says whether the one order prefers is doubted and the other is not.
func doubted(a, b Release, order int) bool {
	if order < 0 {
		a, b = b, a
	}
	return a.Doubted && !b.Doubted
}

// whole is 0 for an album its tags call incomplete.
func whole(r Release) int {
	if r.Expected > len(r.Songs) {
		return 0
	}
	return 1
}

// keeps ranks how much of the sound is kept: 2 all lossless, 1 some, 0 none.
func keeps(r Release) int {
	n := 0
	for _, s := range r.Songs {
		if isLossless(s.Codec) {
			n++
		}
	}
	switch n {
	case 0:
		return 0
	case len(r.Songs):
		return 2
	}
	return 1
}

// ofLossless compares a value of two lossless releases, the lowest of each; 0
// where one does not say.
func ofLossless(a, b Release, value func(Song) int) int {
	if keeps(a) != 2 || keeps(b) != 2 {
		return 0
	}
	low := func(r Release) int {
		out := value(r.Songs[0])
		for _, s := range r.Songs {
			out = min(out, value(s))
		}
		return out
	}
	if low(a) == 0 || low(b) == 0 {
		return 0
	}
	return cmp.Compare(low(a), low(b))
}

// bitrates compares the mean bitrate of two lossy releases; 0 where one does not
// say.
func bitrates(a, b Release) int {
	if keeps(a) != 0 || keeps(b) != 0 {
		return 0
	}
	mean := func(r Release) int {
		sum := 0
		for _, s := range r.Songs {
			if s.Bitrate == 0 {
				return 0
			}
			sum += s.Bitrate
		}
		return sum / len(r.Songs)
	}
	if mean(a) == 0 || mean(b) == 0 {
		return 0
	}
	return cmp.Compare(mean(a), mean(b))
}

func studio(r Release) int {
	if r.Compilation {
		return 0
	}
	return 1
}
