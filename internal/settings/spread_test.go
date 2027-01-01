package settings

import (
	"errors"
	"strings"
	"testing"
)

// A short text whose aliases spell out to megabytes is refused, before they are.
func TestAliasesRefused(t *testing.T) {
	replace := "paths:\n  rules: [{path: a/b}]\n  replace:\n    - {find: x, put: &p " + strings.Repeat("y", 5000) + "}\n" + strings.Repeat("    - {find: x, put: *p}\n", 400)
	genres := "tags:\n  genres:\n    map:\n      a: &l [" + strings.Repeat("rock, ", 1000) + "pop]\n"
	for i := range 400 {
		genres += "      b" + strings.Repeat("i", i) + ": *l\n"
	}

	comments := "paths:\n  rules: [{path: a/b}]\n  replace:\n    - &r\n      # " + strings.Repeat("x", 5000) + "\n      find: x\n" + strings.Repeat("    - *r\n", 400)
	if _, err := ReadPaths(comments); !errors.Is(err, ErrAliases) {
		t.Errorf("comments: %v", err)
	}
	if _, err := ReadPaths(replace); !errors.Is(err, ErrAliases) {
		t.Errorf("paths: %v", err)
	}
	if _, err := ReadTags(genres); !errors.Is(err, ErrAliases) {
		t.Errorf("tags: %v", err)
	}
	if _, err := Check(t.TempDir(), []byte(genres)); !errors.Is(err, ErrAliases) {
		t.Errorf("file: %v", err)
	}
	if _, err := Patch([]byte(genres), Parts{"sure": "sure: 90\n"}); !errors.Is(err, ErrAliases) {
		t.Errorf("draft: %v", err)
	}
}

// A few names for what stands elsewhere are fine, one within itself is not.
func TestAliasesKept(t *testing.T) {
	set, err := ReadTags("tags:\n  keep: &k [a, b]\n  ignore: *k\n")
	if err != nil || len(set.Ignore) != 2 {
		t.Errorf("%v, %v", set.Ignore, err)
	}
	if _, err := ReadTags("tags:\n  keep: &k [a, *k]\n"); err == nil {
		t.Error("an alias within its anchor was taken")
	}
}
