package checks

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"
)

const (
	randomSeed   = 286
	randomRounds = 3000
)

// randomRelease is a small album of three recordings, in any state.
func randomRelease(r *rand.Rand) (out Release) {
	codecs := []string{"flac", "flac", "mp3"}
	codec := codecs[r.IntN(len(codecs))]
	for range 1 + r.IntN(3) {
		s := Song{Sound: 1 + r.IntN(3), Codec: codec, Rate: 44100, Depth: 16, Bitrate: 320}
		if r.IntN(6) == 0 {
			s.Codec, s.Bitrate = codecs[r.IntN(len(codecs))], 128
		}
		out.Songs = append(out.Songs, s)
	}
	out.Damaged = r.IntN(4) == 0
	out.Doubted = keeps(out) > 0 && r.IntN(3) == 0
	out.Compilation = r.IntN(4) == 0
	if r.IntN(4) == 0 {
		out.Expected = 3
	}
	return out
}

// allOrders are the orders of n things.
func allOrders(n int) [][]int {
	if n == 1 {
		return [][]int{{0}}
	}
	var out [][]int
	for _, order := range allOrders(n - 1) {
		for at := range n {
			out = append(out, slices.Insert(slices.Clone(order), at, n-1))
		}
	}
	return out
}

// holds says whether a has every recording of b, as often.
func holds(a, b Release) bool {
	left := map[int]int{}
	for _, s := range a.Songs {
		left[s.Sound]++
	}
	for _, s := range b.Songs {
		if left[s.Sound]--; s.Sound == 0 || left[s.Sound] < 0 {
			return false
		}
	}
	return true
}

// wrong says what a proposal must never do.
func wrong(gone, stays Release, s Spare) string {
	switch {
	case !holds(stays, gone) || s.Either && !holds(gone, stays):
		return "a title is lost"
	case stays.Damaged || s.Either && gone.Damaged:
		return "a damaged one stays"
	case (s.Why != ByOwner || !s.Either) && outshines(stays, gone):
		return "a lossless one goes for a doubted one"
	}
	return ""
}

// seen checks the result for releases in one order, and returns what must not
// depend on it: which may go, which stay behind a larger one for a reason, and
// which copies are told.
func seen(t *testing.T, releases []Release, order []int) string {
	t.Helper()
	in := make([]Release, len(order))
	for i, at := range order {
		in[i] = releases[at]
	}
	spares, blocked := Spares(in)

	goes, told, barred := make([]bool, len(in)), make([]bool, len(in)), make([]bool, len(in))
	for _, s := range spares {
		if why := wrong(in[s.Gone], in[s.Stays], s); why != "" {
			t.Fatalf("%s: %+v of %+v", why, s, in)
		}
		goes[order[s.Gone]] = true
		goes[order[s.Stays]] = goes[order[s.Stays]] || s.Either
		told[order[s.Gone]], told[order[s.Stays]] = true, true
	}
	for _, b := range blocked {
		told[order[b.Album]], told[order[b.Other]] = true, true
		barred[order[b.Album]] = !holds(in[b.Album], in[b.Other])
	}

	// Of two copies either may be the one named to stay; that they are copies
	// must be told in every order or in none.
	copies := make([]bool, len(in))
	for x, one := range releases {
		for y, other := range releases {
			same := y != x && holds(other, one) && holds(one, other)
			copies[x] = copies[x] || same && (told[x] || told[y])
		}
	}
	return fmt.Sprint("go ", goes, " barred ", barred, " copies ", copies)
}

// Whatever the albums and their order: no proposal loses a title, keeps a
// damaged one or trusts a doubted one, and no case is there in one order only.
func TestSparesRandom(t *testing.T) {
	r := rand.New(rand.NewPCG(randomSeed, randomSeed))
	for range randomRounds {
		releases := make([]Release, 2+r.IntN(3))
		for i := range releases {
			releases[i] = randomRelease(r)
		}
		orders := allOrders(len(releases))
		first := seen(t, releases, orders[0])
		for _, order := range orders[1:] {
			if got := seen(t, releases, order); got != first {
				t.Fatalf("%s, but in order %v %s: %+v", first, order, got, releases)
			}
		}
	}
}
