package ui

import (
	"testing"
	"time"

	"github.com/egoist/mygo/internal/platform"
	"github.com/egoist/mygo/style"
)

// A notch of a mouse wheel scrolls as far as the platform says, in DIPs,
// gliding there over WheelGlide150.duration() rather than jumping.
func TestWheelNotchGlides(t *testing.T) {
	var sv Element
	tt := NewTester(func() {
		sv = ScrollView().Style(style.Width(200), style.Height(100)).Children(func() {
			Box().Style(style.Height(2000), style.Width(style.Fill))
		})
	}, 200, 100)
	tt.Frame()
	notch := func() {
		tt.e.event(platform.SurfaceEvent{Kind: platform.PointerScroll, X: 50, Y: 50, DY: 40})
	}
	notch()
	tt.Advance(WheelGlide150.duration() / 3)
	mid := tt.e.x(sv.id).scrollY
	if mid <= 0 || mid >= 40 {
		t.Fatalf("a third of the way through the glide, it scrolled %v of 40", mid)
	}
	tt.Advance(WheelGlide150.duration())
	if got := tt.e.x(sv.id).scrollY; got != 40 {
		t.Fatalf("a notch of 40 DIPs scrolled %v", got)
	}
	// Two notches in a row go twice as far.
	notch()
	tt.Advance(time.Millisecond)
	notch()
	tt.Advance(2 * WheelGlide150.duration())
	if got := tt.e.x(sv.id).scrollY; got != 120 {
		t.Fatalf("two more notches scrolled to %v, want 120", got)
	}
	if tt.FrameRequested() {
		t.Error("the glide asks for frames once it ended")
	}
}

// A window's wheel mode sets how far a notch is from landing:
// the 60ms glide lands in a third of the default's time, and the
// linear mode is already there in the notch's own frame.
func TestWheelModes(t *testing.T) {
	for _, c := range []struct {
		mode WheelMode
		// after is how long to advance before expecting the
		// landing, and landed whether it has landed by then.
		after  time.Duration
		landed bool
	}{
		{WheelGlide150, 100 * time.Millisecond, false},
		{WheelGlide60, 100 * time.Millisecond, true},
		{WheelLinear, 0, true},
	} {
		s := NewScrollState()
		tt := NewTester(func() {
			Current().SetWheelMode(c.mode)
			ScrollView().TrackScroll(s).Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
				Box().Style(style.Height(1000), style.NoShrink(true))
			})
		}, 200, 200)
		tt.Frame()
		tt.MoveTo(Point{100, 100})
		wheelNotch(tt, Point{100, 100}, 120)
		if c.after > 0 {
			tt.Advance(c.after)
		} else {
			tt.Frame()
		}
		got := s.Y()
		if c.landed && got != 120 {
			t.Errorf("mode %v after %v: at %v, want landed at 120", c.mode, c.after, got)
		}
		if !c.landed && (got <= 0 || got >= 120) {
			t.Errorf("mode %v after %v: at %v, want still on its way to 120", c.mode, c.after, got)
		}
		tt.Advance(time.Second)
		if s.Y() != 120 {
			t.Errorf("mode %v settles at %v, want 120", c.mode, s.Y())
		}
	}
}

// A glide lands where its notches go exactly, however many frames it
// takes: its steps do not add up their rounding.
func TestWheelLandsExactly(t *testing.T) {
	s := NewScrollState()
	tt := wheelView(s)
	p := Point{100, 100}
	tt.MoveTo(p)
	for _, to := range []float32{100, 200, 300} {
		wheelNotch(tt, p, 100)
		for range 30 {
			tt.Frame()
		}
		if s.Y() != to {
			t.Fatalf("a notch glided to %v, want %v", s.Y(), to)
		}
	}
}
