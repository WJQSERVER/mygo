//go:build linux && (amd64 || arm64)

package audio

import (
	"os"
	"testing"
)

// The sound server's sinks are listed, one of them the default. Skipped
// where no sound server runs, as on a headless box: the settings then
// simply offer none (LIVE).
func TestOutputsList(t *testing.T) {
	if os.Getenv("LIVE") == "" {
		t.Skip("LIVE is not set")
	}
	outs, err := Outputs()
	if err != nil {
		t.Skipf("no sound server: %v", err)
	}
	if len(outs) == 0 {
		t.Fatal("no outputs")
	}
	defaults := 0
	for _, o := range outs {
		if o.ID == "" || o.Name == "" {
			t.Errorf("output %+v has no id or name", o)
		}
		if o.Default {
			defaults++
		}
	}
	if defaults != 1 {
		t.Errorf("%d defaults among %+v", defaults, outs)
	}
}
