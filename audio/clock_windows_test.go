//go:build windows && (amd64 || arm64)

package audio

import "testing"

// A shared stream opens at the mixer's rate whatever rate was
// asked for: opened at a voice's 44100 while fed at sampleRate,
// it plays slower by that ratio.
func TestSharedOpensAtMixerRate(t *testing.T) {
	if got := sharedRate(44100); got != sampleRate {
		t.Errorf("sharedRate(44100) = %d, want the mixer's %d", got, sampleRate)
	}
	if got := sharedRate(96000); got != sampleRate {
		t.Errorf("sharedRate(96000) = %d, want the mixer's %d", got, sampleRate)
	}
}

// The device's clock, counting in its own units, comes out in frames of the
// output, without overflowing however long it has run.
func TestPlayedFrames(t *testing.T) {
	for _, c := range []struct {
		pos, freq uint64
		rate      int
		want      int64
	}{
		{48000, 48000, 48000, 48000},
		{192000 * 3, 192000, 48000, 144000}, // a byte rate: 3 s
		{10_000_000, 10_000_000, 44100, 44100},
		{10_000_000 * 3600 * 24 * 365, 10_000_000, 48000, 48000 * 3600 * 24 * 365},
		{5, 10, 48000, 24000},
	} {
		if got := playedFrames(c.pos, c.freq, c.rate); got != c.want {
			t.Errorf("playedFrames(%d, %d, %d) = %d, want %d", c.pos, c.freq, c.rate, got, c.want)
		}
	}
}
