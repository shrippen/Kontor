package model

import (
	"slices"
	"testing"
)

func TestBookAuthors(t *testing.T) {
	for _, tc := range []struct{ names, want []string }{
		{nil, nil},
		{[]string{"Jean-Paul Sartre", "Bo"}, []string{"Jean-Paul Sartre", "Bo"}},
		{[]string{"Ann Sea", "Cy - translator", "Di – Übersetzer", "Ed — Translator", "Sea GbR — Other"}, []string{"Ann Sea"}},
		{[]string{"Ann Sea - introduction", "Bo"}, []string{"Bo"}},
		// Nobody without a role: a book keeps an author.
		{[]string{"Ann Sea - editor", "Jean-Paul - editor"}, []string{"Ann Sea", "Jean-Paul"}},
		{[]string{"Ann Sea - editor", "Ann Sea — foreword"}, []string{"Ann Sea"}},
	} {
		if got := BookAuthors(tc.names); !slices.Equal(got, tc.want) {
			t.Errorf("%q: %q, want %q", tc.names, got, tc.want)
		}
	}
}
