package web

import (
	"testing"

	"kontor/internal/model"
)

// Each file starts with the owner's choice, else what Kontor is sure of.
func TestSelected(t *testing.T) {
	p := model.Pairing{Inbox: []model.PairFile{{Proposed: 1}, {Proposed: model.Unchosen}}}
	if got := selected(p); got[0] != 1 || got[1] != model.Unchosen {
		t.Errorf("proposed: %v", got)
	}
	p.Chosen = []int{model.NotPart, 0}
	if got := selected(p); got[0] != model.NotPart || got[1] != 0 {
		t.Errorf("chosen: %v", got)
	}
}
