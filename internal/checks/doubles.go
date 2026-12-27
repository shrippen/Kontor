package checks

import (
	"cmp"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"math/bits"
	"slices"
	"strings"
	"time"

	"kontor/internal/model"
)

// Finding the same recording in other files (Z-06) without comparing each
// with each:
//
//	prints in order of length, a part of them at a time
//	every 2nd value of a print (picked by the value itself) ─► sorted index
//	prints of about one length sharing 3 such values       ─► candidates
//	candidates whose bits differ in less than a fifth      ─► one group
//
// The next part keeps the prints of the last one that are about as long as
// those still to come, so none of a length is missed. Measured with Chromaprint: two encodings of a recording differ in under 5 %
// of the bits, two recordings in about 45 %.
const (
	// sameLength is how far the lengths of one recording may be apart.
	sameLength = 7 * time.Second
	// keyMix and keyBits pick half of the values as keys.
	keyMix  = 2654435761
	keyBits = 31
	// sharedKeys makes two prints candidates.
	sharedKeys = 3
	// commonKey is a value of so many prints that it says nothing, e.g. silence.
	commonKey = 200
	// maxDiffer is the share of differing bits of the same recording.
	maxDiffer = 0.2
	// minOverlap is how much of the shorter print must lie over the other.
	minOverlap = 0.6
	// partSize is how many new prints are compared at once: it bounds the
	// memory, to about 130 MB of the process for 150,000 titles.
	partSize = 10_000
)

// Doubler finds the same recording among prints that are added one by one.
type Doubler struct {
	size  int
	part  []model.Print // those compared now, in order of length
	old   int           // how many of part were compared before
	first int           // the number of part[0] among all added

	// Of all added prints: who they are, and the group of each.
	files  []doubled
	parent []int
}

type doubled struct {
	folder, name string
	sum          [sha256.Size]byte // of its items
}

// NewDoubler returns an empty one.
func NewDoubler() *Doubler { return &Doubler{size: partSize} }

// Add takes the next print; it must not be shorter than the one before.
func (d *Doubler) Add(p model.Print) {
	data := make([]byte, 0, 4*len(p.Items))
	for _, item := range p.Items {
		data = binary.LittleEndian.AppendUint32(data, item)
	}
	d.parent = append(d.parent, len(d.files))
	d.files = append(d.files, doubled{p.Folder, p.Name, sha256.Sum256(data)})

	d.part = append(d.part, p)
	if len(d.part)-d.old >= d.size {
		d.compare()
		d.drop(p.Length - sameLength)
	}
}

// drop forgets the items of the prints shorter than this.
func (d *Doubler) drop(shortest time.Duration) {
	n, _ := slices.BinarySearchFunc(d.part, shortest, func(p model.Print, l time.Duration) int { return cmp.Compare(p.Length, l) })
	kept := copy(d.part, d.part[n:])
	clear(d.part[kept:])
	d.part, d.old, d.first = d.part[:kept], kept, d.first+n
}

func (d *Doubler) find(i int) int {
	for d.parent[i] != i {
		d.parent[i] = d.parent[d.parent[i]]
		i = d.parent[i]
	}
	return i
}

// compare joins the groups of the prints of the part that sound the same.
func (d *Doubler) compare() {
	pairs := candidates(d.part, d.old)
	for i := 0; i < len(pairs); {
		n := 1
		for i+n < len(pairs) && pairs[i+n] == pairs[i] {
			n++
		}
		a, b := int(pairs[i]>>32), int(uint32(pairs[i]))
		i += n
		if n < sharedKeys || d.find(d.first+a) == d.find(d.first+b) || !sameSound(d.part[a].Items, d.part[b].Items) {
			continue
		}
		d.parent[d.find(d.first+b)] = d.find(d.first + a)
	}
}

// Groups returns the recordings that are there at least twice, each with its
// files by folder and name, and its key, which names it by sound alone.
func (d *Doubler) Groups() []model.DoubleGroup {
	d.compare()
	d.old = len(d.part)

	members := map[int][]doubled{}
	for i, file := range d.files {
		members[d.find(i)] = append(members[d.find(i)], file)
	}
	byPlace := func(a, b doubled) int { return cmp.Or(cmp.Compare(a.folder, b.folder), cmp.Compare(a.name, b.name)) }
	var found [][]doubled
	for _, group := range members {
		if len(group) > 1 {
			slices.SortFunc(group, byPlace)
			found = append(found, group)
		}
	}
	slices.SortFunc(found, func(a, b []doubled) int { return byPlace(a[0], b[0]) })

	out := make([]model.DoubleGroup, len(found))
	for n, group := range found {
		out[n].Key = doubleKey(group)
		for _, file := range group {
			out[n].Tracks = append(out[n].Tracks, model.DoubleTrack{Folder: file.folder, Name: file.name})
		}
	}
	return out
}

func doubleKey(group []doubled) string {
	sums := make([]string, len(group))
	for i, file := range group {
		sums[i] = hex.EncodeToString(file.sum[:])
	}
	slices.Sort(sums)
	all := sha256.Sum256([]byte(strings.Join(sums, "\n")))
	return hex.EncodeToString(all[:])
}

// candidates lists, sorted, a pair "a<<32 | b" for each key two prints of about
// one length share; pairs of the first old prints were seen before.
func candidates(prints []model.Print, old int) []uint64 {
	index := keys(prints)
	var out []uint64
	for from := 0; from < len(index); {
		to := from + 1
		for to < len(index) && index[to]>>32 == index[from]>>32 {
			to++
		}
		run := index[from:to]
		from = to
		if len(run) > commonKey {
			continue
		}
		for i, one := range run {
			for _, other := range run[i+1:] {
				a, b := uint32(one), uint32(other)
				if int(b) >= old && (prints[a].Length-prints[b].Length).Abs() <= sameLength {
					out = append(out, uint64(a)<<32|uint64(b))
				}
			}
		}
	}
	slices.Sort(out)
	return out
}

// keys is the sorted index "value<<32 | print", each once.
func keys(prints []model.Print) []uint64 {
	total := 0
	for _, p := range prints {
		total += len(p.Items)
	}
	out := make([]uint64, 0, total*3/5)
	for i, p := range prints {
		for _, item := range p.Items {
			if item*keyMix>>keyBits == 0 {
				out = append(out, uint64(item)<<32|uint64(i))
			}
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// sameSound lays one print over the other where most equal values say, and
// counts the bits that differ.
func sameSound(a, b []uint32) bool {
	at := make(map[uint32]int, len(a))
	for i, item := range a {
		at[item] = i
	}
	votes := map[int]int{}
	shift, most := 0, 0
	for j, item := range b {
		i, there := at[item]
		if !there {
			continue
		}
		votes[i-j]++
		if votes[i-j] > most {
			shift, most = i-j, votes[i-j]
		}
	}

	from, to := max(shift, 0), min(len(a), len(b)+shift)
	overlap := to - from
	if most == 0 || float64(overlap) < minOverlap*float64(min(len(a), len(b))) {
		return false
	}
	differ := 0
	for i := from; i < to; i++ {
		differ += bits.OnesCount32(a[i] ^ b[i-shift])
	}
	return float64(differ) < maxDiffer*float64(32*overlap)
}

// OnSampler says whether the group spans an album and a compilation, or two
// compilations: a song on both is no mistake.
func OnSampler(tracks []model.DoubleTrack) bool {
	folders := map[string]bool{}
	sampler := false
	for _, t := range tracks {
		folders[t.Folder] = true
		sampler = sampler || IsCompilation(t.Type, t.AlbumArtist)
	}
	return sampler && len(folders) > 1
}

// IsCompilation says whether an album is a sampler, by its types and artist.
func IsCompilation(types, albumArtist string) bool {
	return strings.Contains(strings.ToLower(types), "compilation") || strings.EqualFold(albumArtist, "Various Artists")
}
