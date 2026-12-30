package main

import (
	"fmt"
	"testing"
)

func TestSetOf(t *testing.T) {
	have := func(ns ...int) map[[2]int]bool { // season, how many
		m := map[[2]int]bool{}
		for i := 0; i < len(ns); i += 2 {
			for e := 1; e <= ns[i+1]; e++ {
				m[[2]int{ns[i], e}] = true
			}
		}
		return m
	}
	without := func(m map[[2]int]bool, s, e int) map[[2]int]bool { delete(m, [2]int{s, e}); return m }
	all := split(14, 13, 12)
	for _, c := range []struct {
		have  map[[2]int]bool
		whole int
		say   string
	}{
		{have(1, 14, 2, 13, 3, 12), 39, "Complete series. You have every episode."},
		{have(1, 14, 3, 12), 26, "Seasons 1 and 3 are complete."},
		{have(2, 13), 13, "Season 2 is complete."},
		{without(have(1, 14, 2, 13), 2, 5), 0, "S02E05 is missing."},
		{without(without(have(1, 14), 1, 3), 1, 9), 0, "Missing S01E03 and S01E09."},
		{have(1, 8), 0, "6 episodes are missing."},
		{have(1, 2), 0, ""}, // two files say nothing about a season
		{have(0, 1), 0, ""},
	} {
		if s := setOf(c.have, all); s.whole != c.whole || s.Say != c.say {
			t.Errorf("got %d %q, want %d %q", s.whole, s.Say, c.whole, c.say)
		}
	}
	if s := setOf(have(1, 6), split(6)); s.whole != 0 || !s.Full {
		t.Error("six files are too few to choose a show by", s)
	}
	soon := []Episode{{1, 1, "a", "2020-01-01"}, {1, 2, "b", "2020-01-08"}, {1, 3, "c", "2999-01-01"}, {1, 4, "TBA", ""}}
	if s := setOf(have(1, 2), soon); s.Say != "Complete series. You have every episode." {
		t.Error("what hasn't aired isn't missing:", s)
	}
}

// Two shows with one name, or two lists of one show: the one your files complete wins.
func TestWholeWins(t *testing.T) {
	var files []Item
	for s, n := range []int{14, 13} {
		for e := 1; e <= n; e++ {
			files = append(files, parse(fmt.Sprintf("Show - S%02dE%02d.mkv", s+1, e), []string{"Show"}))
		}
	}
	long, exact := fit(Candidate{Name: "Show"}, split(24, 24), files), fit(Candidate{Name: "Show"}, split(14, 13), files)
	if long.score() != exact.score() || exact.compare(long) >= 0 {
		t.Error("the complete one should win a tie", long, exact)
	}
	// One more file in the list still beats a neat set.
	if more := fit(Candidate{Name: "Show"}, split(24, 24), files); more.compare(fit(Candidate{Name: "Show"}, split(14), files)) >= 0 {
		t.Error("having the files comes first")
	}
	few := files[:6]
	if a, b := fit(Candidate{Name: "Show"}, split(24), few), fit(Candidate{Name: "Show"}, split(6), few); b.compare(a) != 0 {
		t.Error("six files shouldn't pick a show by themselves")
	}
}
