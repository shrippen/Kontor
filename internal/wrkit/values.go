package wrkit

import (
	"path/filepath"
	"strconv"
	"strings"

	"golang.org/x/text/unicode/norm"

	"kontor/internal/model"
)

// NameKey is a file's name without extension as Navidrome compares it, case
// and Unicode form aside: "01 - Café.flac" and "01 - CAFÉ.lrc" share a key.
func NameKey(name string) string {
	return strings.ToLower(norm.NFC.String(strings.TrimSuffix(name, filepath.Ext(name))))
}

// Year reads the year of a date tag ("2001-04-02"), or 0.
func Year(tags model.Tags, name string) int {
	date := Get(tags, name)
	if len(date) < 4 {
		return 0
	}
	year, err := strconv.Atoi(date[:4])
	if err != nil {
		return 0
	}
	return year
}

// Number reads "3" or "3/12"; a missing number is 1 for discs, else 0.
func Number(tags model.Tags, name string) int {
	first, _, _ := strings.Cut(Get(tags, name), "/")
	n, err := strconv.Atoi(strings.TrimSpace(first))
	if err == nil {
		return n
	}
	if name == model.TagDisc {
		return 1
	}
	return 0
}

// Sooner says whether a date comes before another: the earlier one, or the
// exact one of a year that the other names alone. "" comes last.
func Sooner(date, than string) bool {
	if date == "" || than == "" {
		return date != "" && than == ""
	}
	if strings.HasPrefix(date, than) || strings.HasPrefix(than, date) {
		return len(date) > len(than)
	}
	return date < than
}
