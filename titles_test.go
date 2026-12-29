package main

import "testing"

// Taken from a real run where two episode lists ordered the same show differently.
func TestTitleDoubt(t *testing.T) {
	all := []Episode{{27, 17, "Facebook Fury", ""}, {27, 18, "Without a Paddle", ""}, {8, 43, "Orange County, California 3", ""}}
	for _, c := range []struct {
		old, now string
		fits     bool
	}{
		{"Facebook Fury", "Without a Paddle", false}, {"Dallas, Texas 14", "Orange County, California 3", false},
		{"Los Angeles, CA 13", "Los Angeles, CA #14", false}, {"Coast to Coast 107", "Coast to Coast 106", false},
		{"Houston, TX 2", "Houston, TX #2", true}, {"Broward County, FL 12", "Broward County, Florida 12", true},
		{"Police Pullovers No 5", "Police Pullovers #5", true}, {"One, Two, Tree", "One, Two, Three", true},
		{"Boston-Lynn Massachusetts 4", "Boston, MA #4", true}, {"", "Anything", true},
	} {
		if got := titleDoubt(c.old, []Episode{{1, 1, c.now, ""}}, all); (got == "") != c.fits {
			t.Errorf("%q => %q: %q", c.old, c.now, got)
		}
	}
}
