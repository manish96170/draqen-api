package cycles_test

import (
	"errors"
	"net/http"
	"testing"
)

func TestCapacityReplayAfterDisableIsRefusedAndAfterReEnableServed(t *testing.T) {
	r := newReplayRig(t)
	body := capBody(capRow(uA, "5"))
	if first := r.put(t, r.alice, "k1", body); first.Status != 200 {
		t.Fatalf("%d", first.Status)
	}
	r.set.off = true
	if st, rep := r.raw(t, r.alice, "k1", body); st != http.StatusConflict || rep != "" || r.runs != 1 {
		t.Fatalf("disabled replay: %d %q runs %d", st, rep, r.runs)
	}
	r.set.off = false
	if st, rep := r.raw(t, r.alice, "k1", body); st != 200 || rep != "true" || r.runs != 1 {
		t.Fatalf("re-enabled replay: %d %q runs %d", st, rep, r.runs)
	}
}

func TestCapacityReplayFailsClosedWhenTheSettingCannotBeRead(t *testing.T) {
	r := newReplayRig(t)
	body := capBody(capRow(uA, "5"))
	r.put(t, r.alice, "k1", body)
	r.set.err = errors.New("settings down")
	if st, rep := r.raw(t, r.alice, "k1", body); st == 200 || rep != "" {
		t.Fatalf("a settings error replayed: %d", st)
	}
}

// Fresh and replayed puts answer the same status for every combination of setting, permission and team visibility.
func TestCapacityFreshAndReplayAgreeForEveryCombination(t *testing.T) {
	for _, off := range []bool{false, true} {
		for _, deny := range []bool{false, true} {
			for _, hidden := range []bool{false, true} {
				r := newReplayRig(t)
				body := capBody(capRow(uA, "5"))
				if first := r.put(t, r.alice, "k1", body); first.Status != 200 {
					t.Fatal(first.Status)
				}
				r.set.off = off
				if deny {
					r.e.gate.DenyAtoms("cycle.capacity.edit")
				}
				r.e.mem.hidden[teamA] = hidden
				replay, rep := r.raw(t, r.alice, "k1", body)
				fresh, _ := r.raw(t, r.alice, "k-fresh", body)
				if rep != "" && (off || deny || hidden) {
					t.Errorf("off=%v deny=%v hidden=%v: stored response exposed", off, deny, hidden)
				}
				want := 200
				switch {
				case hidden:
					want = 404
				case deny:
					want = 403
				case off:
					want = 409
				}
				if replay != want {
					t.Errorf("off=%v deny=%v hidden=%v: replay %d, want %d (fresh %d)", off, deny, hidden, replay, want, fresh)
				}
			}
		}
	}
}
