package holders

import "testing"

func TestLimitRejectsInfAndOverflow(t *testing.T) {
	for _, in := range []string{"Inf", "+Inf", "-Inf", "NaN", "1e30", "9223372037"} {
		d, ok := Limit(in)
		if ok || d != DefaultLimit {
			t.Errorf("Limit(%q) = (%v, %v), want (%v, false)", in, d, ok, DefaultLimit)
		}
	}
	if d, ok := Limit("45.5"); !ok || d.Milliseconds() != 45500 {
		t.Errorf("Limit(45.5) = (%v, %v), want (45.5s, true)", d, ok)
	}
}
