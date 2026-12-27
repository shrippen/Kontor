package checks

import (
	"testing"

	"kontor/internal/model"
)

func TestSharpCut(t *testing.T) {
	cut := func(hz int, drop, rest float64) model.Cutoff { return model.Cutoff{Hz: hz, Drop: drop, Rest: rest} }
	for name, c := range map[string]struct {
		in   model.Cutoff
		want bool
	}{
		"128 kbit":     {cut(16000, 80, -80), true},
		"320 kbit":     {cut(20300, 70, -70), true},
		"filter of CD": {cut(21300, 70, -70), false},
		"FM radio":     {cut(15000, 70, -70), false},
		"gentle":       {cut(17000, 12, -40), false},
		"sound above":  {cut(17000, 40, -12), false},
		"not told":     {model.Cutoff{}, false},
	} {
		if got := SharpCut(c.in); got != c.want {
			t.Error(name, got)
		}
	}
}

func TestFaked(t *testing.T) {
	bad, worse := model.Cutoff{Hz: 16100, Drop: 80, Rest: -80}, model.Cutoff{Hz: 19300, Drop: 80, Rest: -80}
	good, mute := model.Cutoff{Hz: 21500, Drop: 40, Rest: -40}, model.Cutoff{}
	for name, c := range map[string]struct {
		in   []model.Cutoff
		want model.Fake
		ok   bool
	}{
		"none":             {nil, model.Fake{}, false},
		"all silent":       {[]model.Cutoff{mute}, model.Fake{}, false},
		"half":             {[]model.Cutoff{bad, good}, model.Fake{Suspect: 1, Measured: 2}, false},
		"most":             {[]model.Cutoff{bad, bad, good}, model.Fake{Suspect: 2, Measured: 3, Hz: 16000}, true},
		"silent not count": {[]model.Cutoff{worse, mute, mute}, model.Fake{Suspect: 1, Measured: 1, Hz: 19500}, true},
	} {
		if got, ok := Faked(c.in); got != c.want || ok != c.ok {
			t.Error(name, got, ok)
		}
	}
}

func TestMayBeFaked(t *testing.T) {
	if !MayBeFaked("flac", 44100) || !MayBeFaked("alac", 96000) || MayBeFaked("mpeg", 44100) || MayBeFaked("flac", 32000) {
		t.Error("wrong files are measured")
	}
}
