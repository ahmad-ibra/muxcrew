package main

import (
	"testing"
)

func TestProgressWhileWaiting(t *testing.T) {
	gate := make(chan struct{})
	var frames []string
	duringWork(func() { <-gate }, func(frame int) {
		frames = append(frames, spinner(frame))
		if len(frames) == 2 {
			close(gate)
		}
	})
	if len(frames) < 2 || frames[0] == frames[1] {
		t.Fatalf("expected an animated indicator, got %v", frames)
	}
}

func TestFastWorkFinishesWithoutSpinner(t *testing.T) {
	duringWork(func() {}, func(int) { t.Error("spinner flashed for an immediate operation") })
}
