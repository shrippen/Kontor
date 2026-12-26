package checks

import (
	"cmp"
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"strconv"
	"testing"
	"time"

	"kontor/internal/model"
)

// printLen is about what a minute of Chromaprint gives.
const printLen = 221

// madeUp is a print as Chromaprint makes them: each value differs from the one
// before in a few bits.
func madeUp(r *rand.Rand, length time.Duration) model.Print {
	out := model.Print{Length: length, Items: make([]uint32, printLen)}
	value := r.Uint32()
	for i := range out.Items {
		for range 3 {
			value ^= 1 << r.IntN(32)
		}
		out.Items[i] = value
	}
	return out
}

// reencoded is the same recording in another file: a fifth of the values differ
// in one bit, it starts some values later and is a bit longer.
func reencoded(r *rand.Rand, p model.Print, later int) model.Print {
	out := model.Print{Length: p.Length + 2*time.Second, Items: make([]uint32, 0, printLen)}
	for range later {
		out.Items = append(out.Items, r.Uint32())
	}
	for _, v := range p.Items[:printLen-later] {
		if r.IntN(5) == 0 {
			v ^= 1 << r.IntN(32)
		}
		out.Items = append(out.Items, v)
	}
	return out
}

// found feeds the prints, in order of length, to a Doubler that compares
// size of them at once, and returns the groups as indexes into prints.
func found(prints []model.Print, size int) [][]int {
	order := make([]int, len(prints))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int { return cmp.Compare(prints[a].Length, prints[b].Length) })
	d := NewDoubler()
	d.size = size
	for _, i := range order {
		p := prints[i]
		p.Name = fmt.Sprintf("%06d", i)
		d.Add(p)
	}

	var out [][]int
	for _, group := range d.Groups() {
		var members []int
		for _, t := range group.Tracks {
			i, _ := strconv.Atoi(t.Name)
			members = append(members, i)
		}
		out = append(out, members)
	}
	return out
}

func TestDoubles(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	one, other := madeUp(r, 200*time.Second), madeUp(r, 200*time.Second)
	longer := reencoded(r, one, 0)
	longer.Length = one.Length + time.Minute
	prints := []model.Print{one, other, reencoded(r, one, 8), longer, reencoded(r, one, 0), madeUp(r, 100*time.Second)}
	// Also when the three are compared in different parts.
	for _, size := range []int{1, 2, 3, partSize} {
		if got, want := found(prints, size), [][]int{{0, 2, 4}}; !reflect.DeepEqual(got, want) {
			t.Errorf("parts of %d: got %v, want %v", size, got, want)
		}
	}
}

// One recording in two files of unequal length is found, though another
// title between them ends the first part.
func TestDoublesAcrossParts(t *testing.T) {
	r := rand.New(rand.NewPCG(9, 10))
	one, between := madeUp(r, 200*time.Second), madeUp(r, 201*time.Second)
	prints := []model.Print{one, between, reencoded(r, one, 0)}
	if got, want := found(prints, 1), [][]int{{0, 2}}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// A group is named by the sound of its files alone.
func TestDoubleKey(t *testing.T) {
	r := rand.New(rand.NewPCG(7, 8))
	one := madeUp(r, 200*time.Second)
	two, three := reencoded(r, one, 0), reencoded(r, one, 0)
	key := func(prints ...model.Print) string {
		d := NewDoubler()
		for _, p := range prints {
			d.Add(p)
		}
		return d.Groups()[0].Key
	}
	moved := one
	moved.Folder, moved.Name = "new", "place"
	if key(one, two) != key(moved, two) {
		t.Error("the key depends on the place")
	}
	if key(one, two) == key(one, two, three) {
		t.Error("one file more, same key")
	}
}

// Silence shared by many files says nothing, and half of a song is not it.
func TestDoublesNot(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	var prints []model.Print
	for range commonKey + 10 {
		p := madeUp(r, 200*time.Second)
		for i := range p.Items[:printLen/3] {
			p.Items[i] = 627964279 // silence, as Chromaprint writes it
		}
		prints = append(prints, p)
	}
	half := madeUp(r, 200*time.Second)
	copy(half.Items, prints[0].Items[printLen/2:])
	// The same intro, then another song: the keys are shared, the sound is not.
	intro, other := madeUp(r, 200*time.Second), madeUp(r, 200*time.Second)
	copy(other.Items[:printLen/3], intro.Items)
	if got := found([]model.Print{intro, other}, partSize); len(got) != 0 {
		t.Errorf("intro: %v", got)
	}

	if got := found(append(prints, half), partSize); len(got) != 0 {
		t.Errorf("got %v", got)
	}
}

func TestOnSampler(t *testing.T) {
	album := model.DoubleTrack{Folder: "a", AlbumArtist: "Ann", Type: "album"}
	sampler := model.DoubleTrack{Folder: "s", AlbumArtist: "Various Artists", Type: "album; compilation"}
	for _, c := range []struct {
		tracks []model.DoubleTrack
		want   bool
	}{
		{[]model.DoubleTrack{album, sampler}, true},
		{[]model.DoubleTrack{album, {Folder: "b", AlbumArtist: "Ann"}}, false},
		{[]model.DoubleTrack{sampler, sampler}, false},
	} {
		if got := OnSampler(c.tracks); got != c.want {
			t.Errorf("%+v: %v", c.tracks, got)
		}
	}
}
