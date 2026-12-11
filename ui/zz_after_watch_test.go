package ui

import (
	"testing"
	"time"
)

// A timer set in a watch's apply runs, as one set in a handler does.
func TestAfterFromWatchRuns(t *testing.T) {
	ran := 0
	v := NewSignal(0)
	tt := NewTester(func() {
		Watch(v.Get, func(n, _ int) {
			if n == 0 {
				return
			}
			Current().After(time.Millisecond, func() { ran++ })
		})
	}, 100, 100)
	tt.Frame()
	v.Set(1)
	for range 5 {
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
	}
	if ran == 0 {
		t.Fatal("the timer set in the watch never ran")
	}
}
