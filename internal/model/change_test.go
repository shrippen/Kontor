package model

import "testing"

func TestOpen(t *testing.T) {
	for state, want := range map[ChangeState]bool{
		StatePlanned: false, StateRunning: true, StateReverting: true, StateApplied: false,
		StateUndone: false, StateFailed: false, StateStuck: true, "": false,
	} {
		if got := state.Open(); got != want {
			t.Errorf("%q: %v, want %v", state, got, want)
		}
	}
}
