package prepare

import (
	"testing"

	"kontor/internal/model"
)

// A release found by its sound is told apart by the tags it proposes.
func TestDescribedByTags(t *testing.T) {
	got := described(model.Candidate{}, model.Tags{"CATALOGNUMBER": {"AB 12"}, "MEDIA": {"Vinyl"}})
	if got.CatalogNumber != "AB 12" || got.Format != "Vinyl" {
		t.Errorf("%q, %q", got.CatalogNumber, got.Format)
	}
}
