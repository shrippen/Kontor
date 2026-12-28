package albumcare_test

import (
	"context"
	"testing"
	"time"

	"kontor/internal/checks"
	"kontor/internal/model"
)

// A lossless album that looks made from a lossy one does not push out a real
// lossy one by itself.
func TestTwiceFake(t *testing.T) {
	w := travel(t)
	w.tracks(t, "Ann/Fog", ".flac", 1, 2)
	w.tracks(t, "Bo/Fog", ".mp3", 1, 2)
	w.heard(t)
	if got := w.twice(t).Pairs; len(got) != 1 || got[0].Why != checks.ByLossless {
		t.Fatalf("unmeasured: %+v", got)
	}
	w.library.UseSpectrum(sharp{})
	w.measure(t, 2)
	if got := w.twice(t).Pairs; len(got) != 1 || got[0].Why != checks.ByOwner || !got[0].Either {
		t.Errorf("fake: %+v", got)
	}
	// The owner has said that this one is fine.
	if err := w.library.HideFake("Ann/Fog"); err != nil {
		t.Fatal(err)
	}
	if got := w.twice(t).Pairs; len(got) != 1 || got[0].Why != checks.ByLossless {
		t.Errorf("hidden: %+v", got)
	}
}

func (w world) measure(t *testing.T, want int) {
	t.Helper()
	if got, err := w.library.MeasureCutoffs(context.Background()); err != nil || got != want {
		t.Fatalf("measured %d, want %d: %v", got, want, err)
	}
}

// sharp finds every file cut as by an encoder.
type sharp struct{}

func (sharp) Cutoff(context.Context, string, int, time.Duration) (model.Cutoff, error) {
	return model.Cutoff{Hz: 16000, Drop: 80, Rest: -80}, nil
}
