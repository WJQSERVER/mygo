package ui

import "sync/atomic"

// ignoreReduceMotion is SetIgnoreReduceMotion's switch, for every window.
var ignoreReduceMotion atomic.Bool

// SetIgnoreReduceMotion makes every window of the app move as though the
// desktop did not ask for less motion: Preferences.ReduceMotion reads
// false, and animations, transitions, poses and scrolling glide again. An
// app offers it for its own setting, when the desktop's animation effects
// are off for other reasons than the listener's; its windows take it from
// their next frame, so the app redraws them.
func SetIgnoreReduceMotion(ignore bool) { ignoreReduceMotion.Store(ignore) }
