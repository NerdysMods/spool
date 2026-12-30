package main

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

// Set says whether the seasons you have are complete.
type Set struct {
	Say   string   `json:"say"`
	Gaps  []string `json:"gaps"` // the episodes that are missing
	Full  bool     `json:"full"` // nothing is missing from the seasons you have
	whole int
}

// setOf compares the episodes you have with a list's own seasons. whole is how many you
// have if every one of those seasons is complete, and 0 if not or if there are too few to
// mean anything: six files could be all of one show or the start of another.
func setOf(have map[[2]int]bool, all []Episode) (r Set) {
	var gaps []string
	say := ""
	today, dated := time.Now().Format("2006-01-02"), false
	seasons := map[int]bool{}
	for k := range have {
		if k[0] > 0 {
			seasons[k[0]] = true
		}
	}
	for _, e := range all {
		dated = dated || e.Date != ""
	}
	out, had, series := map[int]bool{}, 0, true
	for _, e := range all {
		if e.Season < 1 || e.Number < 1 || e.Date > today || dated && e.Date == "" {
			continue // specials, and what hasn't aired yet
		}
		switch {
		case have[[2]int{e.Season, e.Number}]:
			had++
		case seasons[e.Season]:
			gaps = append(gaps, code([]Episode{e}))
			out[e.Season], series = true, false
		default:
			series = false
		}
	}
	if had == 0 {
		return r
	}
	slices.Sort(gaps)
	gaps = slices.Compact(gaps)
	if len(gaps) == 0 && (len(seasons) > 1 || had >= 10) {
		r.whole = had
	}
	full := map[int]bool{}
	for s := range seasons {
		if !out[s] {
			full[s] = true
		}
	}
	switch {
	case series:
		say = "Complete series. You have every episode."
	case len(gaps) == 0 && len(full) == 1:
		say = "Season " + seasonsIn(full) + " is complete."
	case len(gaps) == 0:
		say = "Seasons " + seasonsIn(full) + " are complete."
	case len(gaps) > had: // a few episodes on their own aren't a season with holes in it
		gaps = nil
	case len(gaps) == 1:
		say = gaps[0] + " is missing."
	case len(gaps) <= 4:
		say = "Missing " + strings.Join(gaps[:len(gaps)-1], ", ") + " and " + gaps[len(gaps)-1] + "."
	default:
		say = fmt.Sprintf("%d episodes are missing.", len(gaps))
	}
	r.Say, r.Gaps, r.Full = say, gaps, say != "" && len(gaps) == 0
	return r
}
