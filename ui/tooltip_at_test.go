package ui

import (
	"testing"

	"github.com/egoist/mygo/style"
)

// A TooltipAt tip points at the element it names, on the side and line its
// anchors say, not above the element it belongs to.
func TestTooltipAt(t *testing.T) {
	var field *TextInputElement
	var button Element
	tt := NewTester(func() {
		Column().Children(func() {
			field = TextInput(NewSignal(""))
			button = Button("Recognize").TooltipAt("Hear it", field.Element, style.AnchorEnd, style.AnchorStart)
		})
	}, 400, 300)
	// The keyboard focus shows the tip at once: the field first, then the
	// button that names it.
	tt.Key(0, KeyTab)
	tt.Key(0, KeyTab)
	if button.id == 0 || field.id == 0 {
		t.Fatal("the view made no elements")
	}
	if !tt.HasText("Hear it") {
		t.Fatalf("the focus shows no tip; texts %q", tt.Texts())
	}
	ts := tt.e.tips.(*tipState)
	if ts.l.anchor != field.id {
		t.Errorf("the tip is anchored to %d, not the field %d", ts.l.anchor, field.id)
	}
	if ts.l.place.Side != SideRight || ts.l.place.Align != style.Start {
		t.Errorf("the tip is placed %+v, want it after the field, from its top", ts.l.place)
	}
}
