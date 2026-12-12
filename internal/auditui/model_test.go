package auditui

import "testing"

func TestActivityBandBoundaries(t *testing.T) {
	for _, test := range []struct{ count, want int }{
		{0, 0}, {1, 0}, {2, 1}, {3, 2}, {5, 3}, {8, 4}, {13, 5}, {21, 6}, {100, 6},
	} {
		if got := band(test.count); got != test.want+1 {
			t.Errorf("band(%d) = %d, want %d", test.count, got, test.want+1)
		}
	}
}

func TestFiltersAreIndependentAndAlphabetical(t *testing.T) {
	items := map[string]Activity{
		"zeta":  {Writes: 0},
		"alpha": {Writes: 2},
	}
	if got, want := pairs(items, ShowAll, 80), "alpha ▂   zeta ▁   "; got != want {
		t.Fatalf("all = %q, want %q", got, want)
	}
	if got, want := pairs(items, ShowActive, 80), "alpha ▂   "; got != want {
		t.Fatalf("active = %q, want %q", got, want)
	}
	if got, want := pairs(items, ShowInactive, 80), "zeta ▁   "; got != want {
		t.Fatalf("inactive = %q, want %q", got, want)
	}
}
