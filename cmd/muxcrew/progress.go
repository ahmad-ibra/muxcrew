package main

import (
	"time"

	"github.com/gdamore/tcell/v2"
)

const spinnerInterval = 100 * time.Millisecond

func spinner(frame int) string {
	const wheel = "|/-\\"
	return string(wheel[frame%len(wheel)])
}

// Fast operations never paint a frame. The caller owns the display while work
// runs, and observes all of the worker's writes before returning.
func duringWork(work func(), show func(int)) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		work()
	}()
	tick := time.NewTimer(200 * time.Millisecond)
	defer tick.Stop()
	for frame := 0; ; frame++ {
		select {
		case <-done:
			return
		case <-tick.C:
			show(frame)
			tick.Reset(spinnerInterval)
		}
	}
}

func (v *view) showProgress(label string, frame int) {
	w, _ := v.screen.Size()
	for x := 1; x < w; x++ {
		v.screen.SetContent(x, 0, ' ', nil, tcell.StyleDefault)
	}
	v.line(1, 0, w, "MuxCrew  "+spinner(frame)+" "+label, pickerAccent.Bold(true))
	v.screen.Show()
}

func (v *view) wait(label string, work func()) {
	duringWork(work, func(frame int) { v.showProgress(label, frame) })
}
