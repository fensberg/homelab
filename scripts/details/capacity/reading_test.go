package capacity

import "testing"

func TestASizeThatCannotBeReadIsRefused(t *testing.T) {
	for _, written := range []string{"", "lots", "12Qi", "-1Gi", "1.5.2Gi"} {
		if _, err := Bytes(written); err == nil {
			t.Errorf("%q was read as a size", written)
		}
	}
	for written, want := range map[string]int64{
		"9663676416": 9663676416, "9437184Ki": 9437184 << 10, "512Mi": 512 << 20, "2Gi": 2 << 30,
		"1G": 1_000_000_000, "500M": 500_000_000, "128974848": 128974848, "1.5Gi": 3 << 29, "129e6": 129_000_000,
	} {
		got, err := Bytes(written)
		if err != nil || got != want {
			t.Errorf("%q was read as %d (%v), not %d", written, got, err, want)
		}
	}
}

// Only work in the class that can wait is work that can wait: no class, an
// ordinary one, and a class that is not text are all work that must run.
func TestOnlyTheClassThatCanWaitCanWait(t *testing.T) {
	if !CanWait(Object{PriorityClassKey: waits}) {
		t.Errorf("a pod in the %q class was not work that can wait", waits)
	}
	for name, spec := range map[string]Object{
		"no class":        {},
		"an ordinary one": {PriorityClassKey: "system-cluster-critical"},
		"one not as text": {PriorityClassKey: 7},
		"the name nearby": {PriorityClassKey: waits + "-later"},
	} {
		if CanWait(spec) {
			t.Errorf("a pod with %s was counted as work that can wait", name)
		}
	}
}
