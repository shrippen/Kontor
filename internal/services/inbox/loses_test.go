package inbox

import (
	"testing"

	"kontor/internal/model"
)

// The preview says that something is lost just where the row does (Z-12).
func TestLoses(t *testing.T) {
	for _, kind := range []model.DoubtKind{model.DoubtLost, model.DoubtWorse, model.DoubtDamaged, model.DoubtSame} {
		r := Result{Doubts: []model.Doubt{{Kind: kind}}}
		if got, want := r.Loses(), warningOf(kind) == WarnLoses; got != want {
			t.Errorf("%s: %v, want %v", kind, got, want)
		}
	}
}
