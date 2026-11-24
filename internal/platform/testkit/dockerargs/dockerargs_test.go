package dockerargs

import (
	"slices"
	"testing"
)

func TestPGRunHasTmpfsLabelsAndNoVolumeLeak(t *testing.T) {
	a := PGRun("dq-x", "pw", "-c", "fsync=off")
	for _, want := range []string{"--rm", "--tmpfs", DataDir, LabelKey + "=1", Image} {
		if !slices.Contains(a, want) {
			t.Errorf("missing %q in %v", want, a)
		}
	}
	if a[len(a)-1] != "fsync=off" {
		t.Error("extra args must follow the image")
	}
}
